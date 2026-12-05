package share

import (
	"context"
	"testing"

	"github.com/alansav/filo/internal/tagindex"
)

// TestIndexStatuses: an index is listed with its files and tags; one in a joined synced directory says with whom;
// one removed on another device has its name and the pages left.
func TestIndexStatuses(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"bills/gas.pdf": "gas"})
	roots, err := a.s.Roots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sd := mustDir(t, a)
	ix, err := tagindex.Add(ctx, a.s, roots[0], sd.Dir, "index", t0)
	if err != nil {
		t.Fatal(err)
	}
	st, err := IndexStatuses(ctx, a.s, Written{})
	if err != nil || len(st) != 1 {
		t.Fatalf("IndexStatuses = %+v, %v", st, err)
	}
	if st[0].Files != 1 || st[0].Tags != 0 || st[0].Problem != "" || !st[0].Shared ||
		len(st[0].Sharing.Devices) != 1 || st[0].Sharing.Devices[0] != "desktop" || st[0].RemovedBy != "" {
		t.Errorf("status = %+v; want 1 file, no tag, shared with desktop", st[0])
	}
	if err := a.s.SetIndexRemovedBy(ctx, ix.ID, b.dev().ID); err != nil {
		t.Fatal(err)
	}
	if st, err := IndexStatuses(ctx, a.s, Written{}); err != nil || st[0].RemovedBy != "desktop" {
		t.Errorf("removed on desktop: %+v, %v", st, err)
	}
	if got := a.s.DeviceName(ctx, "unknown-device"); got != "unknown-device" {
		t.Errorf("DeviceName of a device not met = %q, want its ID", got)
	}
}
