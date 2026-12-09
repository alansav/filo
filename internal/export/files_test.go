package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
)

// register opens a register in a private temp dir and adds a temp dir holding files (path relative to it: content)
// as its root, scanned if scan is set.
func register(t *testing.T, files map[string]string, scan bool) (*store.Store, store.Root) {
	t.Helper()
	ctx := context.Background()
	dir, root := t.TempDir(), t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := store.Open(ctx, store.Options{DBPath: filepath.Join(dir, "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r, err := s.AddRoot(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if scan {
		if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: root}); err != nil {
			t.Fatal(err)
		}
	}
	return s, r
}

// privateDir is a temp dir only this user can write to, for the CSVs.
func privateDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.Chmod(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// TestFilesDuplicatesAndLostColumn: each export writes its CSV and records it; FilesExport and LostColumn tell a
// combined export from a duplicates one.
func TestFilesDuplicatesAndLostColumn(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	s, _ := register(t, map[string]string{
		"a.txt":               "a",
		"2023-07-14 bill.pdf": "bill",
		"docs/b.txt":          "same",
		"docs/c.txt":          "same",
	}, true)
	out := privateDir(t)

	filesCSV := filepath.Join(out, "files.csv")
	fr, err := Files(ctx, s, store.Filter{}, filesCSV, nil, "2026-12-09", now)
	if err != nil {
		t.Fatal(err)
	}
	if fr.ID == 0 || fr.Files != 4 || fr.Undated != 4 || fr.Tagged != 0 || fr.Suggested != 1 {
		t.Errorf("Files = %+v, want an ID, 4 files, 4 undated, none tagged, 1 suggested", fr)
	}
	data, err := os.ReadFile(filesCSV)
	if err != nil {
		t.Fatal(err)
	}
	if rows := strings.Count(string(data), "\n"); rows != 5 || !strings.Contains(string(data), "!2023-07-14") {
		t.Errorf("files CSV: %d lines, want a header and 4 rows with the suggested date marked:\n%s", rows, data)
	}

	dupCSV := filepath.Join(out, "dups.csv")
	dr, err := Duplicates(ctx, s, store.Filter{}, dupCSV, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if dr.ID == 0 || dr.ID == fr.ID || dr.Groups != 1 || dr.Copies != 2 || dr.KeepFilled != 0 {
		t.Errorf("Duplicates = %+v, want a new ID, one group of 2 copies, none kept", dr)
	}
	if _, err := os.Stat(dupCSV); err != nil {
		t.Errorf("duplicates CSV not written: %v", err)
	}

	for _, tc := range []struct {
		name    string
		exports []int64
		want    int64
	}{
		{"combined after a duplicates one", []int64{dr.ID, fr.ID}, fr.ID},
		{"only a duplicates one", []int64{dr.ID}, 0},
		{"not in the register", []int64{999}, 0},
		{"none", nil, 0},
	} {
		got, err := FilesExport(ctx, s, tc.exports)
		if err != nil || got != tc.want {
			t.Errorf("%s: FilesExport = %d, %v, want %d", tc.name, got, err, tc.want)
		}
		err = LostColumn(ctx, s, "x.csv", tc.exports, "tags")
		if tc.want == 0 {
			if err != nil {
				t.Errorf("%s: LostColumn = %v, want nil", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "a combined CSV, but it has no tags column") {
			t.Errorf("%s: LostColumn = %v", tc.name, err)
		}
		if step, _ := next.Of(err); step != next.PutColumnBack {
			t.Errorf("%s: step %v, want PutColumnBack", tc.name, step)
		}
	}
}

// TestNothingToExport: no files or no duplicate groups write nothing and record no export.
func TestNothingToExport(t *testing.T) {
	ctx := context.Background()
	s, _ := register(t, map[string]string{"a.txt": "a"}, true)
	out := privateDir(t)
	fr, err := Files(ctx, s, store.Filter{FileID: 999}, filepath.Join(out, "f.csv"), nil, "2026-12-09", time.Now())
	if err != nil || fr.ID != 0 || fr.Files != 0 {
		t.Errorf("Files = %+v, %v, want nothing", fr, err)
	}
	dr, err := Duplicates(ctx, s, store.Filter{}, filepath.Join(out, "d.csv"), nil, time.Now())
	if err != nil || dr.ID != 0 || dr.Groups != 0 {
		t.Errorf("Duplicates = %+v, %v, want nothing", dr, err)
	}
	for _, name := range []string{"f.csv", "d.csv"} {
		if _, err := os.Stat(filepath.Join(out, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s written: %v", name, err)
		}
	}
}

func TestLastScan(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, store.Options{DBPath: filepath.Join(privateDir(t), "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if never, oldest, err := LastScan(ctx, s, store.Filter{}); never != "" || oldest != "" || err != nil {
		t.Errorf("no roots: %q, %q, %v, want both empty", never, oldest, err)
	}

	s, r := register(t, map[string]string{"docs/a.txt": "a"}, false)
	if never, oldest, err := LastScan(ctx, s, store.Filter{}); never != r.Path || oldest != "" || err != nil {
		t.Errorf("never scanned: %q, %q, %v, want %q and no date", never, oldest, err, r.Path)
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: filepath.Join(r.Path, "docs")}); err != nil {
		t.Fatal(err)
	}
	// Only docs scanned: the root as a whole was never scanned, docs was.
	for _, c := range []struct {
		name       string
		f          store.Filter
		never      string
		wantOldest bool
	}{
		{"every root", store.Filter{}, r.Path, false},
		{"docs", store.Filter{RootID: r.ID, Scope: "docs"}, "", true},
		{"another root", store.Filter{RootID: r.ID + 1}, "", false},
	} {
		never, oldest, err := LastScan(ctx, s, c.f)
		if never != c.never || (oldest != "") != c.wantOldest || err != nil {
			t.Errorf("%s: %q, %q, %v, want %q and a date: %v", c.name, never, oldest, err, c.never, c.wantOldest)
		}
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: r.Path}); err != nil {
		t.Fatal(err)
	}
	if never, oldest, err := LastScan(ctx, s, store.Filter{}); never != "" || oldest == "" || err != nil {
		t.Errorf("scanned: %q, %q, %v, want its scan", never, oldest, err)
	}
}
