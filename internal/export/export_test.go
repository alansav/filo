package export

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
)

// TestExisting: nothing there goes ahead; a regular file is asked about; anything else, and the register's own files,
// are refused.
func TestExisting(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "filo.db")
	for _, p := range []string{db, db + "-wal", filepath.Join(dir, "old.csv")} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, refused string // refused: a part of the error, "" for none
		asks                bool
	}{
		{"nothing there", "new.csv", "", false},
		{"a regular file", "old.csv", "", true},
		{"a directory", "sub", "not a regular file", false},
		{"the register", "filo.db", "filo's register", false},
		{"its WAL", "filo.db-wal", "filo's register", false},
	} {
		fi, err := Existing(filepath.Join(dir, tc.path), db)
		switch {
		case tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused)):
			t.Errorf("%s: %v, want refused (%s)", tc.name, err, tc.refused)
		case tc.refused == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case (fi != nil) != tc.asks:
			t.Errorf("%s: asks %v, want %v", tc.name, fi != nil, tc.asks)
		}
	}
}

// TestCheckPlace: a CSV inside a git repository or a synced directory (by its mark, or joined) is refused unless
// allowed; one in neither goes ahead.
func TestCheckPlace(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"repo/.git", filepath.Join("synced", journal.FiloDir), "plain"} {
		if err := os.MkdirAll(filepath.Join(dir, p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "synced", journal.FiloDir, journal.MarkName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := func(p string) string { return filepath.Join(dir, p, "deeper", "x.csv") }
	if err := CheckPlace(in("repo"), false, false); err == nil || !strings.Contains(err.Error(), "git repository") {
		t.Errorf("in a git repository: %v, want refused", err)
	}
	if err := CheckPlace(in("repo"), true, false); err != nil {
		t.Errorf("in a git repository with --in-git: %v", err)
	}
	if err := CheckPlace(in("synced"), false, false); err == nil || !strings.Contains(err.Error(), "synced directory") {
		t.Errorf("in a synced directory: %v, want refused", err)
	}
	if err := CheckPlace(in("synced"), false, true); err != nil {
		t.Errorf("in a synced directory with --in-synced: %v", err)
	}
	if err := CheckPlace(in("plain"), false, false); err != nil {
		t.Errorf("in neither: %v", err)
	}
	joined := []store.SyncedDir{{RootPath: dir, Dir: "plain"}}
	if err := CheckJoined(filepath.Join(dir, "plain", "x.csv"), false, joined); err == nil {
		t.Error("in a joined synced directory whose mark is lost: want refused")
	}
	if err := CheckJoined(filepath.Join(dir, "plain", "x.csv"), true, joined); err != nil {
		t.Errorf("there with --in-synced: %v", err)
	}
}

// TestMarkNameDates: a blank file_date is read from the name, marked; a file_date already there is kept.
func TestMarkNameDates(t *testing.T) {
	items := []store.FileItem{{Path: "bills/2024-03-05 gas.pdf"}, {Path: "notes.txt"},
		{Path: "2023-01-01.pdf", FileDate: "2020-02-02"}}
	n := MarkNameDates("2026-11-28", len(items), func(i int) *store.FileItem { return &items[i] })
	if n != 1 || items[0].FileDate != store.MarkedDate("2024-03-05") || items[1].FileDate != "" ||
		items[2].FileDate != "2020-02-02" {
		t.Errorf("marked %d: %q, %q, %q", n, items[0].FileDate, items[1].FileDate, items[2].FileDate)
	}
}

// TestReadUpdate: a CSV given to filo update from another device is refused as such, before anything else; a
// duplicates CSV is ErrDuplicatesCSV; one of this device's rows naming no device, or no CSV of filo's, is refused.
func TestReadUpdate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, store.Options{DBPath: filepath.Join(dir, "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other := sheet.ExportCell("bbbbbbbbbbbbbbbbbbbbbbbbba", 3) // a device ID in canonical form, not this one
	for _, tc := range []struct {
		name, csv, want string    // want: a part of the error
		step            next.Step // the next step it carries
	}{
		{"from another device, a duplicates CSV", "id,export,group,action\n1," + other + ",1,keep\n",
			"not on this device", next.ApplyThere},
		{"from another device", "id,export,retention,tags\n1," + other + ",7y,\n",
			"not on this device", next.UpdateThere},
		{"a duplicates CSV", "id,export,group,action\n1,3,1,keep\n", ErrDuplicatesCSV.Error(), next.None},
		{"rows naming no device", "id,export,root,path,name,directory,file_date,retention,trigger,tags,covers\n1,3,/r,a,a,,,7y,,,\n",
			"not an export of this device", next.ExportAgain},
		{"not a CSV of filo's", "a,b\n1,2\n", "x.csv", next.None},
	} {
		_, err := ReadUpdate(ctx, s, "x.csv", []byte(tc.csv))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error with %q", tc.name, err, tc.want)
		}
		if s, _ := next.Of(err); s != tc.step {
			t.Errorf("%s: step %v, want %v", tc.name, s, tc.step)
		}
	}
}
