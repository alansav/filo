package tagindex

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAdd: an index is recorded where its page and pages directory are free; a name taken on the disk, a directory
// its root skips, and a second index of the name are refused; one removed on another device is kept again.
func TestAdd(t *testing.T) {
	e := newEnv(t)
	e.write("bills/gas.pdf", "gas")
	e.write("taken/index.html", "mine")
	e.write(".hidden/x.txt", "x")
	e.scan()
	root, err := e.s.RootAt(e.ctx, e.root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ix, err := Add(e.ctx, e.s, root, "bills", "index", now)
	if err != nil || ix.ID == 0 || ix.Dir != "bills" {
		t.Fatalf("Add(bills) = %+v, %v", ix, err)
	}
	if _, err := Add(e.ctx, e.s, root, "bills", "INDEX", now); err == nil {
		t.Error("a second index named index in another case: want refused")
	}
	var exists ExistsError
	if _, err := Add(e.ctx, e.s, root, "taken", "index", now); !errors.As(err, &exists) || exists.Rel != "taken/index.html" {
		t.Errorf("Add where index.html is the person's: %v, want ExistsError", err)
	}
	if _, err := Add(e.ctx, e.s, root, ".hidden", "index", now); !errors.Is(err, ErrSkipped) {
		t.Errorf("Add on a hidden directory: %v, want ErrSkipped", err)
	}
	if err := e.s.SetIndexRemovedBy(e.ctx, ix.ID, "bbbbbbbbbbbbbbbbbbbbbbbbba"); err != nil {
		t.Fatal(err)
	}
	if again, err := Add(e.ctx, e.s, root, "bills", "index", now); err != nil || again.ID != ix.ID || again.RemovedBy != "" {
		t.Errorf("Add of one removed on another device = %+v, %v; want it kept again", again, err)
	}
}

// TestAwayOf: an index's directory on the disk is not away; gone, it is; on a root that is not a directory any more,
// it cannot be reached.
func TestAwayOf(t *testing.T) {
	e := newEnv(t)
	e.write("bills/gas.pdf", "gas")
	e.scan()
	root, err := e.s.RootAt(e.ctx, e.root)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := Add(e.ctx, e.s, root, "bills", "index", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if a, err := AwayOf(e.ctx, e.s, ix); err != nil || a != (Away{}) {
		t.Errorf("there: %+v, %v", a, err)
	}
	if err := os.RemoveAll(filepath.Join(e.root, "bills")); err != nil {
		t.Fatal(err)
	}
	if a, err := AwayOf(e.ctx, e.s, ix); err != nil || !a.Gone || a.Unreachable {
		t.Errorf("gone: %+v, %v", a, err)
	}
	if err := os.RemoveAll(e.root); err != nil {
		t.Fatal(err)
	}
	if a, err := AwayOf(e.ctx, e.s, ix); err != nil || !a.Unreachable || a.Why == "" {
		t.Errorf("its root gone: %+v, %v", a, err)
	}
}
