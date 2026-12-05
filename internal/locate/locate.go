// Package locate finds what a path typed on a command line names in the register: its root and its path there, a
// file, a directory, a root, a rule's directory or a tag index. Each command words a refusal its own way, from the
// errors here.
package locate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/walk"
)

// OutsideError is a path in no root.
type OutsideError struct{ Path string }

func (e OutsideError) Error() string { return e.Path + " is not in the register (outside every root)" }

// Path maps an absolute path to its root and its path in it, and says whether it is a directory on disk (a root is
// one). A path on disk is found through its directory (itself, for a directory), which resolves symlinks above it as
// a scan saw them. One not on disk (missing, deleted by filo), or that cannot be looked at (in a directory filo
// cannot read), through the deepest directory above it that is on disk, resolved the same way, so a symlinked or
// bind-mounted way into a root finds it either way; failing that, by the path alone. A path in no root is an
// OutsideError.
func Path(ctx context.Context, s *store.Store, p string) (store.Root, string, bool, error) {
	outside := func(err error) error {
		if errors.Is(err, store.ErrNoRoot) {
			return OutsideError{p}
		}
		return err
	}
	fi, err := os.Lstat(p)
	switch {
	case err == nil && fi.IsDir():
		root, rel, err := s.Resolve(ctx, p)
		return root, rel, true, outside(err)
	case err == nil:
		root, dir, err := s.Resolve(ctx, filepath.Dir(p))
		if err != nil {
			return store.Root{}, "", false, outside(err)
		}
		return root, path.Join(dir, filepath.Base(p)), false, nil
	}
	root, rel, err := gone(ctx, s, p)
	return root, rel, rel == "" && err == nil, outside(err)
}

// gone finds the root of a path not on disk: through the deepest directory above it that is, if that resolves to a
// root, else by the path alone (store.Locate).
func gone(ctx context.Context, s *store.Store, p string) (store.Root, string, error) {
	rest := []string{filepath.Base(p)}
	for dir := filepath.Dir(p); ; dir = filepath.Dir(dir) {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			if root, rel, err := s.Resolve(ctx, dir); err == nil {
				return root, path.Join(append([]string{rel}, rest...)...), nil
			}
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
	}
	return s.Locate(ctx, p)
}

// Why the register holds no file at a path in a root (see NotAFile).
var (
	ErrHasFiles   = errors.New("the register holds files under it: a directory")
	ErrSkipped    = errors.New("its root's settings skip it")
	ErrNotScanned = errors.New("not in the register yet")
)

// NotAFile says why the register holds no file at rel in root: ErrHasFiles (a directory, perhaps gone from the disk,
// whose files it holds), ErrSkipped or ErrNotScanned.
func NotAFile(ctx context.Context, s *store.Store, root store.Root, rel string) error {
	if has, err := s.HasFilesUnder(ctx, root.ID, rel); err != nil {
		return err
	} else if has {
		return ErrHasFiles
	}
	if walk.SkipsPath(rel, root.Settings.IncludeHidden, root.Settings.Ignore) {
		return ErrSkipped
	}
	return ErrNotScanned
}

// InsideRootError is a directory inside a root given where a root is wanted.
type InsideRootError struct {
	Path string // the directory, absolute
	Root string // the root it is in
}

func (e InsideRootError) Error() string {
	return e.Path + " is inside the root " + e.Root + ", not a root itself"
}

// Root finds the root a typed DIR names: as store.RootAt does, or, when the directory cannot be read (its disk not
// mounted, or gone), by its path as typed, so a root that is not reachable can still be removed or have its ignore
// list changed. A directory inside a root is an InsideRootError (docs/design/roots.md, "Removing a root").
func Root(ctx context.Context, s *store.Store, arg string) (store.Root, error) {
	root, err := s.RootAt(ctx, arg)
	if errors.Is(err, store.ErrNoRoot) {
		if in, rel, rerr := s.Resolve(ctx, arg); rerr == nil && rel != "" {
			return store.Root{}, InsideRootError{Path: store.AbsPath(in.Path, rel), Root: in.Path}
		}
	}
	if err == nil || errors.Is(err, store.ErrNoRoot) {
		return root, err
	}
	abs, aerr := filepath.Abs(arg)
	if aerr != nil {
		return store.Root{}, aerr
	}
	roots, rerr := s.Roots(ctx)
	if rerr != nil {
		return store.Root{}, rerr
	}
	for _, rt := range roots {
		if rt.Path == filepath.Clean(abs) {
			return rt, nil
		}
	}
	return store.Root{}, err
}

// RuleDir is the directory a rule is for, at the absolute path p: a directory on disk, in a root; with gone, one no
// longer on the disk (or on a root that cannot be reached) is found by its path alone, so its rules can still be
// listed, moved or removed.
func RuleDir(ctx context.Context, s *store.Store, p string, gone bool) (store.Root, string, error) {
	fi, statErr := os.Stat(p)
	switch {
	case statErr == nil && !fi.IsDir():
		return store.Root{}, "", fmt.Errorf("%s is not a directory: a rule is for a directory's files", p)
	case statErr == nil || !gone:
		return s.Resolve(ctx, p)
	}
	return s.Locate(ctx, p)
}

// IndexDir is the directory a tag index is for, at the absolute path p: a directory on disk, in a root.
func IndexDir(ctx context.Context, s *store.Store, p string) (store.Root, string, error) {
	fi, err := os.Stat(p)
	switch {
	case err != nil:
		return store.Root{}, "", fmt.Errorf("%s: %w", p, err)
	case !fi.IsDir():
		return store.Root{}, "", fmt.Errorf("%s is not a directory: an index is for a directory's files", p)
	}
	return s.Resolve(ctx, p)
}

// SeveralIndexesError is a directory with more than one tag index, where one must be named.
type SeveralIndexesError struct {
	Where string // the directory, absolute
	Names []string
}

func (e SeveralIndexesError) Error() string {
	return fmt.Sprintf("%s has %d indexes: give one", e.Where, len(e.Names))
}

// Index is the tag index on the directory at the absolute path p named name (in any case), or its only one when name
// is "" (SeveralIndexesError when it has more). With gone, a directory no longer on the disk, or on a root that
// cannot be reached (not mounted), is found by its path alone, so its index can still be removed.
func Index(ctx context.Context, s *store.Store, p, name string, gone bool) (store.TagIndex, error) {
	root, dir, err := IndexDir(ctx, s, p)
	if err != nil && gone {
		root, dir, err = s.Locate(ctx, p)
	}
	if err != nil {
		return store.TagIndex{}, err
	}
	all, err := s.TagIndexes(ctx)
	if err != nil {
		return store.TagIndex{}, err
	}
	var here []store.TagIndex
	var names []string
	for _, ix := range all {
		if ix.RootID == root.ID && ix.Dir == dir && (name == "" || strings.EqualFold(ix.Name, name)) {
			here = append(here, ix)
			names = append(names, ix.Name)
		}
	}
	where := store.AbsPath(root.Path, dir)
	switch {
	case len(here) == 1:
		return here[0], nil
	case len(here) == 0 && name != "":
		return store.TagIndex{}, next.Wrap(fmt.Errorf("%s has no index named %s", where, name), next.ListIndexes, "")
	case len(here) == 0:
		return store.TagIndex{}, next.Wrap(fmt.Errorf("%s has no index", where), next.ListIndexes, "")
	}
	return store.TagIndex{}, SeveralIndexesError{Where: where, Names: names}
}

// ErrDirectory is a path that names a directory where a file was wanted: one on the disk, or one the register holds
// files under.
var ErrDirectory = errors.New("a directory")

// File is the file at the absolute path p as the register shows it (on day): the file there now, or the last one
// there if none has been since. A path outside every root is an OutsideError; a directory is ErrDirectory; a path
// not in the register is ErrSkipped or ErrNotScanned, as NotAFile says.
func File(ctx context.Context, s *store.Store, p, day string) (Found, error) {
	root, rel, isDir, err := Path(ctx, s, p)
	if err != nil {
		return Found{}, err
	}
	if isDir {
		return Found{}, ErrDirectory
	}
	sh, err := s.ShowFile(ctx, root.ID, rel, day)
	if errors.Is(err, store.ErrNotInRegister) {
		if err := NotAFile(ctx, s, root, rel); errors.Is(err, ErrHasFiles) {
			return Found{}, ErrDirectory
		} else if err != nil {
			return Found{}, err
		}
	}
	return Found{Shown: sh, Root: root, Rel: rel}, err
}

// Found is a file found by its path: Root and Rel are the path's.
type Found struct {
	store.Shown
	Root store.Root
	Rel  string
}

// Moved says the file is present at another path now: that path names something else now, or nothing, so a change
// to it is not made by its old path.
func (f Found) Moved() bool { return f.Present && (f.RootID != f.Root.ID || f.Path != f.Rel) }
