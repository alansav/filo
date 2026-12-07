package cli

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tagging"
	"github.com/alansav/filo/internal/tags"
	"github.com/alansav/filo/internal/view"
)

// tag is filo tag FILE... TAG... (docs/design/tags.md): gives each file the tags, all or nothing, registering a
// file the register has not seen yet by itself.
func (e *env) tag(ctx context.Context, dbBefore string, args []string) error {
	return e.tagFiles(ctx, dbBefore, args, true)
}

// untag is filo untag FILE... TAG...: removes the tags (key: for every value of the key), all or nothing.
func (e *env) untag(ctx context.Context, dbBefore string, args []string) error {
	return e.tagFiles(ctx, dbBefore, args, false)
}

func (e *env) tagFiles(ctx context.Context, dbBefore string, args []string, add bool) error {
	cmd := "tag"
	if !add {
		cmd = "untag"
	}
	fl := e.flags(cmd)
	db := dbFlag(fl, dbBefore)
	pos, err := e.parse(fl, cmd, args)
	if err != nil {
		return err
	}
	files, typed, err := splitFilesTags(pos)
	if err != nil {
		return err
	}
	var adds []tags.Tag
	var removes []tags.Search
	for _, t := range typed {
		if add {
			tg, err := tags.Parse(t)
			if err != nil {
				return usageError{errText(err)}
			}
			adds = append(adds, tg)
		} else {
			q, err := tags.ParseRemoval(t)
			if err != nil {
				return usageError{errText(err)}
			}
			removes = append(removes, q)
		}
	}
	if err := checkTildes("FILE", files...); err != nil {
		return err
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)

	paths := make([]string, len(files))
	for i, arg := range files {
		if paths[i], err = filepath.Abs(arg); err != nil {
			return err
		}
	}
	targets, refused, err := tagging.Targets(ctx, s, paths, add, today())
	if err != nil {
		return err
	}
	r := e.view
	if len(refused) > 0 {
		r.Note(view.Refused, "Nothing was changed: "+strconv.Itoa(len(refused))+" of "+
			view.Plural(int64(len(refused)+len(targets)), "file was refused", "files were refused"))
		for _, rf := range refused {
			r.CountName(view.Refused, "", rf.Path, "   "+says(rf.Reason))
		}
		r.Blank()
		r.Next("Next: fix the files above, or leave them out, and run filo " + cmd + " again")
		return errReported
	}
	res, err := tagging.Apply(ctx, s, targets, add, adds, removes, now(), today())
	if err != nil {
		return err
	}
	if len(res.Misfits) > 0 {
		return tagMisfits(r, res.Misfits, cmd)
	}
	registered, copyTags, current := res.Registered, res.CopyTags, res.Current

	var roots []string
	var rows []view.FileRow
	for _, t := range targets {
		roots = append(roots, t.Root.Path)
		if res.Changed[t.ID] {
			rows = append(rows, view.FileRow{Root: t.Root.Path, Rel: t.Rel, Note: tagNote(current[t.ID])})
		}
	}
	var facts []string
	if add {
		for _, tg := range tagging.Respell(adds, res.Respelled) {
			facts = append(facts, tg.String())
		}
	} else {
		for _, q := range removes {
			facts = append(facts, q.String())
		}
	}
	where := view.Where{Roots: roots}
	left := len(targets) - len(res.Changed)
	if len(res.Changed) == 0 {
		these := pluralWord(len(facts), "this tag", "these tags")
		what := view.Plural(int64(len(targets)), "file has", "files have") + " " + these + " already"
		switch {
		case !add && len(facts) == 1:
			what = view.Plural(int64(len(targets)), "file does not have", "files do not have") + " this tag"
		case !add:
			what = view.Plural(int64(len(targets)), "file has", "files have") + " none of these tags"
		}
		r.Heading("Unchanged", where, append(facts, what)...)
	} else {
		title := "Tagged"
		if !add {
			title = "Untagged"
		}
		head := append([]string{view.Plural(int64(len(res.Changed)), "file", "files")}, facts...)
		if left > 0 {
			what := strconv.Itoa(left) + pluralWord(len(facts), " had it already", " had them already")
			if !add {
				what = strconv.Itoa(left) + pluralWord(len(facts), " did not have it", " had none of them")
			}
			head = append(head, what)
		}
		r.Heading(title, where, head...)
		r.Blank()
		r.Files(view.FileList{Rows: rows})
	}
	for _, sp := range res.Respelled {
		r.Count(view.Neutral, sp.Typed.String()+" is written "+sp.Spelled.String()+
			", as first typed (filo tags rename changes it)")
	}
	if registered > 0 {
		r.Count(view.Neutral, "registered "+view.Plural(int64(registered), "new file", "new files"))
	}
	if copyTags > 0 {
		who := view.Count(int64(copyTags)) + " of them"
		if registered == 1 {
			who = "it"
		}
		r.Count(view.Attention, who+" took the tags of copies that differed as well: check with filo info")
	}
	unfits, err := tagging.FreshUnfits(ctx, s, targets, res)
	if err != nil {
		return err
	}
	for _, u := range unfits {
		r.CountName(view.Attention, "", u.Path, "   "+u.Why)
	}
	if n := len(unfits); n > 0 {
		r.Count(view.Attention, pluralWord(n, "kept, as its copies gave it", "kept, as their copies gave them")+
			": filo tags info KEY: lists what does not fit")
	}
	return nil
}

// splitFilesTags splits filo tag's arguments: the FILEs are the arguments on the disk, from the first, and the
// first that is not starts the TAGs. A path after a tag is a usage error, and so is a run with no FILE or no TAG.
func splitFilesTags(pos []string) (files, typed []string, err error) {
	onDisk := func(a string) bool {
		_, err := os.Lstat(a)
		return err == nil
	}
	i := 0
	for i < len(pos) && onDisk(pos[i]) {
		i++
	}
	files, typed = pos[:i], pos[i:]
	switch {
	case len(pos) == 0:
		return nil, nil, usageError{"give one FILE or more, then one TAG or more"}
	case len(files) == 0:
		return nil, nil, usageError{"give the files first, then the tags: " + pos[0] + " is not on the disk"}
	case len(typed) == 0:
		return nil, nil, usageError{"give one TAG or more after the files (a tag that is also the name of " +
			"something here is read as a FILE)"}
	}
	for _, t := range typed {
		if onDisk(t) {
			return nil, nil, usageError{t + " is a path here, after a tag: give the files first, then the tags"}
		}
	}
	return files, typed, nil
}

// tagNote is a file's tags after a path: "sender:Acme Energy; type:bill", or "no tags".
func tagNote(ts []tags.Tag) string {
	if len(ts) == 0 {
		return "no tags"
	}
	return strings.Join(tagWords(ts), "; ")
}

// tagWords is each tag as typed (key:value or bare); nil for none.
func tagWords(ts []tags.Tag) []string {
	if len(ts) == 0 {
		return nil
	}
	names := make([]string, len(ts))
	for i, t := range ts {
		names[i] = t.String()
	}
	return names
}

// tagMisfits says why the tags given were refused for not fitting their keys' definitions, nothing changed
// (docs/design/tags.md, "Tag key definitions": refused where typed): each value's problem, then each file's.
func tagMisfits(r *view.Renderer, ms []store.Misfit, cmd string) error {
	r.Note(view.Refused, "Nothing was changed: "+view.Plural(int64(len(ms)), "problem", "problems")+
		" with the tags' keys")
	ms = slices.Clone(ms)
	slices.SortStableFunc(ms, func(a, b store.Misfit) int { return cmp.Compare(min(a.FileID, 1), min(b.FileID, 1)) })
	for _, m := range ms {
		if m.Path == "" {
			r.Count(view.Refused, m.Why)
		} else {
			r.CountName(view.Refused, "", m.Path, "   "+m.Why)
		}
	}
	r.Blank()
	r.Next("Next: fix the tags above and run filo " + cmd + " again (filo tags info KEY: shows a key's definition)")
	return errReported
}
