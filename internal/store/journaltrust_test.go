package store

import (
	"context"
	"testing"
)

// TestUpgradeTo22: schema 22 copies each device's trust, vouch and retirement onto every journal row it has, so a
// device trusted before is trusted in each journal it was met in; and a change for one synced directory changes
// that journal's standing only.
func TestUpgradeTo22(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	s := mustOpen(t, Options{DBPath: db})
	r, err := s.AddRoot(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mustClose(t, s)
	rawExec(t, db, append(dropJournalTrust,
		`INSERT INTO synced_dirs (id, sync_id, root_id, dir, state, added_utc) VALUES
			(1, 's1', `+itoa(r.ID)+`, 'a', 'joined', 'x'), (2, 's2', `+itoa(r.ID)+`, 'b', 'joined', 'x')`,
		`INSERT INTO devices (dev, key, name, trusted_utc, vouched_by) VALUES
			('desk', 'k1', 'desktop', '2026-11-01T00:00:00Z', 'lap'), ('pc', 'k2', 'their-pc', NULL, NULL),
			('new', 'k3', 'new-laptop', '2026-11-02T00:00:00Z', 'desk')`,
		`INSERT INTO journals (synced_id, dev) VALUES (1, 'desk'), (2, 'desk'), (1, 'pc')`,
		`UPDATE meta SET value = '21' WHERE key = 'schema_version'`)...)
	s = mustOpen(t, Options{DBPath: db})
	defer mustClose(t, s)
	trusted := func(syncedID int64, dev string) bool {
		t.Helper()
		in, err := s.KnownDevicesIn(ctx, syncedID)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range in {
			if d.Dev == dev {
				return d.Trusted()
			}
		}
		return false
	}
	for _, id := range []int64{1, 2} {
		if !trusted(id, "desk") {
			t.Errorf("journal %d: desktop not trusted after the upgrade", id)
		}
	}
	// Vouched for by desktop before its journal was read (no row of its own): trusted where desktop is.
	if !trusted(1, "new") || !trusted(2, "new") {
		t.Error("a device vouched for but not read yet lost its trust in the upgrade")
	}
	if trusted(1, "pc") {
		t.Error("a device not trusted before is trusted after the upgrade")
	}
	// Untrusted in journal 2 only: still trusted in journal 1.
	if _, err := s.ApplySynced(ctx, SyncedChange{SyncedID: 2, Devices: []KnownDevice{{Dev: "desk", Key: "k1",
		Name: "desktop", TrustedUTC: "2026-11-01T00:00:00Z", UntrustedUTC: "2026-11-29T00:00:00Z", UntrustedBy: "lap",
		UntrustedSeq: 7}}}); err != nil {
		t.Fatal(err)
	}
	if trusted(2, "desk") || !trusted(1, "desk") {
		t.Error("untrusting in journal 2 changed journal 1, or did not take")
	}
}
