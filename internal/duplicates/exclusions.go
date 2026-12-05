package duplicates

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/alansav/filo/internal/store"
)

// Groups is the number of duplicate groups before and after a change.
type Groups struct{ Before, After int }

// Excluded is what Exclude did with a directory.
type Excluded struct {
	Already  bool     // excluded already, by Covering: nothing done
	Covering string   // the exclusion covering it: dir itself, or a directory above it ("" is the root)
	Replaced []string // the exclusions under it it replaced
	Files    int64    // the files under it
	Groups
}

// Exclude leaves directory dir of root out of the duplicates (filo duplicates exclude DIR), replacing the exclusions
// under it, unless an exclusion already covers it.
func Exclude(ctx context.Context, s *store.Store, root store.Root, dir string, now time.Time) (Excluded, error) {
	var x Excluded
	if covering, ok, err := s.Exclusion(ctx, root.ID, dir); err != nil || ok {
		x.Already, x.Covering = ok, covering
		return x, err
	}
	var err error
	if x.Before, err = s.GroupCount(ctx); err != nil {
		return x, err
	}
	if x.Replaced, err = s.Exclude(ctx, root.ID, dir, now); err != nil {
		return x, err
	}
	return x, x.counts(ctx, s, root, dir)
}

// counts fills in the groups after and the files under dir.
func (x *Excluded) counts(ctx context.Context, s *store.Store, root store.Root, dir string) error {
	var err error
	if x.After, err = s.GroupCount(ctx); err != nil {
		return err
	}
	x.Files, _, err = s.FilesUnder(ctx, root.ID, dir)
	return err
}

// IncludedDir is what IncludeDir did with a directory.
type IncludedDir struct {
	Root     store.Root
	Dir      string   // relative to the root
	Done     bool     // its own exclusion was removed
	Covered  bool     // not excluded itself, but under Covering's exclusion: nothing done
	Covering string   // relative to the root ("" is the root)
	Under    []string // not excluded at all: the exclusions under it, if any; nothing done
	Files    int64    // done: the files under it
	Groups
}

// IncludeDir removes directory dir's own exclusion (filo duplicates include DIR), or says which exclusion covers it,
// or which are under it.
func IncludeDir(ctx context.Context, s *store.Store, root store.Root, dir string) (IncludedDir, error) {
	in := IncludedDir{Root: root, Dir: dir}
	covering, ok, err := s.Exclusion(ctx, root.ID, dir)
	switch {
	case err != nil:
		return in, err
	case ok && covering != dir:
		in.Covered, in.Covering = true, covering
		return in, nil
	case !ok:
		in.Under, err = s.ExclusionsUnder(ctx, root.ID, dir)
		return in, err
	}
	if in.Before, err = s.GroupCount(ctx); err != nil {
		return in, err
	}
	if _, err := s.Include(ctx, root.ID, dir); err != nil {
		return in, err
	}
	in.Done = true
	var x Excluded
	err = x.counts(ctx, s, root, dir)
	in.After, in.Files = x.After, x.Files
	return in, err
}

// What Include undid for a file.
const (
	IncludedNothing = iota // not marked always or kept as a separate file
	IncludedRecords        // its set of records
	IncludedAlways         // its content's always
)

// IncludedFile is what Include did for a file.
type IncludedFile struct {
	Root       store.Root
	Rel        string
	File       store.PresentFile
	Undid      int    // IncludedNothing, IncludedRecords or IncludedAlways
	Excluded   bool   // an exclusion covers the file: ExcludedBy's
	ExcludedBy string // relative to the root ("" is the root)
	Groups
}

// Include undoes whichever applies to the absolute path p (filo duplicates include PATH): a directory's exclusion
// (dir true, with IncludeDir's result), or, for a file, its whole set of records, or else its content's always. One
// call never undoes two things. p need not be on disk any more: an excluded directory since deleted or unmounted, or
// a record whose directory went, is found by its path alone (store.Locate). A path that is neither a file in the
// register nor an excluded directory is store.ErrNoFile.
func Include(ctx context.Context, s *store.Store, p string) (dir IncludedDir, isDir bool, file IncludedFile,
	err error) {
	fi, statErr := os.Stat(p)
	if statErr == nil && fi.IsDir() {
		root, rel, err := s.Resolve(ctx, p)
		if err != nil {
			return dir, true, file, err
		}
		dir, err = IncludeDir(ctx, s, root, rel)
		return dir, true, file, err
	}
	var root store.Root
	var rel string
	if statErr == nil {
		// A file on disk: found through its directory, which resolves symlinks above it as a scan saw them.
		var d string
		if root, d, err = s.Resolve(ctx, filepath.Dir(p)); err != nil {
			return dir, false, file, err
		}
		rel = path.Join(d, filepath.Base(p))
	} else {
		if root, rel, err = s.Locate(ctx, p); err != nil {
			return dir, false, file, err
		}
		// Gone from the disk: its own exclusion is still to be undone.
		if covering, ok, err := s.Exclusion(ctx, root.ID, rel); err != nil {
			return dir, false, file, err
		} else if ok && covering == rel {
			dir, err = IncludeDir(ctx, s, root, rel)
			return dir, true, file, err
		}
	}
	file = IncludedFile{Root: root, Rel: rel}
	if file.File, err = s.FileAt(ctx, root.ID, rel); err != nil {
		return dir, false, file, err
	}
	if file.Before, err = s.GroupCount(ctx); err != nil {
		return dir, false, file, err
	}
	switch {
	case file.File.RecordSet != 0:
		err = s.RemoveRecordSet(ctx, file.File.RecordSet)
		file.Undid = IncludedRecords
	case file.File.Always:
		err = s.RemoveAlways(ctx, file.File.Hash)
		file.Undid = IncludedAlways
	}
	if err != nil {
		return dir, false, file, err
	}
	if file.ExcludedBy, file.Excluded, err = s.Exclusion(ctx, root.ID, rel); err != nil {
		return dir, false, file, err
	}
	if file.Undid != IncludedNothing {
		file.After, err = s.GroupCount(ctx)
	}
	return dir, false, file, err
}
