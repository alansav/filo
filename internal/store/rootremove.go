package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Removing a root (docs/design.md, Roots, "Removing a root"): the register forgets it as if it had never been added.
// No file on disk is touched, and no journal line is written, so another device keeps every decision.

// ErrRootHasIndex refuses removing a root while a tag index has pages inside it: only filo indexes remove removes
// them (hard rules).
var ErrRootHasIndex = errors.New("a tag index has its pages inside it")

// ErrNoOtherScan refuses removing a root when files outside it still name its scans (they moved out of it) and no
// other root has a scan to name instead.
var ErrNoOtherScan = errors.New("files that moved out of it name its scans, and no other root has been scanned: " +
	"scan the root they are in first")

// RootRemoval is what removing a root forgets, counted.
type RootRemoval struct {
	Root         Root
	Files        int64 // the files whose last path is in it, present, missing or deleted by filo
	Retentions   int64 // of them, those with a retention or a policy
	FileDates    int64 // of them, those with a file_date
	Tagged       int64 // of them, those with a tag
	Rules        int64 // the directory rules under it
	Synced       []SyncedDir
	Indexes      []TagIndex // tag indexes inside it: the removal is refused while there is one
	Excluded     int64      // directories under it excluded from duplicates
	FoundMarks   int64      // marks the scans found in it, neither joined nor ignored
	OutsideFiles int64      // files now in other roots that were once in it: they keep everything but its paths
}

// Decisions are the person's decisions the removal forgets: retentions, file dates and tagged files.
func (r RootRemoval) Decisions() int64 { return r.Retentions + r.FileDates + r.Tagged }

// forgetFiles selects the files of root ?1: those whose most recent path row is in it.
const forgetFiles = `SELECT p.file_id FROM paths p
	WHERE p.root_id = ?1 AND p.id = (SELECT max(q.id) FROM paths q WHERE q.file_id = p.file_id)`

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
		{&res.Retentions, `SELECT count(*) FROM files WHERE id IN (` + forgetFiles + `)
			AND (retention IS NOT NULL OR policy_id IS NOT NULL)`},
		{&res.FileDates, `SELECT count(*) FROM files WHERE id IN (` + forgetFiles + `) AND file_date IS NOT NULL`},
		{&res.Tagged, `SELECT count(DISTINCT file_id) FROM tags WHERE file_id IN (` + forgetFiles + `)`},
		{&res.Rules, `SELECT count(*) FROM rules WHERE root_id = ?1`},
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
		`DELETE FROM journal_lines WHERE synced_id IN rm_synced`,
		`DELETE FROM journals WHERE synced_id IN rm_synced`,
		`DELETE FROM decisions WHERE synced_id IN rm_synced`,
		`DELETE FROM replaced WHERE synced_id IN rm_synced`,
		`DELETE FROM shared_files WHERE synced_id IN rm_synced`,
		`DELETE FROM settings_seen WHERE synced_id IN rm_synced`,
		`DELETE FROM dir_cursors WHERE synced_id IN rm_synced`,
		`DELETE FROM synced_dirs WHERE id IN rm_synced`,
		`DELETE FROM found_marks WHERE root_id = ?1`,
		`DELETE FROM excluded_dirs WHERE root_id = ?1`,
		// Its rules: a file elsewhere that one dated keeps its policy, no longer counted as the rule's.
		`UPDATE files SET rule_id = NULL WHERE rule_id IN (SELECT id FROM rules WHERE root_id = ?1)`,
		`DELETE FROM rules WHERE root_id = ?1`,
		// Its files, with everything recorded about them.
		`DELETE FROM tags WHERE file_id IN rm_files`,
		`DELETE FROM tag_changes WHERE file_id IN rm_files`,
		`DELETE FROM reviews WHERE file_id IN rm_files`,
		`DELETE FROM export_rows WHERE file_id IN rm_files`,
		`DELETE FROM duplicate_records WHERE file_id IN rm_files`,
		`UPDATE shared_files SET file_id = NULL WHERE file_id IN rm_files`,
		`UPDATE export_rows SET path_id = NULL WHERE path_id IN rm_paths`,
		`DELETE FROM paths WHERE id IN rm_paths`,
		`DELETE FROM files WHERE id IN rm_files`,
		`DELETE FROM events WHERE scan_id IN rm_scans`,
	}
	// What stays and names one of its scans names the nearest that stays: the first one at or after it, or else
	// the last one before it.
	nearest := func(col string) string {
		return `coalesce((SELECT min(id) FROM scans WHERE root_id <> ?1 AND id >= ` + col + `),
			(SELECT max(id) FROM scans WHERE root_id <> ?1 AND id <= ` + col + `))`
	}
	for _, c := range []struct{ table, col string }{
		{"paths", "valid_from_scan"}, {"paths", "valid_to_scan"}, {"files", "first_seen_scan"},
		{"files", "unreadable_since_scan"}, {"files", "reviewed_after_scan"}, {"exports", "after_scan"},
	} {
		steps = append(steps, `UPDATE `+c.table+` SET `+c.col+` = `+nearest(c.col)+
			` WHERE `+c.col+` IN rm_scans`)
	}
	steps = append(steps,
		`DELETE FROM scans WHERE id IN rm_scans`,
		`DELETE FROM roots WHERE id = ?1`,
		`DROP TABLE rm_files`, `DROP TABLE rm_scans`, `DROP TABLE rm_paths`, `DROP TABLE rm_synced`)
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q, rootID); err != nil {
			if isForeignKey(err) {
				return ErrNoOtherScan
			}
			return fmt.Errorf("remove root: %w", err)
		}
	}
	return s.commit(tx)
}

// isForeignKey reports a foreign key or NOT NULL constraint failing: a row that stays still names one of the
// removed root's scans, with no other scan to name instead.
func isForeignKey(err error) bool {
	return strings.Contains(err.Error(), "FOREIGN KEY constraint failed") ||
		strings.Contains(err.Error(), "NOT NULL constraint failed")
}
