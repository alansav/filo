package tagindex

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/walk"
)

// ErrSkipped is a directory its root's settings skip (hidden or ignored), so its files are not in the register.
var ErrSkipped = errors.New("skipped by its root's settings")

// ExistsError is a page or pages directory of a new index that is on the disk already: it would be Filo's, and it
// is not.
type ExistsError struct{ Rel string } // relative to the root

func (e ExistsError) Error() string { return e.Rel + " exists already" }

// Add records a tag index named name on directory dir of root (filo indexes add), not written yet: one removed on
// another device whose pages this device wrote are left is kept again, its pages written over; otherwise its page
// and its pages directory must not be on the disk (ExistsError). An index of that name there already, in any case,
// is store.ErrIndexExists.
func Add(ctx context.Context, s *store.Store, root store.Root, dir, name string, now time.Time) (store.TagIndex,
	error) {
	if dir != "" && walk.SkipsPath(dir, root.IncludeHidden, root.Ignore) {
		return store.TagIndex{}, ErrSkipped
	}
	all, err := s.TagIndexes(ctx)
	if err != nil {
		return store.TagIndex{}, err
	}
	var again *store.TagIndex // the last that matches (names differing in case can meet when roots merge)
	for i, old := range all {
		if old.RootID == root.ID && old.Dir == dir && strings.EqualFold(old.Name, name) && old.RemovedBy != "" {
			again = &all[i]
		}
	}
	if again != nil {
		if err := s.SetIndexRemovedBy(ctx, again.ID, ""); err != nil {
			return store.TagIndex{}, err
		}
		return s.TagIndex(ctx, again.ID)
	}
	ix := store.TagIndex{RootPath: root.Path, Dir: dir, Name: name}
	for _, p := range []string{ix.Page(), ix.PagesDir()} {
		if _, err := os.Lstat(ix.Abs(p)); err == nil {
			return store.TagIndex{}, ExistsError{Rel: ix.Rel(p)}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return store.TagIndex{}, fmt.Errorf("%s cannot be looked at: %w", ix.Abs(p), err)
		}
	}
	return s.AddTagIndex(ctx, root.ID, dir, name, now)
}

// Away says whether an index's directory is away (filo indexes remove): Unreachable, its root cannot be reached
// (not mounted: Why says so), so its files cannot be removed; Gone, its directory is no longer on the disk, and its
// pages with it. Neither: its files are there to be removed.
type Away struct {
	Unreachable bool
	Why         string
	Gone        bool
}

// AwayOf checks ix's root and directory on the disk.
func AwayOf(ctx context.Context, s *store.Store, ix store.TagIndex) (Away, error) {
	roots, err := s.Roots(ctx)
	if err != nil {
		return Away{}, err
	}
	for _, rt := range roots {
		if rt.ID != ix.RootID {
			continue
		}
		if err := store.CheckRoot(rt); err != nil {
			why := err.Error()
			if errors.Is(err, store.ErrNotMounted) {
				why = rt.MountPath + " is not mounted"
			}
			return Away{Unreachable: true, Why: why}, nil
		}
	}
	_, err = os.Lstat(ix.DirAbs())
	return Away{Gone: errors.Is(err, fs.ErrNotExist)}, nil
}
