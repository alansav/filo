package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
	"github.com/alansav/filo/internal/view"
)

// tags is filo tags, every tag with its count of files, and filo tags rename OLD NEW (docs/design/tags.md).
func (e *env) tags(ctx context.Context, dbBefore string, args []string) error {
	fl := e.flags("tags")
	db := dbFlag(fl, dbBefore)
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "tags", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) > 0 && pos[0] != "rename" && (*yes || *dry) {
		return usageError{"-y and --dry-run are for tags rename: tags " + pos[0] + " asks nothing"}
	}
	switch {
	case len(pos) == 0:
		if *yes || *dry {
			return usageError{"-y and --dry-run are for tags rename"}
		}
		return e.listTags(ctx, *db)
	case pos[0] == "info":
		if len(pos) != 2 {
			return usageError{"tags info takes KEY: (filo tags info sender:)"}
		}
		key, err := keyArg(pos[1])
		if err != nil {
			return err
		}
		return e.keyInfo(ctx, *db, key)
	case pos[0] == "set":
		if len(pos) != 3 {
			return usageError{"tags set takes KEY: and date, string, list, once or several (filo tags set type: list)"}
		}
		key, err := keyArg(pos[1])
		if err != nil {
			return err
		}
		return e.setKey(ctx, *db, key, pos[2])
	case pos[0] == "add":
		if len(pos) != 2 {
			return usageError{"tags add takes KEY:VALUE (filo tags add type:statement)"}
		}
		t, err := tags.Parse(pos[1])
		if err != nil {
			return usageError{err.Error()}
		}
		if t.Key == "" {
			return usageError{fmt.Sprintf("give a key and a value, as KEY:VALUE (%q has no key)", pos[1])}
		}
		return e.addKeyValue(ctx, *db, t)
	case pos[0] == "remove":
		if len(pos) != 2 {
			return usageError{"tags remove takes KEY:VALUE or KEY: (filo tags remove type:statement)"}
		}
		q, err := tags.ParseRemoval(pos[1])
		if err != nil {
			return usageError{err.Error()}
		}
		if q.Key == "" {
			return usageError{fmt.Sprintf("give a key, as KEY:VALUE or KEY: (%q has no key)", pos[1])}
		}
		return e.removeKey(ctx, *db, q)
	case pos[0] == "rename":
		if len(pos) != 3 {
			return usageError{"tags rename takes OLD and NEW"}
		}
		return e.renameTag(ctx, *db, pos[1], pos[2], *yes)
	}
	return usageError{fmt.Sprintf("unknown tags command %q: filo tags lists the tags, filo tags info KEY: shows "+
		"a key, filo tags rename OLD NEW renames one", pos[0])}
}

// keyArg reads a key given as key:.
func keyArg(arg string) (string, error) {
	q, err := tags.ParseRemoval(arg)
	if err != nil {
		return "", usageError{err.Error()}
	}
	if !q.AnyValue {
		return "", usageError{fmt.Sprintf("give a key, as key: (%q is a tag)", arg)}
	}
	return q.Key, nil
}

// keyInfo is filo tags info KEY:, a key's definition, each value with how many files have it (a list's allowed
// values no file has among them), and the values that do not fit, with their files (docs/design/tags.md, "Tag key
// definitions").
func (e *env) keyInfo(ctx context.Context, db, key string) error {
	s, err := e.open(ctx, db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	defs, err := s.TagKeys(ctx)
	if err != nil {
		return err
	}
	byKey, err := s.KeyFiles(ctx, key)
	if err != nil {
		return err
	}
	files := byKey[key]
	i := slices.IndexFunc(defs, func(d store.TagKey) bool { return d.Key == key })
	if i < 0 && len(files) == 0 {
		return fmt.Errorf("no file has a tag with the key %s: and it has no definition (filo tags lists the keys)", key)
	}
	d := store.TagKey{Key: key, Definition: tags.Definition{Type: tags.TypeString}}
	if i >= 0 {
		d = defs[i]
	}
	sum, err := s.TagSummary(ctx)
	if err != nil {
		return err
	}
	var values []store.TagCount
	for _, c := range sum.Tags {
		if c.Tag.Key == key {
			values = append(values, c)
		}
	}
	r := e.view
	facts := []string{string(d.Type), "once per file"}
	if d.Several {
		facts[1] = "several per file"
	}
	switch {
	case d.Set:
		facts = append(facts, "set")
	case d.Held && len(files) == 0:
		facts = append(facts, "deduced on another device")
	default:
		facts = append(facts, "deduced from its values")
	}
	r.Heading("Key "+key+":", view.Where{}, append(facts, report.Plural(int64(len(values)), "value", "values"),
		filesCount(int64(len(files))))...)
	if d.Type == tags.TypeUnknown {
		sides, err := share.KeyDisagreement(ctx, s, key)
		if err != nil {
			return err
		}
		why := "its values were dates and other values"
		if len(sides) > 0 {
			var each []string
			for _, side := range sides {
				each = append(each, side.Device+" "+string(side.Type))
			}
			why = "devices disagree (" + strings.Join(each, ", ") + ")"
		}
		r.Count(view.Attention, "unknown: "+why+"; any value is taken until its type is set (filo tags set "+key+
			": date|string|list)")
	}
	k := tags.Key{Definition: d.Definition, Allowed: d.Allowed}
	var rows []view.TableRow
	if d.Type == tags.TypeList {
		values = listValues(d, values)
	}
	for _, v := range values {
		row := view.TableRow{Name: v.Tag.String(), Cells: []string{filesCount(v.Files)}}
		if k.Fits(key, v.Tag.Value) != "" {
			row.Attention = "does not fit"
		}
		rows = append(rows, row)
	}
	if len(rows) > 0 {
		r.Blank()
		r.Table(rows, true)
	}
	type unfit struct {
		f   store.KeyFile
		why string
	}
	var bad []unfit
	for _, f := range files {
		for _, why := range k.Unfit(key, f.Values) {
			bad = append(bad, unfit{f, why})
		}
	}
	if len(bad) > 0 {
		r.Blank()
		r.Section("Do not fit", report.Plural(int64(len(bad)), "value", "values"))
		for _, b := range bad {
			switch {
			case b.f.Path == "":
				r.Count(view.Attention, "a file with no path   "+b.why)
			case b.f.Missing:
				r.CountName(view.Attention, "", b.f.Path, " (missing)   "+b.why)
			default:
				r.CountName(view.Attention, "", b.f.Path, "   "+b.why)
			}
		}
	}
	switch {
	case len(bad) > 0:
		r.Blank()
		r.Next("Next: fix them with filo tag and filo untag, or change the key's definition with filo tags set")
	case d.Type == tags.TypeUnknown:
		r.Blank()
		r.Next("Next: filo tags set " + key + ": date|string|list gives it a type")
	}
	return nil
}

// listTags shows every tag in use with its count of files, and how many files have a tag and how many have none:
// bare tags one by one, a list key value by value with its allowed values no file has, and any other key one line
// (docs/design/tags.md, "Tag key definitions").
func (e *env) listTags(ctx context.Context, db string) error {
	s, err := e.open(ctx, db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	sum, err := s.TagSummary(ctx)
	if err != nil {
		return err
	}
	defs, err := s.TagKeys(ctx)
	if err != nil {
		return err
	}
	files, err := s.KeyFiles(ctx, "")
	if err != nil {
		return err
	}
	r := e.view
	untagged := report.Count(sum.Untagged) + " untagged"
	if len(sum.Tags) == 0 && len(defs) == 0 {
		r.Heading("Tags", view.Where{}, "none", untagged)
		r.Blank()
		r.Next("Next: filo tag FILE... TAG... tags files")
		return nil
	}
	r.Heading("Tags", view.Where{}, report.Count(int64(len(sum.Tags))),
		report.Plural(sum.Tagged, "file tagged", "files tagged"), untagged)
	r.Blank()
	byKey := map[string][]store.TagCount{}
	for _, c := range sum.Tags {
		byKey[c.Tag.Key] = append(byKey[c.Tag.Key], c)
	}
	def := map[string]store.TagKey{}
	for _, d := range defs {
		def[d.Key] = d
	}
	var rows []view.TableRow
	for _, c := range byKey[""] {
		rows = append(rows, view.TableRow{Name: c.Tag.String(), Cells: []string{"", filesCount(c.Files)}})
	}
	unfit := 0
	for _, key := range keysIn(sum.Tags, defs) {
		d, ok := def[key]
		if !ok { // a key with no definition: none has come here yet
			d = store.TagKey{Key: key, Definition: tags.Definition{Type: tags.TypeString}}
		}
		n := unfitCount(d, files[key])
		unfit += n
		row := view.TableRow{Name: key, Cells: []string{r.Join(keyFacts(r, d, byKey[key])...),
			filesCount(int64(len(files[key])))}}
		if n > 0 {
			row.Attention = pluralWord(n, "1 does not fit", fmt.Sprintf("%d do not fit", n))
		}
		if d.Type != tags.TypeList {
			rows = append(rows, row)
			continue
		}
		row.Cells = row.Cells[:1]
		rows = append(rows, row)
		for _, v := range listValues(d, byKey[key]) {
			rows = append(rows, view.TableRow{Indent: 2, Name: v.Tag.String(), Cells: []string{"", filesCount(v.Files)}})
		}
	}
	r.Table(rows, false, true)
	if unfit > 0 {
		r.Count(view.Attention, pluralWord(unfit, "1 value does not fit its key",
			fmt.Sprintf("%d values do not fit their key", unfit))+": filo tags info KEY: lists them")
	}
	return nil
}

func filesCount(n int64) string { return report.Plural(n, "file", "files") }

// keysIn is the keys of ts and of defs (a definition set on a key no file has), each once, in order.
func keysIn(ts []store.TagCount, defs []store.TagKey) []string {
	var keys []string
	for _, c := range ts {
		if c.Tag.Key != "" && !slices.Contains(keys, c.Tag.Key) {
			keys = append(keys, c.Tag.Key)
		}
	}
	for _, d := range defs {
		if !slices.Contains(keys, d.Key) {
			keys = append(keys, d.Key)
		}
	}
	slices.Sort(keys)
	return keys
}

// unfitCount is how many problems the files' values of d's key have with d: each value that does not fit its type,
// and each file with two values of a once key.
func unfitCount(d store.TagKey, files []store.KeyFile) int {
	k := tags.Key{Definition: d.Definition, Allowed: d.Allowed}
	n := 0
	for _, f := range files {
		n += len(k.Unfit(d.Key, f.Values))
	}
	return n
}

// keyFacts is a key's line in filo tags: its type, several if so, and, but for a list, a date key's first and last
// value, how many values, and why an unknown key is unknown (its values of both kinds; one whose values have been
// made one kind since stays unknown until its type is set).
func keyFacts(r *view.Renderer, d store.TagKey, values []store.TagCount) []string {
	facts := []string{string(d.Type)}
	if d.Several {
		facts = append(facts, "several")
	}
	if d.Type == tags.TypeList {
		return facts
	}
	var dates []string
	others := false
	for _, v := range values {
		if tags.IsDate(v.Tag.Value) {
			dates = append(dates, v.Tag.Value)
		} else {
			others = true
		}
	}
	switch {
	case d.Type == tags.TypeDate && len(dates) > 1:
		facts = append(facts, r.Range(slices.Min(dates), slices.Max(dates)))
	case d.Type == tags.TypeDate && len(dates) == 1:
		facts = append(facts, dates[0])
	case d.Type == tags.TypeUnknown && len(dates) > 0 && others:
		facts = append(facts, "dates and other values")
	}
	return append(facts, report.Plural(int64(len(values)), "value", "values"))
}

// listValues is a list key's values: those files have, and its allowed values no file has (none), in folded order.
func listValues(d store.TagKey, values []store.TagCount) []store.TagCount {
	out := slices.Clone(values)
	for _, a := range d.Allowed {
		if !slices.ContainsFunc(values, func(c store.TagCount) bool { return tags.Fold(c.Tag.Value) == tags.Fold(a) }) {
			out = append(out, store.TagCount{Tag: tags.Tag{Key: d.Key, Value: a}})
		}
	}
	slices.SortStableFunc(out, func(a, b store.TagCount) int { return cmp.Compare(a.Tag.Folded(), b.Tag.Folded()) })
	return out
}

// renameTag is filo tags rename OLD NEW, across every file that has OLD: it asks first when NEW is a tag (or key)
// some file has already, since the two then merge and cannot be told apart again (docs/design/tags.md, "filo tags
// rename").
func (e *env) renameTag(ctx context.Context, db, oldArg, newArg string, yes bool) error {
	old, err := tags.ParseRemoval(oldArg)
	if err != nil {
		return usageError{"OLD " + err.Error()}
	}
	to, err := tags.ParseRemoval(newArg)
	if err != nil {
		return usageError{"NEW " + err.Error()}
	}
	if old.AnyValue != to.AnyValue {
		return usageError{"give both as key: to rename a key (filo tags rename sendr: sender:), or both as tags"}
	}
	if old.AnyValue && old.Key == to.Key {
		return usageError{"OLD and NEW are the same key: nothing to rename"}
	}
	s, err := e.open(ctx, db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	r := e.view
	confirm := func(res store.Renamed) (bool, error) {
		if res.Existing == 0 {
			if e.dryRun {
				r.Heading("Rename "+old.String(), view.Where{}, "to "+to.String(),
					report.Plural(int64(res.Files+res.Respelled), "file", "files"))
				r.Blank()
				r.Next("Dry run: nothing changed.")
				return false, nil
			}
			return true, nil
		}
		r.Heading("Merge "+old.String()+" into "+to.String(), view.Where{},
			report.Plural(int64(res.Files), "file has", "files have")+" "+old.String(),
			report.Plural(int64(res.Existing), "file has", "files have")+" "+to.String()+" already")
		return e.confirmChange(ctx, fmt.Sprintf("Merge %s into %s? They cannot be told apart again.", old, to),
			yes, nil)
	}
	res, err := s.RenameTag(ctx, old, to, now(), confirm)
	if errors.Is(err, store.ErrNoSuchTag) {
		what := "the tag " + old.String()
		if old.AnyValue {
			what = "a tag with the key " + old.String()
		}
		return fmt.Errorf("no file has %s (filo tags lists them)", what)
	}
	if err != nil {
		return err
	}
	if len(res.Misfits) > 0 {
		return tagMisfits(r, res.Misfits, "tags rename")
	}
	if res.Files+res.Respelled == 0 {
		r.Outcome("Unchanged", to.String()+" is spelled so already")
		return nil
	}
	if !res.Applied { // declined, or a dry run: said so already
		return nil
	}
	r.Outcome("Done", renamedFacts(old, to, res)...)
	return nil
}

// renamedFacts are what a rename did, or would do: the files renamed, merged and respelled.
func renamedFacts(old, to tags.Search, res store.Renamed) []string {
	facts := []string{"renamed " + old.String() + " to " + to.String(), report.Plural(int64(res.Files), "file",
		"files")}
	if res.Merged > 0 {
		had := " had " + to.String() + " already"
		if to.AnyValue {
			had = " had the same value under " + to.String() + " already"
		}
		facts = append(facts, report.Plural(int64(res.Merged), "file", "files")+had)
	}
	if res.Respelled > 0 {
		facts = append(facts, report.Plural(int64(res.Respelled), "other file", "other files")+" respelled")
	}
	return facts
}

// setKey is filo tags set KEY: date|string|list|once|several (docs/design/tags.md, "Changing a definition"): refused,
// listing the files, when a value the files have now would not fit.
func (e *env) setKey(ctx context.Context, db, key, word string) error {
	var typ tags.Type
	several := false
	switch word {
	case "date", "string", "list":
		typ = tags.Type(word)
	case "once":
	case "several":
		several = true
	case "unknown":
		return usageError{"a key is never set to unknown: set it to date, string or list"}
	default:
		return usageError{fmt.Sprintf("%q is not date, string, list, once or several", word)}
	}
	s, err := e.open(ctx, db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	var c store.KeyChange
	if typ != "" {
		c, err = s.SetKeyType(ctx, key, typ, now())
	} else {
		c, err = s.SetKeySeveral(ctx, key, several, now())
	}
	if err != nil {
		return err
	}
	r := e.view
	what := key + ": is " + word + " per file"
	if typ != "" {
		what = key + ": is a " + word
	}
	if len(c.Unfit) > 0 {
		why := report.Plural(int64(len(c.Unfit)), "file has", "files have") + " values of " + key + ": that are not dates"
		if typ == "" {
			why = report.Plural(int64(len(c.Unfit)), "file has", "files have") + " more than one value of " + key + ":"
		}
		return keyRefused(r, why, key, c.Unfit, "Next: fix them with filo tag and filo untag, then run filo tags set again")
	}
	if !c.Changed {
		r.Outcome("Unchanged", what+" already")
		return nil
	}
	facts := []string{what}
	if c.Before == nil || !c.Before.Set {
		facts = append(facts, "set, so kept when no file has it")
	}
	if typ != tags.TypeList {
		r.Outcome("Done", facts...)
		return nil
	}
	r.Outcome("Done", append(facts, report.Plural(int64(len(c.After.Allowed)), "allowed value", "allowed values"))...)
	r.Blank()
	if len(c.After.Allowed) == 0 {
		r.Next("Next: filo tags add " + key + ":VALUE gives it an allowed value")
		return nil
	}
	rows := make([]view.TableRow, len(c.After.Allowed))
	for i, v := range c.After.Allowed {
		rows[i] = view.TableRow{Name: tags.Tag{Key: key, Value: v}.String()}
	}
	r.Table(rows)
	return nil
}

// addKeyValue is filo tags add KEY:VALUE, an allowed value for a list key.
func (e *env) addKeyValue(ctx context.Context, db string, t tags.Tag) error {
	s, err := e.open(ctx, db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	c, err := s.AddKeyValue(ctx, t.Key, t.Value, now())
	if errors.Is(err, store.ErrNotList) {
		return notList(t.Key)
	}
	if err != nil {
		return err
	}
	r := e.view
	i := slices.IndexFunc(c.After.Allowed, func(v string) bool { return tags.Fold(v) == t.Folded() })
	added := tags.Tag{Key: t.Key, Value: c.After.Allowed[i]}
	if !c.Changed {
		r.Outcome("Unchanged", added.String()+" is one of "+t.Key+":'s values already")
		return nil
	}
	facts := []string{"added " + added.String() + " to " + t.Key + ":'s values",
		report.Plural(int64(len(c.After.Allowed)), "allowed value", "allowed values")}
	if added.Value != t.Value {
		facts = append(facts, "spelled as a file has it")
	}
	r.Outcome("Done", facts...)
	return nil
}

// removeKey is filo tags remove KEY:VALUE, an allowed value of a list key, or KEY:, a definition the person set; each
// refused while a file has it.
func (e *env) removeKey(ctx context.Context, db string, q tags.Search) error {
	s, err := e.open(ctx, db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	r := e.view
	if q.AnyValue {
		c, err := s.RemoveKey(ctx, q.Key, now())
		switch {
		case errors.Is(err, store.ErrNoKeyDefinition):
			return fmt.Errorf("no file has a tag with the key %s: and it has no definition (filo tags lists the keys)",
				q.Key)
		case errors.Is(err, store.ErrKeyDeduced):
			return fmt.Errorf("%s:'s definition was deduced from its values, not set: it goes with the key's last value",
				q.Key)
		case err != nil:
			return err
		case len(c.Unfit) > 0:
			return keyRefused(r, report.Plural(int64(len(c.Unfit)), "file has", "files have")+" "+q.Key+":", q.Key,
				c.Unfit, "Next: a definition you set is removed once no file has the key (filo untag FILE... "+
					q.Key+":)")
		}
		r.Outcome("Done", "removed the definition of "+q.Key+":")
		return nil
	}
	t := tags.Tag{Key: q.Key, Value: q.Value}
	c, err := s.RemoveKeyValue(ctx, q.Key, q.Value, now())
	switch {
	case errors.Is(err, store.ErrNotList):
		return notList(q.Key)
	case errors.Is(err, store.ErrNotAllowed):
		return fmt.Errorf("%s is not one of %s:'s values (filo tags info %s: lists them)", t, q.Key, q.Key)
	case err != nil:
		return err
	case len(c.Unfit) > 0:
		return keyRefused(r, report.Plural(int64(len(c.Unfit)), "file has", "files have")+" "+t.String(), q.Key,
			c.Unfit, "Next: untag them, or rename the tag with filo tags rename, then run filo tags remove again")
	}
	i := slices.IndexFunc(c.Before.Allowed, func(v string) bool { return tags.Fold(v) == t.Folded() })
	r.Outcome("Done", "removed "+tags.Tag{Key: q.Key, Value: c.Before.Allowed[i]}.String()+" from "+q.Key+":'s values",
		report.Plural(int64(len(c.After.Allowed)), "allowed value", "allowed values"))
	return nil
}

func notList(key string) error {
	return fmt.Errorf("%s: is not a list (filo tags set %s: list makes it one)", key, key)
}

// keyRefused says why a change of a key's definition was refused, nothing changed: the files, each with its values
// of the key.
func keyRefused(r *view.Renderer, why, key string, files []store.KeyFile, next string) error {
	r.Note(view.Refused, "Nothing was changed: "+why)
	for _, f := range files {
		has := make([]string, len(f.Values))
		for i, v := range f.Values {
			has[i] = tags.Tag{Key: key, Value: v}.String()
		}
		after := "   " + strings.Join(has, "; ")
		switch {
		case f.Path == "":
			r.Count(view.Refused, "a file with no path"+after)
		case f.Missing:
			r.CountName(view.Refused, "", f.Path, " (missing)"+after)
		default:
			r.CountName(view.Refused, "", f.Path, after)
		}
	}
	r.Blank()
	r.Next(next)
	return errReported
}
