package share

import (
	"context"
	"errors"
	"testing"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
)

// TestScanRoots: a root that fails is handed on with its error and the others are still scanned; cancelling stops
// the run with ctx's error.
func TestScanRoots(t *testing.T) {
	roots := []store.Root{{ID: 1, Path: "/a"}, {ID: 2, Path: "/b"}, {ID: 3, Path: "/c"}}
	broken := errors.New("broken")
	scan := func(_ context.Context, _ *store.Store, o reconcile.Options) (reconcile.Summary, error) {
		if o.Target == "/b" {
			return reconcile.Summary{}, broken
		}
		return reconcile.Summary{Root: o.Target}, nil
	}
	var befores, dones []string
	failed, scanned, err := ScanRoots(context.Background(), nil, reconcile.Options{}, roots, scan,
		func(_ int, r store.Root) { befores = append(befores, r.Path) },
		func(rs RootScan) {
			if (rs.Err != nil) != (rs.Root.Path == "/b") {
				t.Errorf("%s: err %v", rs.Root.Path, rs.Err)
			}
			dones = append(dones, rs.Root.Path)
		})
	if err != nil || len(failed) != 1 || failed[0].Path != "/b" || len(scanned) != 2 || scanned[1].Root != "/c" ||
		len(befores) != 3 || len(dones) != 3 {
		t.Errorf("failed %v, scanned %v, err %v, before %v, done %v", failed, scanned, err, befores, dones)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stop := func(ctx context.Context, _ *store.Store, o reconcile.Options) (reconcile.Summary, error) {
		cancel()
		return reconcile.Summary{}, ctx.Err()
	}
	dones = nil
	_, _, err = ScanRoots(ctx, nil, reconcile.Options{}, roots, stop, func(int, store.Root) {},
		func(rs RootScan) { dones = append(dones, rs.Root.Path) })
	if !errors.Is(err, context.Canceled) || len(dones) != 0 {
		t.Errorf("cancelled: err %v, done %v; want context.Canceled and nothing handed on", err, dones)
	}
}
