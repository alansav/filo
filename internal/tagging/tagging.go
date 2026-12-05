// Package tagging tags and untags files given by their paths (filo tag and filo untag): it finds each file, registers
// one filo has not seen yet, checks the tags against their keys' definitions, and tags or untags them all at once.
package tagging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/alansav/filo/internal/locate"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Target is a file to tag or untag.
type Target struct {
	Root    store.Root
	Rel     string
	ID      int64              // 0 until a file not seen yet is registered
	pending *reconcile.Pending // a file not seen yet: registered by Apply
}

// Path is the target's absolute path.
func (t Target) Path() string { return filepath.Join(t.Root.Path, filepath.FromSlash(t.Rel)) }

// Refused is a file that cannot be tagged, and why.
type Refused struct {
	Path   string
	Reason next.Reason
}

// Targets finds the files at paths (absolute): each once, even by two paths (a symlinked directory). A file that
// cannot be tagged (or untagged) is refused with why: not on the disk, a symlink, a directory, not a regular file,
// outside every root, or, to untag, not in the register at that path. A file filo has not seen yet is to be
// registered (to tag), unless it cannot be registered by itself (see reconcile.PrepareFile).
func Targets(ctx context.Context, s *store.Store, paths []string, add bool, today string) ([]Target, []Refused,
	error) {
	var targets []Target
	var refused []Refused
	seen := map[string]bool{}
	type place struct {
		root int64
		rel  string
	}
	at := map[place]bool{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		t, why, err := target(ctx, s, p, add, today)
		if why == (next.Reason{}) && err == nil {
			if at[place{t.Root.ID, t.Rel}] {
				continue
			}
			at[place{t.Root.ID, t.Rel}] = true
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			return nil, nil, err
		}
		if why != (next.Reason{}) {
			refused = append(refused, Refused{Path: p, Reason: why})
			continue
		}
		targets = append(targets, t)
	}
	return targets, refused, nil
}

// target finds the file at p to tag (add) or untag, or says why it cannot be.
func target(ctx context.Context, s *store.Store, p string, add bool, today string) (Target, next.Reason, error) {
	fi, err := os.Lstat(p)
	switch {
	case err != nil:
		return Target{}, next.Text("not on the disk"), nil
	case fi.Mode()&os.ModeSymlink != 0:
		return Target{}, next.Text("a symlink: give the file it points to"), nil
	case fi.IsDir():
		return Target{}, next.With("a directory", next.TagTakesFiles, ""), nil
	case !fi.Mode().IsRegular():
		return Target{}, next.Text("not a regular file"), nil
	}
	root, rel, _, err := locate.Path(ctx, s, p)
	if errors.As(err, new(locate.OutsideError)) {
		return Target{}, next.Text("outside every root"), nil
	}
	if err != nil {
		return Target{}, next.Reason{}, err
	}
	t := Target{Root: root, Rel: rel}
	sh, err := s.ShowFile(ctx, root.ID, rel, today)
	switch {
	case err == nil && sh.Present && sh.RootID == root.ID && sh.Path == rel:
		t.ID = sh.FileID
		return t, next.Reason{}, nil
	case err != nil && !errors.Is(err, store.ErrNotInRegister):
		return Target{}, next.Reason{}, err
	case !add:
		return Target{}, next.Text("not in the register at this path: it has no tags"), nil
	}
	// Not at this path in the register now: a file filo has not seen yet, registered by itself.
	pending, why, err := reconcile.PrepareFile(ctx, s, root, rel)
	if err != nil || why != (next.Reason{}) {
		return Target{}, why, err
	}
	t.pending = pending
	return t, next.Reason{}, nil
}

// Result is what Apply did.
type Result struct {
	store.TagResult                      // Changed: the files whose tags changed, every file registered among them
	Misfits         []store.Misfit       // the tags break their keys' definitions: nothing was changed
	Registered      int                  // files filo had not seen, registered
	CopyTags        int                  // of them, those that took the tags of copies that differed as well
	Fresh           map[int64]bool       // the files registered
	Current         map[int64][]tags.Tag // every target's tags after
}

// Apply tags the targets with adds (add), or untags removes from them: to tag, the tags are checked against the
// keys' definitions before anything is written (Misfits: nothing changed), then the files not seen yet are
// registered (with their copies' tags), then all are tagged. now dates the decisions; today is the local date.
func Apply(ctx context.Context, s *store.Store, targets []Target, add bool, adds []tags.Tag, removes []tags.Search,
	now time.Time, today string) (Result, error) {
	var res Result
	if add {
		ids := make([]int64, len(targets))
		for i, t := range targets {
			ids[i] = t.ID
		}
		ms, err := s.CheckTags(ctx, ids, adds)
		if err != nil || len(ms) > 0 {
			res.Misfits = ms
			return res, err
		}
	}
	res.Fresh = map[int64]bool{}
	for i := range targets {
		t := &targets[i]
		if t.pending == nil {
			continue
		}
		sum, err := t.pending.Register(ctx, s)
		if err != nil {
			return res, err
		}
		sh, err := s.ShowFile(ctx, t.Root.ID, t.Rel, today)
		if err != nil {
			return res, err
		}
		t.ID = sh.FileID
		t.pending = nil
		res.Fresh[t.ID] = true
		res.Registered++
		res.CopyTags += sum.CopyTags
	}
	ids := make([]int64, len(targets))
	for i, t := range targets {
		ids[i] = t.ID
	}
	var err error
	if add {
		res.TagResult, err = s.TagNewFiles(ctx, ids, res.Fresh, adds, now)
	} else {
		res.TagResult, err = s.UntagFiles(ctx, ids, removes, now)
	}
	if err != nil {
		return res, err
	}
	if len(res.TagResult.Misfits) > 0 {
		res.Misfits = res.TagResult.Misfits
		return res, nil
	}
	for id := range res.Fresh {
		res.Changed[id] = true // new to the register, with its tags (some perhaps its copies')
	}
	res.Current, err = s.FileTags(ctx, ids)
	return res, err
}

// Unfit is a file registered by Apply whose tags, its copies' and the ones typed, break their keys' definitions.
type Unfit struct{ Path, Why string }

// FreshUnfits are the files Apply registered whose tags break their keys' definitions: kept, for the person to fix
// (docs/design/tags.md, "Tag key definitions").
func FreshUnfits(ctx context.Context, s *store.Store, targets []Target, res Result) ([]Unfit, error) {
	if len(res.Fresh) == 0 {
		return nil, nil
	}
	defs, err := s.TagKeys(ctx)
	if err != nil {
		return nil, err
	}
	var out []Unfit
	for _, t := range targets {
		if !res.Fresh[t.ID] {
			continue
		}
		byKey := map[string][]string{}
		var keys []string
		for _, tg := range res.Current[t.ID] {
			if _, ok := byKey[tg.Key]; !ok {
				keys = append(keys, tg.Key)
			}
			byKey[tg.Key] = append(byKey[tg.Key], tg.Value)
		}
		for _, key := range keys {
			i := slices.IndexFunc(defs, func(d store.TagKey) bool { return d.Key == key })
			if key == "" || i < 0 {
				continue
			}
			k := tags.Key{Definition: defs[i].Definition, Allowed: defs[i].Allowed}
			for _, why := range k.Unfit(key, byKey[key]) {
				out = append(out, Unfit{Path: t.Path(), Why: why})
			}
		}
	}
	return out, nil
}

// Respell is the tags typed as they are written now: each in the spelling first typed for it (rs), once.
func Respell(typed []tags.Tag, rs []store.Respelled) []tags.Tag {
	var out []tags.Tag
	for _, t := range typed {
		for _, r := range rs {
			if r.Typed == t {
				t = r.Spelled
			}
		}
		dup := false
		for _, o := range out {
			dup = dup || o.Same(t)
		}
		if !dup {
			out = append(out, t)
		}
	}
	return out
}
