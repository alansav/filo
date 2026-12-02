package store

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestSnapshotKind(t *testing.T) {
	at := time.Date(2026, 12, 2, 10, 15, 3, 250e6, time.UTC)
	tests := []struct {
		name string
		kind SnapshotKind
		ok   bool
	}{
		{"filo-20261202T101503.250Z.db", KindSnapshot, true},
		{"filo-v13-before-upgrade-20261202T101503.250Z.db", KindBeforeUpgrade, true},
		{"filo-before-restore-20261202T101503.250Z.db", KindBeforeRestore, true},
		{"filo-20261202T101503.250Z.db.tmp", 0, false},
		{"filo-before-restore-20261202T101503.250Z.db-wal", 0, false},
		{"filo-before-restore-20261202T101503Z.db", 0, false},
		{"filo-vx-before-upgrade-20261202T101503.250Z.db", 0, false},
		{"filo-v-1-before-upgrade-20261202T101503.250Z.db", 0, false},
		{"filo-v013-before-upgrade-20261202T101503.250Z.db", 0, false},
		{"filo-v13-before-upgrade-.db", 0, false},
		{"notes.db", 0, false},
	}
	for _, tt := range tests {
		kind, got, ok := snapshotKind(tt.name)
		if ok != tt.ok || (ok && (kind != tt.kind || !got.Equal(at))) {
			t.Errorf("snapshotKind(%q) = %v, %v, %v; want %v, %v", tt.name, kind, got, ok, tt.kind, tt.ok)
		}
	}
}

// TestListSnapshots: every kind of snapshot is listed newest first with what Peek found in it, other files are
// left out, and nothing in the snapshot directory or next to the register changes.
func TestListSnapshots(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	dir := SnapshotDir(db)
	s := mustOpen(t, Options{DBPath: db})
	base := time.Now().UTC().Add(-5 * time.Hour).Truncate(time.Millisecond) // within the day the rotation keeps whole
	for i := range 3 {
		if err := s.Snapshot(ctx, base.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	mustClose(t, s) // the creation's own snapshot, taken now: the newest
	src := filepath.Join(dir, snapName(base))
	cp := func(name, version string) {
		t.Helper()
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if version != "" {
			rawExec(t, p, `UPDATE meta SET value = '`+version+`' WHERE key = 'schema_version'`)
		}
	}
	older := strconv.Itoa(SchemaVersion - 1)
	cp("filo-v"+older+"-before-upgrade-"+base.Add(-30*time.Hour).Format(snapLayout)+snapSuffix, older)
	cp(beforeRestorePrefix+base.Add(90*time.Minute).Format(snapLayout)+snapSuffix, "")
	cp(snapName(base.Add(-time.Hour)), strconv.Itoa(SchemaVersion+1))
	cp(snapName(base.Add(-2*time.Hour)), "0")
	if err := os.WriteFile(filepath.Join(dir, snapName(base.Add(-3*time.Hour))), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, snapName(base.Add(-4*time.Hour))), 0o700); err != nil {
		t.Fatal(err)
	}
	beforeDir, beforeDB := dirState(t, dir), dirState(t, filepath.Dir(db))

	got, err := ListSnapshots(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		kind       SnapshotKind
		state      PeekState
		restorable bool
	}
	want := []row{
		{KindSnapshot, PeekCurrent, true}, // taken by Close, now
		{KindSnapshot, PeekCurrent, true}, // base+2h
		{KindBeforeRestore, PeekCurrent, true},
		{KindSnapshot, PeekCurrent, true}, // base+1h
		{KindSnapshot, PeekCurrent, true}, // base
		{KindSnapshot, PeekNewer, false},
		{KindSnapshot, PeekNoMigration, false},
		{KindSnapshot, PeekNotFilo, false},
		{KindBeforeUpgrade, PeekUpgrade, true},
	}
	if len(got) != len(want) {
		t.Fatalf("listed %d snapshots, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Kind != w.kind || g.State != w.state || g.Restorable() != w.restorable || g.Problem != "" {
			t.Errorf("row %d (%s) = %v %v %v %q; want %v %v %v", i, g.Name, g.Kind, g.State, g.Restorable(),
				g.Problem, w.kind, w.state, w.restorable)
		}
		if g.Path != filepath.Join(dir, g.Name) {
			t.Errorf("row %d path %s", i, g.Path)
		}
	}
	if got[4].Name != snapName(base) || !got[4].Time.Equal(base) || got[8].Version != SchemaVersion-1 {
		t.Errorf("row 4 = %s %v, row 8 version %d", got[4].Name, got[4].Time, got[8].Version)
	}
	if !maps.Equal(beforeDir, dirState(t, dir)) || !maps.Equal(beforeDB, dirState(t, filepath.Dir(db))) {
		t.Error("listing the snapshots changed the snapshot directory or the register's")
	}
}

func TestListSnapshotsDir(t *testing.T) {
	ctx := context.Background()
	t.Run("no directory", func(t *testing.T) {
		got, err := ListSnapshots(ctx, tempDB(t))
		if err != nil || got != nil {
			t.Errorf("ListSnapshots = %v, %v; want none", got, err)
		}
	})
	t.Run("a symlink in its place", func(t *testing.T) {
		db := tempDB(t)
		if err := os.Symlink(t.TempDir(), SnapshotDir(db)); err != nil {
			t.Fatal(err)
		}
		if _, err := ListSnapshots(ctx, db); err == nil {
			t.Error("ListSnapshots followed a symlinked snapshot directory")
		}
	})
}
