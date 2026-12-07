package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/alansav/filo/internal/tags"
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

// TestDeletedCopyGivesItsTags: a copy filo duplicates apply deletes gives each copy kept, in any root, the tags it
// lacks, in the transaction that records the deletion: a tag change by "duplicates apply" (so the
// journal has it) and a took-tags event on the copy kept naming the tags and the copy deleted. A once key's second
// value is added all the same; a copy kept that has every tag, or that filo deleted, takes nothing.
func TestDeletedCopyGivesItsTags(t *testing.T) {
	ctx := context.Background()
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a/keep.txt", "h"), f("a/del.txt", "h"), f("a/all.txt", "h"),
		f("a/gone.txt", "h")}})
	b, err := e.s.AddRoot(ctx, tree(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ApplyScan(ctx, ScanRecord{RootID: b.ID, Started: time.Now()},
		Changes{New: []NewFile{f("b/keep.txt", "h")}}); err != nil {
		t.Fatal(err)
	}
	k := e.known()
	keep, del, all, gone := k["a/keep.txt"].FileID, k["a/del.txt"].FileID, k["a/all.txt"].FileID, k["a/gone.txt"].FileID
	keepB := e.knownAll("b/keep.txt")
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	tag := func(ids []int64, ts ...tags.Tag) {
		t.Helper()
		if _, err := e.s.TagFiles(ctx, ids, ts, now); err != nil {
			t.Fatal(err)
		}
	}
	tag([]int64{del, all}, tags.Tag{Key: "type", Value: "bill"}, tags.Tag{Value: "urgent"})
	tag([]int64{keep}, tags.Tag{Key: "type", Value: "invoice"}, tags.Tag{Value: "URGENT"})
	if _, err := e.s.db.Exec(`UPDATE files SET deleted_utc = '2026-12-01T00:00:00Z' WHERE id = ?`, gone); err != nil {
		t.Fatal(err)
	}
	before := len(e.tagHistory())

	var pathID int64
	if err := e.s.db.QueryRow(`SELECT id FROM paths WHERE file_id = ?`, del).Scan(&pathID); err != nil {
		t.Fatal(err)
	}
	c := Candidate{FileItem: FileItem{FileID: del, RootPath: e.root.Path, Path: "a/del.txt", Kind: "file"},
		RootID: e.root.ID, PathID: pathID, ReviewedHash: "h", DuplicateOf: e.root.Path + "/a/keep.txt",
		Heirs: []Heir{{keep, e.root.ID, "a/keep.txt"}, {keepB, b.ID, "b/keep.txt"}, {all, e.root.ID, "a/all.txt"},
			{gone, e.root.ID, "a/gone.txt"}}}
	run := e.s.BeginDeleteRun(now)
	if err := run.Deleted(ctx, c, now); err != nil {
		t.Fatal(err)
	}
	if err := run.Finish(ctx, now); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[int64]string{keep: "urgent; type:bill; type:invoice", keepB: "urgent; type:bill",
		all: "urgent; type:bill", gone: ""} {
		if got := e.tagList(id); got != want {
			t.Errorf("tags of %d = %q, want %q", id, got, want)
		}
	}
	if got, want := e.tagHistory()[before:], []string{
		fmt.Sprintf("add duplicates apply type:bill %d", keep),
		fmt.Sprintf("add duplicates apply urgent %d", keepB),
		fmt.Sprintf("add duplicates apply type:bill %d", keepB),
	}; !slices.Equal(got, want) {
		t.Errorf("tag changes = %q, want %q", got, want)
	}
	if n := run.TookTags(); n != 2 {
		t.Errorf("TookTags = %d, want 2", n)
	}
	got := rawQueryString(t, e.db, `SELECT group_concat(s.root_id || ' ' || e.path || ' ' || e.detail, ' | ')
		FROM events e JOIN scans s ON s.id = e.scan_id WHERE s.kind = 'delete' AND e.kind = 'copy_tags'
		ORDER BY e.id`)
	want := fmt.Sprintf("%d a/keep.txt took the tags of the copy deleted, %s/a/del.txt: type:bill | "+
		"%d b/keep.txt took the tags of the copy deleted, %s/a/del.txt: urgent; type:bill",
		e.root.ID, e.root.Path, b.ID, e.root.Path)
	if got != want {
		t.Errorf("events = %q\nwant %q", got, want)
	}
}
