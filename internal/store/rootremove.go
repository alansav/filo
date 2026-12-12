package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/next"
)

// Removing a root (docs/design/roots.md, "Removing a root"): the register forgets it as if it had never been added.
// No file on disk is touched, and no journal line is written, so another device keeps every decision.

// ErrRootHasIndex refuses removing a root while a tag index has pages inside it: only filo indexes remove removes
// them (hard rules).
var ErrRootHasIndex = errors.New("a tag index has its pages inside it")

// ErrNoOtherScan refuses removing a root when files outside it still name its scans (they moved out of it) and no
// other root has a scan to name instead.
var ErrNoOtherScan = next.New("files that moved out of it name its scans, and no other root has been scanned",
	next.ScanTheirRoot, "")

// RootRemoval is what removing a root forgets, counted.
type RootRemoval struct {
	Root         Root
	Files        int64 // the files whose last path is in it, present, missing or deleted by filo
	Retentions   int64 // of them, those with a retention or a policy set by hand or in the CSV, not by a rule
	FileDates    int64 // of them, those with a file_date
	Covers       int64 // of them, those with a cover
	Tagged       int64 // of them, those with a tag
	Rules        int64 // the directory rules under it
	Synced       []SyncedDir
	Indexes      []TagIndex // tag indexes inside it: the removal is refused while there is one
	Excluded     int64      // directories under it excluded from duplicates
	FoundMarks   int64      // marks the scans found in it, neither joined nor ignored
	OutsideFiles int64      // files now in other roots that were once in it: they keep everything but its paths
}

// Decisions are the person's decisions the removal forgets: retentions set by hand or in the CSV (not those a
// directory rule set, which the rules count), file dates, covers and tagged files, of the files not deleted by filo.
func (r RootRemoval) Decisions() int64 { return r.Retentions + r.FileDates + r.Covers + r.Tagged }

// forgetFiles selects the files of root ?1: those whose most recent path row is in it and that have no current path
// in another root (a file with one there is that root's, and keeps its record).
const forgetFiles = `SELECT p.file_id ` + lastPathIn

// lastPathIn is the FROM and WHERE of forgetFiles: p is each such file's most recent path row.
const lastPathIn = `FROM paths p
	WHERE p.root_id = ?1 AND p.id = (SELECT max(q.id) FROM paths q WHERE q.file_id = p.file_id)
	AND NOT EXISTS (SELECT 1 FROM paths o WHERE o.file_id = p.file_id AND o.root_id <> ?1 AND o.valid_to_scan IS NULL)`

// PreviewRootRemoval counts what removing root rootID would forget. It writes nothing.
func (s *Store) PreviewRootRemoval(ctx context.Context, rootID int64) (RootRemoval, error) {
	var res RootRemoval
	roots, err := s.Roots(ctx)
	if err != nil {
		return res, err
	}
	for _, r := range roots {
		if r.ID == rootID {
			res.Root = r
		}
	}
	if res.Root.ID == 0 {
		return res, fmt.Errorf("root %d: %w", rootID, ErrNoRoot)
	}
	counts := []struct {
		to *int64
		q  string
	}{
		{&res.Files, `SELECT count(*) FROM (` + forgetFiles + `)`},
		{&res.Retentions, `SELECT count(*) FROM files WHERE id IN (` + forgetFiles + `) AND deleted_utc IS NULL
			AND (retention IS NOT NULL OR policy_id IS NOT NULL) AND rule_id IS NULL`},
		{&res.FileDates, `SELECT count(*) FROM files WHERE id IN (` + forgetFiles + `) AND deleted_utc IS NULL
			AND file_date IS NOT NULL`},
		{&res.Covers, `SELECT count(*) FROM files WHERE id IN (` + forgetFiles + `) AND deleted_utc IS NULL
			AND covers_from IS NOT NULL`},
		{&res.Tagged, `SELECT count(DISTINCT t.file_id) FROM tags t JOIN files f ON f.id = t.file_id
			WHERE t.file_id IN (` + forgetFiles + `) AND f.deleted_utc IS NULL`},
		{&res.Rules, `SELECT (SELECT count(*) FROM rules WHERE root_id = ?1) +
			(SELECT count(*) FROM filing_rules WHERE root_id = ?1)`},
		{&res.Excluded, `SELECT count(*) FROM excluded_dirs WHERE root_id = ?1`},
		{&res.FoundMarks, `SELECT count(*) FROM found_marks WHERE root_id = ?1`},
		{&res.OutsideFiles, `SELECT count(DISTINCT file_id) FROM paths WHERE root_id = ?1
			AND file_id NOT IN (` + forgetFiles + `)`},
	}
	for _, c := range counts {
		if err := s.db.QueryRowContext(ctx, c.q, rootID).Scan(c.to); err != nil {
			return res, fmt.Errorf("count: %w", err)
		}
	}
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return res, err
	}
	for _, d := range dirs {
		if d.RootID == rootID {
			res.Synced = append(res.Synced, d)
		}
	}
	ixs, err := s.TagIndexes(ctx)
	if err != nil {
		return res, err
	}
	for _, ix := range ixs {
		if ix.RootID == rootID {
			res.Indexes = append(res.Indexes, ix)
		}
	}
	return res, nil
}

// RemoveRoot forgets root rootID in one transaction, which leaves a snapshot: its scans and their events, the files
// whose last path is in it with everything recorded about them (paths, retentions, file dates, tags, export rows,
// reviews, duplicates decisions about them), its directory rules, excluded directories and found marks, and the
// synced directories in it (this device leaves them, as RemoveSynced does; no journal line is written). It keeps the
// policies, the tag names and the contents marked always, which are no root's. A file now in another root that was
// once in it keeps its record but loses its paths there, and whatever named one of its scans names the nearest scan
// that stays. Refused with ErrRootHasIndex while a tag index is inside it.
func (s *Store) RemoveRoot(ctx context.Context, rootID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM roots WHERE id = ?`, rootID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("root %d: %w", rootID, ErrNoRoot)
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM tag_indexes WHERE root_id = ?`, rootID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrRootHasIndex
	}
	steps := []string{
		`CREATE TEMP TABLE rm_files AS ` + forgetFiles,
		`CREATE TEMP TABLE rm_scans AS SELECT id FROM scans WHERE root_id = ?1`,
		`CREATE TEMP TABLE rm_paths AS SELECT id FROM paths WHERE root_id = ?1 OR file_id IN (SELECT file_id FROM rm_files)`,
		// The synced directories in it: this device leaves each (RemoveSynced), writing nothing to a journal.
		`CREATE TEMP TABLE rm_synced AS SELECT id FROM synced_dirs WHERE root_id = ?1`,
	}
	steps = append(steps, leaveSynced("rm_synced")...)
	steps = append(steps,
		`DELETE FROM found_marks WHERE root_id = ?1`,
		`DELETE FROM excluded_dirs WHERE root_id = ?1`,
		// Its rules: a file elsewhere that one dated keeps its policy, no longer counted as the rule's.
		`UPDATE files SET rule_id = NULL WHERE rule_id IN (SELECT id FROM rules WHERE root_id = ?1)`,
		`DELETE FROM rules WHERE root_id = ?1`,
		`CREATE TEMP TABLE rm_filing AS SELECT id FROM filing_rules WHERE root_id = ?1`,
	)
	steps = append(steps, forgetFilingRules("rm_filing")...)
	steps = append(steps, `DELETE FROM filing_declines WHERE root_id = ?1`)
	// Its files, with everything recorded about them, and its scans' events.
	steps = append(steps, forgetFileRows("rm_files", "rm_paths")...)
	steps = append(steps, `DELETE FROM events WHERE scan_id IN rm_scans`)
	// What stays and names one of its scans names the nearest that stays. A path's start, and when a file was first
	// seen, move to the first one at or after it (never claiming the file was there before it was seen); when a file
	// was reviewed, exported after or unreadable since move to the last one at or before it (a review never comes
	// later than it did, an unreadable file stays flagged at least as long). Each falls back to the other side.
	after := func(col string) string {
		return `coalesce((SELECT min(id) FROM scans WHERE root_id <> ?1 AND id >= ` + col + `),
			(SELECT max(id) FROM scans WHERE root_id <> ?1 AND id <= ` + col + `))`
	}
	before := func(col string) string {
		return `coalesce((SELECT max(id) FROM scans WHERE root_id <> ?1 AND id <= ` + col + `),
			(SELECT min(id) FROM scans WHERE root_id <> ?1 AND id >= ` + col + `))`
	}
	for _, c := range []struct {
		table, col string
		nearest    func(string) string
	}{
		{"paths", "valid_from_scan", after}, {"paths", "valid_to_scan", after}, {"files", "first_seen_scan", after},
		{"files", "unreadable_since_scan", before}, {"files", "reviewed_after_scan", before},
		{"exports", "after_scan", before},
	} {
		steps = append(steps, `UPDATE `+c.table+` SET `+c.col+` = `+c.nearest(c.col)+
			` WHERE `+c.col+` IN rm_scans`)
	}
	steps = append(steps, lowerCursors()...)
	steps = append(steps,
		`DELETE FROM scans WHERE id IN rm_scans`,
		`DELETE FROM roots WHERE id = ?1`,
		`DROP TABLE rm_files`, `DROP TABLE rm_scans`, `DROP TABLE rm_paths`, `DROP TABLE rm_synced`,
		`DROP TABLE rm_filing`)
	for i, q := range steps {
		if i == 3 { // rm_files, rm_scans and rm_paths are made: is there a scan to name instead of its own?
			if err := noOtherScan(ctx, tx, rootID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, q, rootID); err != nil {
			return fmt.Errorf("remove root: %w", err)
		}
	}
	return s.commit(tx)
}

// noOtherScan returns ErrNoOtherScan when something that stays names one of root rootID's scans in a column that
// needs one (a path's start, when a file was first seen) and no other root has a scan to name instead.
func noOtherScan(ctx context.Context, tx *sql.Tx, rootID int64) error {
	var others, naming int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM scans WHERE root_id <> ?`, rootID).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM paths WHERE id NOT IN rm_paths AND valid_from_scan IN rm_scans) +
		(SELECT count(*) FROM files WHERE id NOT IN rm_files AND first_seen_scan IN rm_scans)`).Scan(&naming); err != nil {
		return err
	}
	if naming > 0 {
		return ErrNoOtherScan
	}
	return nil
}

// leaveSynced is the statements by which this device leaves the synced directories whose ids are in table, as
// RemoveSynced does, writing nothing to a journal.
func leaveSynced(table string) []string {
	var out []string
	for _, t := range []string{"journal_lines", "journals", "decisions", "replaced", "shared_files", "settings_seen",
		"dir_cursors"} {
		out = append(out, `DELETE FROM `+t+` WHERE synced_id IN `+table)
	}
	return append(out, `DELETE FROM synced_dirs WHERE id IN `+table)
}

// forgetFilingRules is the statements that remove the filing rules whose ids are in table, with their tags and the
// questions they left waiting.
func forgetFilingRules(table string) []string {
	return []string{
		`DELETE FROM filing_questions WHERE rule_id IN ` + table,
		`DELETE FROM filing_rule_tags WHERE rule_id IN ` + table,
		`DELETE FROM filing_rules WHERE id IN ` + table,
	}
}

// forgetFileRows is the statements that forget the files whose ids are in table files with everything recorded about
// them (questions waiting and their history, tags, tag changes, reviews, export rows, duplicates records, events), and the path rows in table paths, which
// must hold every path of those files.
func forgetFileRows(files, paths string) []string {
	return []string{
		`DELETE FROM filing_questions WHERE file_id IN ` + files,
		`DELETE FROM filing_question_changes WHERE file_id IN ` + files,
		`DELETE FROM tags WHERE file_id IN ` + files,
		`DELETE FROM tag_changes WHERE file_id IN ` + files,
		`DELETE FROM reviews WHERE file_id IN ` + files,
		`DELETE FROM export_rows WHERE file_id IN ` + files,
		`DELETE FROM duplicate_records WHERE file_id IN ` + files,
		`UPDATE shared_files SET file_id = NULL WHERE file_id IN ` + files,
		`UPDATE export_rows SET path_id = NULL WHERE path_id IN ` + paths,
		`DELETE FROM paths WHERE id IN ` + paths,
		`DELETE FROM files WHERE id IN ` + files,
		`DELETE FROM events WHERE file_id IN ` + files,
	}
}

// lowerCursors is the statements that lower the cursors of what has been written to the journals to the highest id
// left, after rows were removed: SQLite gives a new row the highest id left plus one, so the ids removed come back,
// and a new row must still be written.
func lowerCursors() []string {
	var out []string
	for _, c := range []struct{ meta, column, table string }{
		{metaPublishReviews, "reviews", "reviews"}, {metaPublishTags, "tag_changes", "tag_changes"},
		{metaPublishEvents, "events", "events"},
		{metaPublishQuestions, "filing_questions", "filing_question_changes"},
	} {
		top := `(SELECT coalesce(max(id), 0) FROM ` + c.table + `)`
		out = append(out,
			`UPDATE meta SET value = CAST(min(CAST(value AS INTEGER), `+top+`) AS TEXT) WHERE key = '`+c.meta+`'`,
			`UPDATE dir_cursors SET `+c.column+` = min(`+c.column+`, `+top+`)`)
	}
	return out
}
