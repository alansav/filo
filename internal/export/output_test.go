package export

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWriteReplace: replacing writes a temporary file and renames it over the old one only once the CSV is
// whole: a failed write, or an old file that is no longer the one asked about, leaves it as it was, with nothing
// recorded and no temporary file left.
func TestWriteReplace(t *testing.T) {
	recordOK := func(write func(int64) error) (int64, error) { return 7, write(7) }
	for _, tc := range []struct {
		name    string
		swap    bool // replace the old file with another after asking
		edit    bool // save into the old file after asking
		failCSV bool
		want    string // the file's content afterwards
		wantErr string
	}{
		{name: "replaced", want: "new 7"},
		{name: "write fails", failCSV: true, want: "old", wantErr: "disk full"},
		{name: "changed since asked", swap: true, want: "other", wantErr: "changed"},
		{name: "edited in place since asked", edit: true, want: "old and more", wantErr: "changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "l.csv")
			if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			asked, err := os.Lstat(p)
			if err != nil {
				t.Fatal(err)
			}
			if tc.swap {
				q := filepath.Join(dir, "other")
				if err := os.WriteFile(q, []byte("other"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(q, p); err != nil {
					t.Fatal(err)
				}
			}
			if tc.edit {
				if err := os.WriteFile(p, []byte("old and more"), 0o644); err != nil { // the same file, written into
					t.Fatal(err)
				}
			}
			id, err := Write(p, asked, recordOK, func(w io.Writer, id int64) error {
				if tc.failCSV {
					return errors.New("disk full")
				}
				_, err := fmt.Fprintf(w, "new %d", id)
				return err
			})
			if tc.wantErr == "" && (err != nil || id != 7) {
				t.Fatalf("Write: %d, %v", id, err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("Write: %v, want an error with %q", err, tc.wantErr)
			}
			if got := read(t, p); got != tc.want {
				t.Errorf("l.csv is %q, want %q", got, tc.want)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 {
				t.Errorf("files left: %v", entries)
			}
		})
	}
}

// read is the content of the file at p.
func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
