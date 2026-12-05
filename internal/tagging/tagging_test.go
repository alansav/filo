package tagging

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

const today = "2026-12-05"

var now = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

// register is a register with one root, scanned, holding a.txt; b.txt is written after the scan.
func register(t *testing.T) (*store.Store, string) {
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
	write := func(rel string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(rel), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt")
	if _, err := s.AddRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: root}); err != nil {
		t.Fatal(err)
	}
	write("b.txt")
	if err := os.Mkdir(filepath.Join(root, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	return s, root
}

// TestTargets: each file once, even given twice; what cannot be tagged is refused with why; to untag, a file not
// in the register is refused.
func TestTargets(t *testing.T) {
	ctx := context.Background()
	s, root := register(t)
	in := func(rel string) string { return filepath.Join(root, rel) }
	targets, refused, err := Targets(ctx, s, []string{in("a.txt"), in("a.txt"), in("b.txt"), in("d"),
		in("none.txt"), t.TempDir()}, true, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0].Rel != "a.txt" || targets[0].ID == 0 || targets[1].Rel != "b.txt" ||
		targets[1].ID != 0 {
		t.Errorf("targets = %+v, want a.txt (registered) and b.txt (not yet)", targets)
	}
	want := map[string]string{in("d"): "a directory", in("none.txt"): "not on the disk"}
	if len(refused) != 3 {
		t.Errorf("refused = %+v, want the directory, the file not there and the path outside", refused)
	}
	for _, r := range refused {
		if w, ok := want[r.Path]; ok && !strings.HasPrefix(r.Reason.Text, w) {
			t.Errorf("%s refused: %q, want %q", r.Path, r.Reason.Text, w)
		}
	}
	if _, refused, err := Targets(ctx, s, []string{in("b.txt")}, false, today); err != nil || len(refused) != 1 {
		t.Errorf("untagging a file not in the register: %+v, %v; want refused", refused, err)
	}
}

// TestApply: tagging registers a file not seen yet and tags both; untagging removes the tag. A tag its key's
// definition refuses is tested end to end (internal/cli, filo tag).
func TestApply(t *testing.T) {
	ctx := context.Background()
	s, root := register(t)
	paths := []string{filepath.Join(root, "a.txt"), filepath.Join(root, "b.txt")}
	targets, _, err := Targets(ctx, s, paths, true, today)
	if err != nil {
		t.Fatal(err)
	}
	tg, err := tags.Parse("type:bill")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Apply(ctx, s, targets, true, []tags.Tag{tg}, nil, now, today)
	if err != nil || len(res.Misfits) > 0 {
		t.Fatalf("Apply: %+v, %v", res, err)
	}
	if res.Registered != 1 || len(res.Changed) != 2 || targets[1].ID == 0 || !res.Fresh[targets[1].ID] {
		t.Errorf("tagged: %+v, targets %+v; want b.txt registered and both changed", res, targets)
	}
	for _, tt := range targets {
		if got := res.Current[tt.ID]; len(got) != 1 || got[0].String() != "type:bill" {
			t.Errorf("%s's tags = %v", tt.Rel, got)
		}
	}
	if unfits, err := FreshUnfits(ctx, s, targets, res); err != nil || len(unfits) != 0 {
		t.Errorf("FreshUnfits with no key definitions = %+v, %v", unfits, err)
	}
	q, err := tags.ParseRemoval("type:bill")
	if err != nil {
		t.Fatal(err)
	}
	targets, _, err = Targets(ctx, s, paths, false, today)
	if err != nil {
		t.Fatal(err)
	}
	res, err = Apply(ctx, s, targets, false, nil, []tags.Search{q}, now, today)
	if err != nil || len(res.Changed) != 2 || len(res.Current[targets[0].ID]) != 0 {
		t.Errorf("untagged: %+v, %v", res, err)
	}
}

func TestRespell(t *testing.T) {
	typed, err := tags.Parse("Type:Bill")
	if err != nil {
		t.Fatal(err)
	}
	spelled, err := tags.Parse("type:bill")
	if err != nil {
		t.Fatal(err)
	}
	got := Respell([]tags.Tag{typed, typed}, []store.Respelled{{Typed: typed, Spelled: spelled}})
	if len(got) != 1 || got[0] != spelled {
		t.Errorf("Respell = %v, want [type:bill] once", got)
	}
}
