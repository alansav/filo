package share

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestJournalOrder: filo journal lists this device first, then the others by name, by ID where names are the same.
func TestJournalOrder(t *testing.T) {
	byDev := map[string]store.KnownDevice{
		"a1": {Dev: "a1", Name: "server"}, "b2": {Dev: "b2", Name: "desktop"},
		"c3": {Dev: "c3", Name: "laptop"}, "d4": {Dev: "d4", Name: "desktop"},
	}
	for _, tc := range []struct {
		name string
		devs []string
		me   string
		want []string
	}{
		{"this device first", []string{"a1", "b2", "c3"}, "c3", []string{"c3", "b2", "a1"}},
		{"same names by ID", []string{"d4", "c3", "b2"}, "a1", []string{"b2", "d4", "c3"}},
		{"this device among same names", []string{"b2", "a1", "d4"}, "d4", []string{"d4", "b2", "a1"}},
		{"this device not there", []string{"a1", "c3"}, "zz", []string{"c3", "a1"}},
	} {
		var js []store.JournalState
		for _, d := range tc.devs {
			js = append(js, store.JournalState{Dev: d})
		}
		var got []string
		for _, j := range JournalOrder(js, tc.me, byDev) {
			got = append(got, j.Dev)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		if js[0].Dev != tc.devs[0] {
			t.Errorf("%s: the journals given were sorted in place", tc.name)
		}
	}
}

// TestDeviceDir: the synced directory a device acts in: the one given (joined), or its only one.
func TestDeviceDir(t *testing.T) {
	ctx := context.Background()
	a, b, _ := trio(t)
	kd := a.known(b.dev().ID)
	sd := mustDir(t, a)
	if got, err := DeviceDir(ctx, a.s, kd, ""); err != nil || got.ID != sd.ID {
		t.Errorf("its only synced directory = %+v, %v; want %d", got, err, sd.ID)
	}
	if got, err := DeviceDir(ctx, a.s, kd, sd.Abs()); err != nil || got.ID != sd.ID {
		t.Errorf("the synced directory given = %+v, %v; want %d", got, err, sd.ID)
	}
	if _, err := DeviceDir(ctx, a.s, kd, a.root); err == nil || !strings.Contains(err.Error(), "not a synced directory") {
		t.Errorf("a directory not joined = %v, want refused", err)
	}
	var several SeveralDirsError
	if _, err := DeviceDir(ctx, a.s, store.KnownDevice{Dev: "nobody", Name: "ghost"}, ""); err == nil ||
		errors.As(err, &several) {
		t.Errorf("a device with no journal = %v, want refused", err)
	}
}

// TestReportCounts: what syncedAfterScan's line counts, and the synced directories ahead of the register.
func TestReportCounts(t *testing.T) {
	one, two := store.SyncedDir{ID: 1}, store.SyncedDir{ID: 2}
	rep := Report{Dirs: []DirReport{
		{Dir: one, Strange: []store.KnownDevice{{Dev: "x"}}, Conflicts: 2, Ahead: true},
		{Dir: two, Strange: []store.KnownDevice{{Dev: "y"}, {Dev: "z"}}, Conflicts: 1},
	}}
	if rep.Strange() != 3 || rep.Conflicts() != 3 {
		t.Errorf("strange %d, conflicts %d; want 3, 3", rep.Strange(), rep.Conflicts())
	}
	if ahead := rep.Ahead(); len(ahead) != 1 || ahead[0].ID != 1 {
		t.Errorf("ahead = %+v, want the first", ahead)
	}
}

// TestAfterScan: the marks a scan found are noted, and the journals read; a root no longer in the register is passed
// over. A register not restored takes no lines in.
func TestAfterScan(t *testing.T) {
	ctx := context.Background()
	a := newNode(t, "laptop")
	b := newNode(t, "desktop")
	a.mark()
	syncFilo(t, a, b)
	rep, noteErrs, err := AfterScan(ctx, b.s, []Scanned{{Root: b.root, FiloDirs: []string{"Sync"}},
		{Root: "/no/such/root"}}, t0)
	if err != nil || len(noteErrs) > 0 {
		t.Fatalf("AfterScan: %v, %v", err, noteErrs)
	}
	if len(rep.Dirs) != 0 {
		t.Errorf("b joined nothing, yet the report has %d synced directories", len(rep.Dirs))
	}
	found, err := FoundMarks(ctx, b.s)
	if err != nil || len(found) != 1 {
		t.Errorf("marks found after the scan = %+v, %v; want a's", found, err)
	}
	if taken, err := TakeOwnRestored(ctx, b.s, rep, t0); err != nil || taken != nil {
		t.Errorf("TakeOwnRestored on a register not restored = %+v, %v; want nothing", taken, err)
	}
}
