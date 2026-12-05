package duplicates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
)

// dupRegister is a register with one root holding a/x.txt and b/x.txt, the same content: one duplicate group.
func dupRegister(t *testing.T) (*store.Store, store.Root) {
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
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a/x.txt", "b/x.txt", "b/sub/y.txt"} {
		p := filepath.Join(path, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("same, or "+filepath.Base(rel)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(path, "b", "x.txt"), []byte("same, or x.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := s.AddRoot(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: path}); err != nil {
		t.Fatal(err)
	}
	return s, root
}

// TestExcludeAndInclude: excluding a directory takes its copies out of the groups, once; including it puts them
// back; a directory under an exclusion, the root's included, is not excluded itself.
func TestExcludeAndInclude(t *testing.T) {
	ctx := context.Background()
	s, root := dupRegister(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	x, err := Exclude(ctx, s, root, "b", now)
	if err != nil || x.Already || x.Before != 1 || x.After != 0 || x.Files != 2 {
		t.Fatalf("Exclude(b) = %+v, %v; want 1 group to 0, 2 files", x, err)
	}
	if x, err := Exclude(ctx, s, root, "b/sub", now); err != nil || !x.Already || x.Covering != "b" {
		t.Errorf("Exclude(b/sub) under b = %+v, %v; want already, by b", x, err)
	}
	if in, err := IncludeDir(ctx, s, root, "b/sub"); err != nil || in.Done || !in.Covered || in.Covering != "b" {
		t.Errorf("IncludeDir(b/sub) = %+v, %v; want covered by b", in, err)
	}
	if in, err := IncludeDir(ctx, s, root, ""); err != nil || in.Done || in.Covered ||
		len(in.Under) != 1 || in.Under[0] != "b" {
		t.Errorf("IncludeDir of the root = %+v, %v; want not excluded, b under it", in, err)
	}
	in, isDir, _, err := Include(ctx, s, filepath.Join(root.Path, "b"))
	if err != nil || !isDir || !in.Done || in.Before != 0 || in.After != 1 {
		t.Fatalf("Include(b) = %+v, %v, %v; want b included, 0 groups to 1", in, isDir, err)
	}
	// The root itself excluded: a directory in it is covered by "", the root.
	if x, err := Exclude(ctx, s, root, "", now); err != nil || x.Already {
		t.Fatalf("Exclude of the root = %+v, %v", x, err)
	}
	if in, err := IncludeDir(ctx, s, root, "a"); err != nil || !in.Covered || in.Covering != "" {
		t.Errorf("IncludeDir(a) under the root's exclusion = %+v, %v; want covered by the root", in, err)
	}
	_, isDir, f, err := Include(ctx, s, filepath.Join(root.Path, "a", "x.txt"))
	if err != nil || isDir || f.Undid != IncludedNothing || !f.Excluded || f.ExcludedBy != "" {
		t.Errorf("Include of a file under the root's exclusion = %+v, %v, %v; want nothing undone, the root's "+
			"exclusion named", f, isDir, err)
	}
}
