package locate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
)

// newRegister is a register with one root, scanned, holding a/x.txt and a/b/y.txt; .hidden/z.txt is skipped.
func newRegister(t *testing.T) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dbDir := t.TempDir()
	if err := os.Chmod(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, store.Options{DBPath: filepath.Join(dbDir, "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a/x.txt", "a/b/y.txt", ".hidden/z.txt", "empty/.keep"} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(rel), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: root}); err != nil {
		t.Fatal(err)
	}
	return s, root
}

// TestPath: a path maps to its root and its path there, on the disk or gone from it; outside every root is an
// OutsideError.
func TestPath(t *testing.T) {
	ctx := context.Background()
	s, root := newRegister(t)
	if err := os.RemoveAll(filepath.Join(root, "a", "b")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rel, want string
		dir       bool
	}{
		{"", "", true},
		{"a", "a", true},
		{"a/x.txt", "a/x.txt", false},
		{"a/b/y.txt", "a/b/y.txt", false}, // gone, through a/
		{"a/b", "a/b", false},             // gone: not known to be a directory
	} {
		r, rel, dir, err := Path(ctx, s, filepath.Join(root, filepath.FromSlash(tc.rel)))
		if err != nil || r.Path != root || rel != tc.want || dir != tc.dir {
			t.Errorf("Path(%q) = %s, %q, %v, %v; want %q, %v", tc.rel, r.Path, rel, dir, err, tc.want, tc.dir)
		}
	}
	if _, _, _, err := Path(ctx, s, t.TempDir()); !errors.As(err, new(OutsideError)) {
		t.Errorf("a path outside every root: %v, want an OutsideError", err)
	}
}

// TestNotAFile: why the register holds no file at a path.
func TestNotAFile(t *testing.T) {
	ctx := context.Background()
	s, root := newRegister(t)
	r, err := s.RootAt(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]error{"a": ErrHasFiles, "a/b": ErrHasFiles, ".hidden/z.txt": ErrSkipped,
		"a/new.txt": ErrNotScanned} {
		if err := NotAFile(ctx, s, r, rel); !errors.Is(err, want) {
			t.Errorf("NotAFile(%q) = %v, want %v", rel, err, want)
		}
	}
}

// TestRoot: a root by its path; a directory inside one is an InsideRootError; another path is no root.
func TestRoot(t *testing.T) {
	ctx := context.Background()
	s, root := newRegister(t)
	if r, err := Root(ctx, s, root); err != nil || r.Path != root {
		t.Errorf("the root: %+v, %v", r, err)
	}
	var inside InsideRootError
	if _, err := Root(ctx, s, filepath.Join(root, "a")); !errors.As(err, &inside) || inside.Root != root {
		t.Errorf("a directory inside it: %v, want an InsideRootError", err)
	}
	if _, err := Root(ctx, s, t.TempDir()); !errors.Is(err, store.ErrNoRoot) {
		t.Errorf("another directory: %v, want ErrNoRoot", err)
	}
}

// TestRuleAndIndexDir: a rule's or an index's directory must be a directory; a rule's gone from the disk is found by
// its path alone when allowed; a directory with no index has none.
func TestRuleAndIndexDir(t *testing.T) {
	ctx := context.Background()
	s, root := newRegister(t)
	if _, dir, err := RuleDir(ctx, s, filepath.Join(root, "a"), false); err != nil || dir != "a" {
		t.Errorf("RuleDir(a) = %q, %v", dir, err)
	}
	if _, _, err := RuleDir(ctx, s, filepath.Join(root, "a", "x.txt"), false); err == nil {
		t.Error("RuleDir of a file: want refused")
	}
	if _, dir, err := RuleDir(ctx, s, filepath.Join(root, "gone"), true); err != nil || dir != "gone" {
		t.Errorf("RuleDir(gone) with gone = %q, %v", dir, err)
	}
	if _, _, err := IndexDir(ctx, s, filepath.Join(root, "gone")); err == nil {
		t.Error("IndexDir of a directory not on the disk: want refused")
	}
	if _, err := Index(ctx, s, filepath.Join(root, "a"), "", false); err == nil {
		t.Error("Index of a directory with none: want refused")
	}
}

// TestFile: a registered file is found by its path; a directory, a skipped path, a path not scanned and one outside
// every root each say why not; a file moved since is found, and says it moved.
func TestFile(t *testing.T) {
	ctx := context.Background()
	s, root := newRegister(t)
	day := "2026-12-05"
	f, err := File(ctx, s, filepath.Join(root, "a", "x.txt"), day)
	if err != nil || f.Rel != "a/x.txt" || f.Moved() {
		t.Fatalf("File(a/x.txt) = %+v, %v", f, err)
	}
	for rel, want := range map[string]error{"a": ErrDirectory, ".hidden/z.txt": ErrSkipped, "new.txt": ErrNotScanned} {
		if _, err := File(ctx, s, filepath.Join(root, filepath.FromSlash(rel)), day); !errors.Is(err, want) {
			t.Errorf("File(%s): %v, want %v", rel, err, want)
		}
	}
	if _, err := File(ctx, s, filepath.Dir(root), day); !errors.As(err, new(OutsideError)) {
		t.Errorf("File outside: %v, want OutsideError", err)
	}
	if err := os.Rename(filepath.Join(root, "a", "x.txt"), filepath.Join(root, "x.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: root}); err != nil {
		t.Fatal(err)
	}
	if f, err := File(ctx, s, filepath.Join(root, "a", "x.txt"), day); err != nil || !f.Moved() {
		t.Errorf("File(a/x.txt) after its move = %+v, %v; want it, moved", f, err)
	}
}
