package store

import (
	"errors"
	"testing"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/tags"
)

// TestRemoveRoot: removing a root forgets its files and what was decided about them, its rules and its excluded
// directories, and keeps the policies and every other root's files. A file that moved out of it to another root
// keeps its record and loses its paths there, and what named one of the root's scans names one that stays, so no
// foreign key is left dangling (docs/design/roots.md, "Removing a root").
func TestRemoveRoot(t *testing.T) {
	e := newReviewEnv(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	first := e.apply(Changes{New: []NewFile{f("a.pdf", "ha"), f("b.pdf", "hb"), f("moved.pdf", "hm")}})
	k := e.known()
	other, err := e.s.AddRoot(e.ctx, tree(t, "x"))
	if err != nil {
		t.Fatal(err)
	}
	otherScan, err := e.s.ApplyScan(e.ctx, ScanRecord{RootID: other.ID, Started: time.Now()},
		Changes{New: []NewFile{f("kept.pdf", "hk")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.TagFiles(e.ctx, []int64{k["a.pdf"].FileID}, []tags.Tag{{Key: "type", Value: "bill"}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetFiles(e.ctx, []int64{k["a.pdf"].FileID}, SetValues{FileDate: "2024-01-31", SetFileDate: true,
		Retention: "7y", SetRetention: true, Covers: covers.Cover{From: "2024-01-01", To: "2024-01-31"},
		SetCovers: true}, now, "2026-11-29", SetOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := e.s.AddRule(e.ctx, e.root.ID, "", "*.pdf", "bills", "2026-11-29", now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Exclude(e.ctx, e.root.ID, "x", now); err != nil {
		t.Fatal(err)
	}
	// moved.pdf moved to the other root, found by a scan of this one (so its path there starts at this root's scan),
	// and an export was taken after this root's scan.
	m := k["moved.pdf"].FileID
	for _, q := range []string{
		`UPDATE paths SET valid_to_scan = ? WHERE file_id = ? AND valid_to_scan IS NULL`,
		`INSERT INTO paths (file_id, root_id, path, valid_from_scan) VALUES (?, ?, 'moved.pdf', ?)`,
		`INSERT INTO exports (created_utc, after_scan) VALUES ('2026-11-29T12:00:00Z', ?)`,
	} {
		var args []any
		switch q[0] {
		case 'U':
			args = []any{first, m}
		case 'I':
			if q[12] == 'p' {
				args = []any{m, other.ID, first}
			} else {
				args = []any{first}
			}
		}
		if _, err := e.s.exec(e.ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}

	p, err := e.s.PreviewRootRemoval(e.ctx, e.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Files != 2 || p.Retentions != 1 || p.FileDates != 1 || p.Covers != 1 || p.Tagged != 1 || p.Rules != 1 ||
		p.Excluded != 1 || p.OutsideFiles != 1 || p.Decisions() != 4 {
		t.Errorf("preview = %+v, want 2 files (1 retention set by hand, not counting the rule's), 1 file date, "+
			"1 cover, 1 tagged, 1 rule, 1 excluded, 1 outside", p)
	}
	// What has been written to the journals so far: every tag change and review.
	for _, key := range []string{metaPublishTags, metaPublishReviews} {
		if _, err := e.s.exec(e.ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, '1000')`, key); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.RemoveRoot(e.ctx, e.root.ID); err != nil {
		t.Fatal(err)
	}
	roots, err := e.s.Roots(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 || roots[0].ID != other.ID {
		t.Fatalf("roots = %+v, want only the other", roots)
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := e.s.db.QueryRowContext(e.ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, c := range []struct {
		what string
		q    string
		want int
	}{
		{"files", `SELECT count(*) FROM files`, 2},
		{"its scans", `SELECT count(*) FROM scans WHERE root_id = ` + itoa(e.root.ID), 0},
		{"paths of the moved file in it", `SELECT count(*) FROM paths WHERE root_id = ` + itoa(e.root.ID), 0},
		{"tags", `SELECT count(*) FROM tags`, 0},
		{"rules", `SELECT count(*) FROM rules`, 0},
		{"excluded", `SELECT count(*) FROM excluded_dirs`, 0},
		{"policies kept", `SELECT count(*) FROM policies WHERE name = 'bills'`, 1},
		{"dangling keys", `SELECT count(*) FROM pragma_foreign_key_check`, 0},
		{"the moved file's path names a scan that stays",
			`SELECT count(*) FROM paths WHERE file_id = ` + itoa(m) + ` AND valid_from_scan = ` + itoa(otherScan), 1},
		{"the export names a scan that stays", `SELECT count(*) FROM exports WHERE after_scan = ` + itoa(otherScan), 1},
		{"the tags cursor is at the highest id left", `SELECT count(*) FROM meta WHERE key = '` + metaPublishTags +
			`' AND CAST(value AS INTEGER) = (SELECT coalesce(max(id), 0) FROM tag_changes)`, 1},
	} {
		if got := count(c.q); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
	// A tag added now has an id past the cursor, so it is written to the journals.
	var kept int64
	if err := e.s.db.QueryRow(`SELECT file_id FROM paths WHERE path = 'kept.pdf'`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.TagFiles(e.ctx, []int64{kept}, []tags.Tag{{Key: "type", Value: "x"}}, now); err != nil {
		t.Fatal(err)
	}
	if got := count(`SELECT count(*) FROM tag_changes WHERE id > (SELECT CAST(value AS INTEGER) FROM meta WHERE key = '` +
		metaPublishTags + `')`); got != 1 {
		t.Errorf("tag changes past the cursor after the removal: %d, want 1", got)
	}
}

// TestRemoveRootKeepsAFileCurrentElsewhere: a file with a current path in another root as well is that root's: it
// keeps its record and its decisions, and loses only its path in the root removed.
func TestRemoveRootKeepsAFileCurrentElsewhere(t *testing.T) {
	e := newReviewEnv(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	e.apply(Changes{New: []NewFile{f("both.pdf", "hb")}})
	id := e.known()["both.pdf"].FileID
	other, err := e.s.AddRoot(e.ctx, tree(t, "x"))
	if err != nil {
		t.Fatal(err)
	}
	scan, err := e.s.ApplyScan(e.ctx, ScanRecord{RootID: other.ID, Started: time.Now()}, Changes{})
	if err != nil {
		t.Fatal(err)
	}
	// Its path in the other root is older (a lower id) and still open; the newest is in the root removed.
	if _, err := e.s.exec(e.ctx, `INSERT INTO paths (id, file_id, root_id, path, valid_from_scan) VALUES (0, ?, ?, 'both.pdf', ?)`,
		id, other.ID, scan); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.TagFiles(e.ctx, []int64{id}, []tags.Tag{{Key: "type", Value: "bill"}}, now); err != nil {
		t.Fatal(err)
	}
	p, err := e.s.PreviewRootRemoval(e.ctx, e.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Files != 0 || p.Tagged != 0 || p.OutsideFiles != 1 {
		t.Errorf("preview = %+v, want no file forgotten, 1 outside", p)
	}
	if err := e.s.RemoveRoot(e.ctx, e.root.ID); err != nil {
		t.Fatal(err)
	}
	var tagsLeft, pathsLeft int
	if err := e.s.db.QueryRow(`SELECT (SELECT count(*) FROM tags WHERE file_id = ?1),
		(SELECT count(*) FROM paths WHERE file_id = ?1 AND valid_to_scan IS NULL)`, id).Scan(&tagsLeft, &pathsLeft); err != nil {
		t.Fatal(err)
	}
	if tagsLeft != 1 || pathsLeft != 1 {
		t.Errorf("tags %d, current paths %d: want the file kept, with its tag and its path in the other root",
			tagsLeft, pathsLeft)
	}
}

// TestRemoveRootRefused: a root with a tag index inside it is refused, and nothing changes.
func TestRemoveRootRefused(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a.pdf", "ha")}})
	if _, err := e.s.AddTagIndex(e.ctx, e.root.ID, "", "index", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.s.RemoveRoot(e.ctx, e.root.ID); !errors.Is(err, ErrRootHasIndex) {
		t.Fatalf("RemoveRoot = %v, want ErrRootHasIndex", err)
	}
	if roots, err := e.s.Roots(e.ctx); err != nil || len(roots) != 1 {
		t.Errorf("roots = %v, %v: want it kept", roots, err)
	}
}
