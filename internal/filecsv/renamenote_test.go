package filecsv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alansav/filo/internal/store"
)

func TestRenameNote(t *testing.T) {
	for _, tc := range []struct{ old, name, want string }{
		{"0012", "12", "looks reformatted by a spreadsheet"},
		{"1-2", "2026-01-02", "looks reformatted by a spreadsheet"},
		{"bill.pdf", " bill.pdf", "only spaces changed"},
		{"bill.pdf", "bill.txt", "extension changed"},
		{"bill.pdf", "gas bill.pdf", ""},
	} {
		if got := RenameNote(tc.old, tc.name); got != tc.want {
			t.Errorf("RenameNote(%q, %q) = %q, want %q", tc.old, tc.name, got, tc.want)
		}
	}
}

func TestMoveNoteAndNewDir(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bills", "2024"), 0o700); err != nil {
		t.Fatal(err)
	}
	mv := func(from, dir, name string) store.Rename {
		var rn store.Rename
		rn.RootPath, rn.Path, rn.Dir, rn.Name = root, from, dir, name
		return rn
	}
	for _, tc := range []struct {
		rn   store.Rename
		note string
		new  bool
	}{
		{mv("inbox/gas.pdf", "bills/2024", "gas.pdf"), "", false},
		{mv("inbox/gas.pdf", "bills/2025", "gas.pdf"), "", true},
		{mv("bills/2024/gas.pdf", "bills /2024", "gas.pdf"), "only spaces in the directory changed", true},
		{mv("inbox/gas.pdf", "bills", "gas.txt"), "extension changed", false},
	} {
		if got := MoveNote(tc.rn); got != tc.note {
			t.Errorf("MoveNote(%s to %s/%s) = %q, want %q", tc.rn.Path, tc.rn.Dir, tc.rn.Name, got, tc.note)
		}
		if got := NewDir(tc.rn); got != tc.new {
			t.Errorf("NewDir(%s) = %v, want %v", tc.rn.Dir, got, tc.new)
		}
	}
}
