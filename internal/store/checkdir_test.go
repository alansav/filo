package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckDir(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := Root{Path: root}
	for dir, want := range map[string]error{"": nil, "empty": nil, "file": ErrNoDir, "gone": ErrNoDir} {
		if err := CheckDir(r, dir); !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("CheckDir(%q) = %v, want %v", dir, err, want)
		}
	}
}
