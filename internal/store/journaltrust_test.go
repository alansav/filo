package store

import (
	"context"
	"testing"
)

// TestUpgradeTo22: schema 22 copies each device's trust, vouch and retirement onto every journal row it has, so a
// device trusted before is trusted in each journal it was met in; and SetJournalTrust then changes one journal only.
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
			('desk', 'k1', 'desktop', '2026-11-01T00:00:00Z', 'lap'), ('pc', 'k2', 'their-pc', NULL, NULL)`,
		`INSERT INTO journals (synced_id, dev) VALUES (1, 'desk'), (2, 'desk'), (1, 'pc')`,
		`UPDATE meta SET value = '21' WHERE key = 'schema_version'`)...)
	s = mustOpen(t, Options{DBPath: db})
	defer mustClose(t, s)
	got, err := s.JournalTrusts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		if j := got[id]["desk"]; !j.Trusted() || j.VouchedBy != "lap" {
			t.Errorf("journal %d: desktop %+v, want trusted, vouched for by lap", id, j)
		}
	}
	if got[1]["pc"].Trusted() {
		t.Error("a device not trusted before is trusted after the upgrade")
	}
	j := got[2]["desk"]
	j.UntrustedUTC, j.UntrustedBy, j.UntrustedSeq = "2026-11-29T00:00:00Z", "lap", 7
	if err := s.SetJournalTrust(ctx, []JournalTrust{j}); err != nil {
		t.Fatal(err)
	}
	got, err = s.JournalTrusts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got[2]["desk"].Trusted() || got[2]["desk"].UntrustedSeq != 7 || !got[1]["desk"].Trusted() {
		t.Errorf("after untrusting in journal 2: %+v and %+v, want untrusted there only", got[2]["desk"], got[1]["desk"])
	}
}
