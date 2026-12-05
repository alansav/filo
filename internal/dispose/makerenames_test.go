package dispose

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
)

// TestMakeRenames: renames whose files are not as the register has them are not made, each listed with why, and the
// run is finished; none at all writes nothing. The renames made are tested end to end (internal/cli, filo update).
func TestMakeRenames(t *testing.T) {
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
	now := func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) }
	if out := MakeRenames(ctx, s, nil, now); out.Done() != 0 || out.Err != nil || out.FinishErr != nil {
		t.Errorf("no renames: %+v", out)
	}
	root := t.TempDir()
	var rs []store.Rename
	for _, rel := range []string{"a.txt", "d/b.txt"} {
		var rn store.Rename
		rn.RootID, rn.RootPath, rn.Path, rn.Name = 1, root, rel, "new.txt"
		rs = append(rs, rn)
	}
	out := MakeRenames(ctx, s, rs, now)
	if out.Done() != 0 || len(out.Skipped)+len(out.Failed) != 2 || out.Untried != 0 || out.Err != nil ||
		out.FinishErr != nil {
		t.Fatalf("renames of files not there: %+v", out)
	}
	for _, nm := range append(out.Skipped, out.Failed...) {
		if nm.Reason.Text == "" {
			t.Errorf("%s not made, with no reason", nm.Path)
		}
	}
}
