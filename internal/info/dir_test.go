package info

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alansav/filo/internal/store"
)

func TestLookDir(t *testing.T) {
	root := t.TempDir()
	if d := LookDir(store.DirShown{}, store.Root{Path: root}); !d.Reachable {
		t.Errorf("reachable root: %+v", d)
	}
	gone := filepath.Join(root, "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if d := LookDir(store.DirShown{}, store.Root{Path: gone}); d.Reachable || d.Why == "" {
		t.Errorf("gone root: %+v", d)
	}
}
