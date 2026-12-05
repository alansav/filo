package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestDeleteRun: one run of filo dispose over three candidates, as the register records it. The deleted file leaves
// the present files and keeps its row; the changed one takes its new content and needs a new retention; the
// unreadable one is flagged as a scan would flag it, and a later run keeps the scan it was first flagged in. None of
// them is a candidate afterwards, and each outcome is an event of the run's scan, which Finish counts.
func TestDeleteRun(t *testing.T) {
	ctx := context.Background()
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("old/a.txt", "ha"), f("old/b.txt", "hb"), f("old/c.txt", "hc")}})
	k := e.known()
	ids := []int64{k["old/a.txt"].FileID, k["old/b.txt"].FileID, k["old/c.txt"].FileID}
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	const today = "2026-12-05"
	if _, err := e.s.SetFiles(ctx, ids, SetValues{Retention: "2020-01-01", SetRetention: true}, now, today,
		SetOptions{}); err != nil {
		t.Fatal(err)
	}
	cs, err := e.s.Candidates(ctx, today, Filter{})
	if err != nil || len(cs) != 3 {
		t.Fatalf("candidates = %d, %v; want 3", len(cs), err)
	}
	c := map[string]Candidate{}
	for _, x := range cs {
		c[x.Path] = x
	}

	run := e.s.BeginDeleteRun(now)
	if err := run.Deleted(ctx, c["old/a.txt"], now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := run.Changed(ctx, c["old/b.txt"], FileUpdate{FileID: ids[1], Size: 9, MtimeNS: 2, CtimeNS: 3,
		Hash: "hb2", Ino: 77}); err != nil {
		t.Fatal(err)
	}
	if err := run.Unreadable(ctx, c["old/c.txt"], "permission denied"); err != nil {
		t.Fatal(err)
	}
	if err := run.Finish(ctx, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	if cs, err := e.s.Candidates(ctx, today, Filter{}); err != nil || len(cs) != 0 {
		t.Errorf("candidates after the run = %+v, %v; want none", cs, err)
	}
	st := e.statuses(today)
	if _, ok := st["old/a.txt"]; ok || st["old/b.txt"] != StatusChanged || st["old/c.txt"] != StatusUnreadable {
		t.Errorf("statuses = %v; want a.txt gone, b.txt changed, c.txt unreadable", st)
	}
	if v, ok, err := e.s.Values(ctx, ids[0]); err != nil || !ok || !v.Deleted {
		t.Errorf("Values of the deleted file = %+v, %v, %v; want its row, deleted", v, ok, err)
	}
	if d, err := e.s.Deleted(ctx); err != nil || d.Files != 1 || d.LastFiles != 1 {
		t.Errorf("Deleted = %+v, %v; want 1 file, in the last run", d, err)
	}

	scan := rawQueryString(t, e.db, `SELECT id || ' ' || kind || ' ' || files_seen || ' ' || changed_count || ' ' ||
		error_count || ' ' || elapsed_ms FROM scans WHERE kind = 'delete'`)
	var scanID int64
	var rest string
	if _, err := fmt.Sscanf(scan, "%d %s", &scanID, &rest); err != nil || scan != fmt.Sprintf("%d delete 3 1 1 2000",
		scanID) {
		t.Fatalf("the run's scan = %q; want kind delete, 3 checked, 1 changed, 1 error, 2000 ms", scan)
	}
	for i, want := range []string{
		"deleted old/a.txt retention 2020-01-01",
		"changed old/b.txt content, found by filo dispose",
		"error old/c.txt permission denied",
	} {
		got := rawQueryString(t, e.db, fmt.Sprintf(`SELECT kind || ' ' || path || ' ' || detail FROM events
			WHERE scan_id = %d AND file_id = %d`, scanID, ids[i]))
		if got != want {
			t.Errorf("event of %d = %q, want %q", ids[i], got, want)
		}
	}
	if got := rawQueryString(t, e.db, fmt.Sprintf(`SELECT size || ' ' || mtime_ns || ' ' || ctime_ns || ' ' ||
		hash || ' ' || inode FROM files WHERE id = %d`, ids[1])); got != "9 2 3 hb2 77" {
		t.Errorf("the changed file = %q, want its new properties", got)
	}

	// A second run finds c.txt unreadable again: it stays flagged since the first run's scan.
	run = e.s.BeginDeleteRun(now.Add(time.Hour))
	if err := run.Unreadable(ctx, c["old/c.txt"], "permission denied"); err != nil {
		t.Fatal(err)
	}
	if err := run.Finish(ctx, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := rawQueryString(t, e.db, fmt.Sprintf(`SELECT unreadable_since_scan FROM files WHERE id = %d`,
		ids[2])); got != fmt.Sprint(scanID) {
		t.Errorf("unreadable since scan %s, want the first run's %d", got, scanID)
	}
}
