package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Listing the register's snapshots, for filo snapshots and the restore (docs/design/register-snapshots.md,
// "Restoring"). Listing never opens the register: each file is read with Peek.

// SnapshotKind is which kind of copy of the register a snapshot is.
type SnapshotKind int

const (
	KindSnapshot      SnapshotKind = iota // a rotated snapshot, taken at the end of a run that changed the register
	KindBeforeUpgrade                     // kept before a schema upgrade, outside the rotation
	KindBeforeRestore                     // the register as it was before a restore, outside the rotation
)

// beforeRestorePrefix starts the name of the copy of the register kept by a restore.
const beforeRestorePrefix = snapPrefix + "before-restore-"

// SnapshotFile is one snapshot in the snapshot directory: its file name, absolute path, the time in its name (UTC),
// its kind, and what Peek found in it (State and Version), or Problem when it could not be read.
type SnapshotFile struct {
	Name    string
	Path    string
	Time    time.Time
	Kind    SnapshotKind
	State   PeekState
	Version int
	Problem string
}

// Restorable reports whether this filo can restore the snapshot: it opens it as it is, or after an upgrade.
func (f SnapshotFile) Restorable() bool {
	return f.Problem == "" && (f.State == PeekCurrent || f.State == PeekUpgrade)
}

// snapshotKind reads the kind and time of a snapshot from its file name. Only the names filo writes match.
func snapshotKind(name string) (SnapshotKind, time.Time, bool) {
	if t, ok := snapTime(name); ok {
		return KindSnapshot, t, true
	}
	stamp := func(s string) (time.Time, bool) {
		s, ok := strings.CutSuffix(s, snapSuffix)
		if !ok {
			return time.Time{}, false
		}
		t, err := time.ParseInLocation(snapLayout, s, time.UTC)
		return t, err == nil && t.Format(snapLayout) == s
	}
	if s, ok := strings.CutPrefix(name, beforeRestorePrefix); ok {
		t, ok := stamp(s)
		return KindBeforeRestore, t, ok
	}
	if s, ok := strings.CutPrefix(name, snapPrefix+"v"); ok {
		v, rest, ok := strings.Cut(s, "-before-upgrade-")
		if n, err := strconv.Atoi(v); !ok || err != nil || n < 0 || strconv.Itoa(n) != v {
			return 0, time.Time{}, false
		}
		t, ok := stamp(rest)
		return KindBeforeUpgrade, t, ok
	}
	return 0, time.Time{}, false
}

// ListSnapshots lists the snapshots of the register at dbPath ("" = the default), newest first, without opening,
// creating or locking the register or changing anything in the snapshot directory. No snapshot directory is an
// empty list; one that is a symlink, not a directory or another user's is refused, as when snapshots are written.
func ListSnapshots(ctx context.Context, dbPath string) ([]SnapshotFile, error) {
	if dbPath == "" {
		def, err := DefaultDBPath()
		if err != nil {
			return nil, err
		}
		dbPath = def
	}
	path, err := resolveExisting(dbPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // no data directory: no register, no snapshots
	}
	if err != nil {
		return nil, err
	}
	dir := SnapshotDir(path)
	entries, err := readSnapshotDir(dir)
	if err != nil || entries == nil {
		return nil, err
	}
	var out []SnapshotFile
	for _, e := range entries {
		kind, t, ok := snapshotKind(e.Name())
		if !ok || !e.Type().IsRegular() {
			continue
		}
		f := SnapshotFile{Name: e.Name(), Path: filepath.Join(dir, e.Name()), Time: t, Kind: kind}
		p, err := Peek(ctx, f.Path)
		if err != nil {
			f.Problem = err.Error()
		} else {
			f.State, f.Version = p.State, p.Version
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b SnapshotFile) int {
		if c := b.Time.Compare(a.Time); c != 0 {
			return c
		}
		return strings.Compare(b.Name, a.Name)
	})
	return out, nil
}

// readSnapshotDir lists the snapshot directory as it is, changing nothing: nil when there is none. One that is a
// symlink, not a directory, or another user's is refused (see snapshotDir).
func readSnapshotDir(dir string) ([]fs.DirEntry, error) {
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a directory (a symlink or a file is in its place)", dir)
	}
	if !ownedByUser(fi) {
		return nil, fmt.Errorf("%s belongs to another user", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if entries == nil {
		entries = []fs.DirEntry{}
	}
	return entries, nil
}

// WhyNotRestorable says why this filo cannot restore f.
func (f SnapshotFile) WhyNotRestorable() string {
	switch {
	case f.Problem != "":
		return "it cannot be read (" + f.Problem + ")"
	case f.State == PeekNoMigration:
		return "its schema " + strconv.Itoa(f.Version) + " is too old for this filo"
	case f.State == PeekNewer:
		return "it was made by a newer filo (schema " + strconv.Itoa(f.Version) + ")"
	}
	return "it is not a filo register"
}
