// Package export writes the CSVs a person edits and gives back (filo export and filo duplicates export) and checks
// one given back: where an export may be written, the write itself, and which device a CSV is from.
package export

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
)

// Existing checks the file an export would replace at csvPath (docs/design/lifespan.md, "An existing FILE is
// replaced only after asking"): nil when there is none, so the export goes ahead; the file, to ask about, when it is a
// regular file; an error for anything else (a directory, a symlink, a device) and for the register at dbPath or one of
// its companion files.
func Existing(csvPath, dbPath string) (fs.FileInfo, error) {
	fi, err := os.Lstat(csvPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("check %s: %w", csvPath, err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file (a directory, link or device); choose another name",
			csvPath)
	}
	if registerFile(fi, csvPath, dbPath) {
		return nil, fmt.Errorf("%s is filo's register or one of its files; choose another name", csvPath)
	}
	return fi, nil
}

// registerFile reports whether fi, found at csvPath, is the register at dbPath, one of its companion files (SQLite's
// journal, WAL and shared memory, the lock) or a file in its snapshot directory. Compared as files, not names, so a
// symlinked directory on either path is no way round it.
func registerFile(fi fs.FileInfo, csvPath, dbPath string) bool {
	for _, p := range []string{dbPath, dbPath + "-journal", dbPath + "-wal", dbPath + "-shm", dbPath + ".lock"} {
		if other, err := os.Stat(p); err == nil && os.SameFile(fi, other) {
			return true
		}
	}
	dir, err := os.Stat(filepath.Dir(csvPath))
	snaps, err2 := os.Stat(dbPath + ".snapshots")
	return err == nil && err2 == nil && os.SameFile(dir, snaps)
}

// Write writes csvPath and records the export: record stores it and calls the function it is given with the
// export's ID, which writes the CSV through writeCSV. With asked nil, csvPath is created and never replaces a file;
// otherwise the CSV is written to a temporary file next to it and, once the export is recorded, renamed over it if
// csvPath is still the file asked describes, so a failure or a crash never leaves half a CSV. A failed write leaves
// the old file as it was (or removes the new one) and records nothing.
func Write(csvPath string, asked fs.FileInfo, record func(write func(int64) error) (int64, error),
	writeCSV func(w io.Writer, id int64) error) (int64, error) {
	var file *os.File
	var err error
	if asked == nil {
		// O_EXCL: a file that appeared since the check is never overwritten, whatever it is.
		file, err = os.OpenFile(csvPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return 0, fmt.Errorf("%s was created by something else while filo was exporting; nothing exported",
				csvPath)
		}
	} else {
		// CreateTemp makes the file with mode 0600, in the same directory so the rename stays on one filesystem. A
		// short fixed name: one built from csvPath's could pass the longest name a directory allows.
		file, err = os.CreateTemp(filepath.Dir(csvPath), ".filo-export-*.tmp")
	}
	if err != nil {
		return 0, fmt.Errorf("create %s: %w", csvPath, err)
	}
	written := file.Name() // csvPath itself, or the temporary file
	id, err := record(func(id int64) error {
		bw := bufio.NewWriter(file)
		if err := writeCSV(bw, id); err != nil {
			return err
		}
		if err := bw.Flush(); err != nil {
			return err
		}
		if err := file.Sync(); err != nil {
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		if asked != nil {
			// Checked here, before the export is recorded, and again just before the rename below.
			return stillAsked(csvPath, asked)
		}
		return nil
	})
	if err == nil && asked != nil {
		// The export is recorded: only now is the old file replaced. If this fails, the export is recorded with no
		// CSV, which costs an export number and nothing else.
		if err = stillAsked(csvPath, asked); err == nil {
			err = os.Rename(written, csvPath)
		}
	}
	if err != nil {
		file.Close()
		os.Remove(written) // created by this command a moment ago, and incomplete or not wanted
		return 0, fmt.Errorf("export to %s: %w", csvPath, err)
	}
	return id, nil
}

// stillAsked checks that csvPath is still the regular file the person was asked about, unchanged: the same file, size
// and modification time (an editor saving into the same file keeps the first).
func stillAsked(csvPath string, asked fs.FileInfo) error {
	now, err := os.Lstat(csvPath)
	if err != nil || !now.Mode().IsRegular() || !os.SameFile(asked, now) || now.Size() != asked.Size() ||
		!now.ModTime().Equal(asked.ModTime()) {
		return fmt.Errorf("%s changed after you were asked about it; it was left as it is", csvPath)
	}
	return nil
}

// CheckPlace refuses an export's CSV inside a git repository, where it could be committed by mistake, or inside a
// synced directory, where it is copied to every device that shares it, unless inGit or inSynced (--in-git,
// --in-synced) allows that place (docs/design/lifespan.md). Done before anything else, so a refusal costs nothing.
func CheckPlace(csvPath string, inGit, inSynced bool) error {
	if !inGit {
		repo, err := markedAbove(csvPath, gitMarker, "a git repository")
		if err != nil {
			return err
		}
		if repo != "" {
			return next.Wrap(fmt.Errorf("%s is inside a git repository (%s): a CSV there could be committed by "+
				"mistake", csvPath, repo), next.WriteOutsideGit, "")
		}
	}
	if !inSynced {
		top, err := markedAbove(csvPath, syncedMarker, "a synced directory")
		if err != nil {
			return err
		}
		if top != "" {
			return syncedRefusal(csvPath, top)
		}
	}
	return nil
}

func syncedRefusal(csvPath, top string) error {
	return next.Wrap(fmt.Errorf("%s is inside a synced directory (%s): a CSV there is copied to every device that "+
		"shares it", csvPath, top), next.WriteOutsideSynced, "")
}

// CheckJoined refuses, unless inSynced, a CSV inside one of the synced directories this device has joined (dirs) even
// when its mark is missing from the disk (lost, and not written back yet): the register knows it.
func CheckJoined(csvPath string, inSynced bool, dirs []store.SyncedDir) error {
	if inSynced {
		return nil
	}
	dir := filepath.Dir(csvPath)
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	for _, sd := range dirs {
		if top := sd.Abs(); dir == top || strings.HasPrefix(dir, top+string(filepath.Separator)) {
			return syncedRefusal(csvPath, top)
		}
	}
	return nil
}

// The places an export refuses its CSV unless asked (docs/design/lifespan.md, "Never inside a git repository or a
// synced directory, unless asked for"), each found by what its top directory holds.
var (
	gitMarker    = ".git"                                           // a directory, or a worktree's or a submodule's file
	syncedMarker = filepath.Join(journal.FiloDir, journal.MarkName) // a synced directory's mark, joined here or not
)

// markedAbove returns the nearest directory holding marker (a path relative to it), csvPath's directory or one above
// it, or "" if none does. The directory is resolved first (symlinks followed), so a symlink into such a place is no way
// round it; one that does not exist yet is looked at from the nearest directory above it that does. A part of the
// path that cannot be resolved, or a marker that cannot be looked at, is an error: the export is refused all the
// same. what names the place, for the error.
func markedAbove(csvPath, marker, what string) (string, error) {
	cannot := func(err error) error {
		return fmt.Errorf("cannot tell whether %s is inside %s: %w", csvPath, what, err)
	}
	dir := filepath.Dir(csvPath)
	for {
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			dir = resolved
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", cannot(err) // could be a symlink into such a place: refused, not walked past
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for {
		found, err := holds(dir, marker)
		if err != nil {
			return "", cannot(err)
		}
		if found {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// holds reports whether dir holds marker, a path relative to it: each part before the last a directory (a file
// named .filo is no synced directory's mark), the last there as anything. An error is a part that cannot be looked
// at.
func holds(dir, marker string) (bool, error) {
	p := dir
	parts := strings.Split(filepath.ToSlash(marker), "/")
	for i, part := range parts {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return false, nil
		}
	}
	return true, nil
}
