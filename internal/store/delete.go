package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alansav/filo/internal/tags"
)

// Event kinds shared with other packages: what a delete run records (besides 'changed' and 'error'), and the scan's
// kinds that the report and the scan output name.
const (
	EventDeleted = "deleted"
	// EventSameAsDeleted is a scan's hint that a new file has the content of a file filo deleted (restored from a
	// backup, say). The rows stay separate: the new file needs a retention of its own.
	EventSameAsDeleted = "same_as_deleted"
	// EventOtherFS is a directory a scan did not enter, being on another filesystem.
	EventOtherFS = "other_fs"
)

// Candidate is a deletion candidate (a present file whose status is expired) with what the check at the moment of
// deleting needs.
type Candidate struct {
	FileItem
	RootID       int64
	PathID       int64
	CtimeNS      int64  // 0 = not known
	Ino          uint64 // 0 = not known
	LinkTarget   string // symlinks
	ReviewedHash string // the content its retention was set on (for a duplicate copy: the content exported)
	DuplicateOf  string // a duplicate copy being deleted: the copy kept, absolute; "" otherwise
	// Heirs: a duplicate copy being deleted: every copy kept in its group, which takes its tags as it is deleted
	// (docs/design/duplicates.md, "Tags of a deleted copy").
	Heirs []Heir
}

// Heir is a copy kept by filo duplicates apply, which takes the tags of the copies deleted in its group.
type Heir struct {
	FileID, RootID int64
	Path           string // relative to its root
}

// Candidates returns the deletion candidates under the filter, ordered by root and path. today is the local date.
func (s *Store) Candidates(ctx context.Context, today string, f Filter) ([]Candidate, error) {
	items, err := s.Files(ctx, today, f)
	if err != nil {
		return nil, err
	}
	conflicts, err := s.ConflictedFiles(ctx)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, it := range items {
		if it.Status != StatusExpired || decisionInConflict(conflicts[it.FileID]) {
			continue // a file whose date or retention devices disagree on is never a candidate
		}
		c := Candidate{FileItem: it}
		var ino int64
		err := s.db.QueryRowContext(ctx, `
			SELECT p.id, p.root_id, f.ctime_ns, coalesce(f.inode, 0), coalesce(f.link_target, ''),
			       coalesce(f.reviewed_hash, '')
			FROM paths p JOIN files f ON f.id = p.file_id
			WHERE p.file_id = ? AND p.path = ? AND p.valid_to_scan IS NULL`, it.FileID, it.Path).
			Scan(&c.PathID, &c.RootID, &c.CtimeNS, &ino, &c.LinkTarget, &c.ReviewedHash)
		if err != nil {
			return nil, fmt.Errorf("read candidate %s: %w", it.AbsPath(), err)
		}
		c.Ino = uint64(ino)
		out = append(out, c)
	}
	return out, nil
}

// DeleteRun records what one run of filo dispose did. Each outcome is written in its own transaction as soon as it
// happens, so an interrupted run leaves an accurate record. In each root it touches, the run is recorded as a scan of
// kind 'delete', which the deleted files' paths are closed at and the run's events belong to. Finish closes those.
type DeleteRun struct {
	s        *Store
	started  time.Time
	roots    map[int64]*runRoot
	deleted  []int64        // the files the run deleted, for RemoveSpentTriggers
	tookTags map[int64]bool // the copies kept that took tags from a copy deleted
}

type runRoot struct {
	scanID                  int64
	checked, changed, error int
}

// BeginDeleteRun starts recording a delete run. Nothing is written until the first outcome.
func (s *Store) BeginDeleteRun(started time.Time) *DeleteRun {
	return &DeleteRun{s: s, started: started, roots: map[int64]*runRoot{}, tookTags: map[int64]bool{}}
}

// root returns the run's record in a root, creating its scan row on first use.
func (r *DeleteRun) root(ctx context.Context, rootID int64) (*runRoot, error) {
	if rr, ok := r.roots[rootID]; ok {
		return rr, nil
	}
	res, err := r.s.exec(ctx, `INSERT INTO scans (started_utc, root_id, kind) VALUES (?, ?, 'delete')`,
		utc(r.started), rootID)
	if err != nil {
		return nil, fmt.Errorf("record delete run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	rr := &runRoot{scanID: id}
	r.roots[rootID] = rr
	return rr, nil
}

// record runs fn in one transaction with the run's scan in c's root.
func (r *DeleteRun) record(ctx context.Context, c Candidate, fn func(tx *sql.Tx, scanID int64) error) (*runRoot, error) {
	rr, err := r.root(ctx, c.RootID)
	if err != nil {
		return nil, err
	}
	tx, err := r.s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := fn(tx, rr.scanID); err != nil {
		return nil, err
	}
	if err := r.s.commit(tx); err != nil {
		return nil, err
	}
	rr.checked++
	return rr, nil
}

func insertEvent(ctx context.Context, tx *sql.Tx, scanID int64, kind string, fileID int64, path, detail string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO events (scan_id, kind, file_id, path, detail) VALUES (?, ?, ?, ?, ?)`,
		scanID, kind, fileID, nullString(path), nullString(detail))
	return err
}

// Deleted records that c was deleted at now: the file is marked deleted, its path closed and a deleted event
// recorded. The row stays, with its last path, hash, size and retention: it is the history of what filo deleted. Each
// of c's heirs takes the tags of c's that it lacks, in the same transaction (see heirsTakeTags).
func (r *DeleteRun) Deleted(ctx context.Context, c Candidate, now time.Time) error {
	var took []int64
	made := map[int64]int64{} // the run's scans made in the heirs' roots, kept only once committed
	_, err := r.record(ctx, c, func(tx *sql.Tx, scanID int64) error {
		var err error
		if took, err = r.heirsTakeTags(ctx, tx, c, now, made); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE files SET deleted_utc = ? WHERE id = ? AND deleted_utc IS NULL`,
			utc(now), c.FileID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE paths SET valid_to_scan = ? WHERE id = ? AND valid_to_scan IS NULL`,
			scanID, c.PathID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("path %d was not current (affected %d, %v)", c.PathID, n, err)
		}
		detail := "retention " + c.Retention
		if c.KeepUntil != c.Retention {
			detail += ", kept until " + c.KeepUntil
		}
		if c.DuplicateOf != "" {
			detail = "duplicate; the copy kept is " + c.DuplicateOf
		}
		return insertEvent(ctx, tx, scanID, EventDeleted, c.FileID, c.Path, detail)
	})
	if err != nil {
		return fmt.Errorf("record the deletion of %s: %w", c.AbsPath(), err)
	}
	r.deleted = append(r.deleted, c.FileID)
	for rootID, scanID := range made {
		r.roots[rootID] = &runRoot{scanID: scanID}
	}
	for _, id := range took {
		r.tookTags[id] = true
	}
	return nil
}

// heirsTakeTags gives each of c's heirs that filo has not deleted every tag of c's it lacks (in any case), with c's
// spelling, recorded as a change by filo duplicates apply (so it goes to the journal as one by filo tag would) and as
// a took-tags event on the heir naming the tags and c. A once key's second value or a value its list lacks is added
// all the same, for filo tags to report (docs/design/duplicates.md, "Tags of a deleted copy"). It returns the heirs
// that took a tag.
func (r *DeleteRun) heirsTakeTags(ctx context.Context, tx *sql.Tx, c Candidate, now time.Time,
	made map[int64]int64) ([]int64, error) {
	if len(c.Heirs) == 0 {
		return nil, nil
	}
	ts, err := queryAll(ctx, tx, func(rows *sql.Rows) (tags.Tag, error) {
		var t tags.Tag
		return t, rows.Scan(&t.Key, &t.Value)
	}, `SELECT key, value FROM tags WHERE file_id = ? ORDER BY key, folded`, c.FileID)
	if err != nil || len(ts) == 0 {
		return nil, err
	}
	keys := keysOf(ts)
	if err := dropStaleKeys(ctx, tx, keys); err != nil {
		return nil, err
	}
	var took []int64
	for _, h := range c.Heirs {
		var live bool
		if err := tx.QueryRowContext(ctx, `SELECT deleted_utc IS NULL FROM files WHERE id = ?`, h.FileID).
			Scan(&live); err != nil {
			return nil, fmt.Errorf("read the copy kept %d: %w", h.FileID, err)
		}
		if !live || h.FileID == c.FileID {
			continue
		}
		var names []string
		for _, t := range ts {
			added, err := addTag(ctx, tx, h.FileID, t, tagByDuplicates, now)
			if err != nil {
				return nil, err
			}
			if added {
				names = append(names, t.String())
			}
		}
		if len(names) == 0 {
			continue
		}
		scanID, err := r.rootIn(ctx, tx, h.RootID, made)
		if err != nil {
			return nil, err
		}
		if err := insertEvent(ctx, tx, scanID, EventCopyTags, h.FileID, h.Path,
			"took the tags of the copy deleted, "+c.AbsPath()+": "+strings.Join(names, "; ")); err != nil {
			return nil, err
		}
		took = append(took, h.FileID)
	}
	return took, settleKeys(ctx, tx, keys, now)
}

// rootIn is the run's scan in a root, made in tx if the run has none there yet (and noted in made, for the caller
// to keep once tx is committed): a write outside tx would wait for it.
func (r *DeleteRun) rootIn(ctx context.Context, tx *sql.Tx, rootID int64, made map[int64]int64) (int64, error) {
	if rr, ok := r.roots[rootID]; ok {
		return rr.scanID, nil
	}
	if id, ok := made[rootID]; ok {
		return id, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO scans (started_utc, root_id, kind) VALUES (?, ?, 'delete')`,
		utc(r.started), rootID)
	if err != nil {
		return 0, fmt.Errorf("record delete run: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	made[rootID] = id
	return id, nil
}

// TookTags is how many copies kept took tags from the copies the run deleted.
func (r *DeleteRun) TookTags() int { return len(r.tookTags) }

// Changed records that c's content was found changed when it was re-read: its new properties are stored as a scan
// would store them, so it needs a new retention.
func (r *DeleteRun) Changed(ctx context.Context, c Candidate, u FileUpdate) error {
	rr, err := r.record(ctx, c, func(tx *sql.Tx, scanID int64) error {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET size = ?, mtime_ns = ?, ctime_ns = ?, hash = ?, inode = ?,
			unreadable_since_scan = NULL WHERE id = ?`, u.Size, u.MtimeNS, u.CtimeNS, nullString(u.Hash),
			nullIno(u.Ino), c.FileID); err != nil {
			return err
		}
		return insertEvent(ctx, tx, scanID, "changed", c.FileID, c.Path, "content, found by filo dispose")
	})
	if err != nil {
		return fmt.Errorf("record the change of %s: %w", c.AbsPath(), err)
	}
	rr.changed++
	return nil
}

// Unreadable records that c could not be read: it is flagged unreadable as a scan would flag it, so it is not a
// candidate again until a scan reads it.
func (r *DeleteRun) Unreadable(ctx context.Context, c Candidate, why string) error {
	rr, err := r.record(ctx, c, func(tx *sql.Tx, scanID int64) error {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET unreadable_since_scan = coalesce(unreadable_since_scan, ?)
			WHERE id = ?`, scanID, c.FileID); err != nil {
			return err
		}
		return insertEvent(ctx, tx, scanID, "error", c.FileID, c.Path, why)
	})
	if err != nil {
		return fmt.Errorf("record that %s is unreadable: %w", c.AbsPath(), err)
	}
	rr.error++
	return nil
}

// Finish marks the run's scans finished. Call it however the run ended.
func (r *DeleteRun) Finish(ctx context.Context, finished time.Time) error {
	var errs []error
	for _, rr := range r.roots {
		if _, err := r.s.exec(ctx, `UPDATE scans SET finished_utc = ?, files_seen = ?, new_count = 0,
			changed_count = ?, moved_count = 0, missing_count = 0, error_count = ?, elapsed_ms = ? WHERE id = ?`,
			utc(finished), rr.checked, rr.changed, rr.error, finished.Sub(r.started).Milliseconds(),
			rr.scanID); err != nil {
			errs = append(errs, fmt.Errorf("finish delete run: %w", err))
		}
	}
	return errors.Join(errs...)
}

// RemoveSpentTriggers removes each fired trigger whose last present file the run deleted (Store.RemoveSpentTriggers),
// and returns them, by name, as they were. Call it once the run is over, however it ended.
func (r *DeleteRun) RemoveSpentTriggers(ctx context.Context, now time.Time) ([]Trigger, error) {
	return r.s.RemoveSpentTriggers(ctx, r.deleted, now)
}

// SetRetention sets one present file's retention, from filo dispose's prompt. It keeps the file's file_date and
// works keep_until out again; the retention covers the file's current content, which for a candidate is the content
// its last retention was set on. It returns the new keep_until, and the retention it counts (a policy's value).
func (s *Store) SetRetention(ctx context.Context, fileID int64, retention string, now time.Time) (RetentionSet, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RetentionSet{}, err
	}
	defer tx.Rollback()
	var fileDate, coversTo string
	var hash sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT coalesce(f.file_date, ''), f.hash, coalesce(f.covers_to, '') FROM files f
		WHERE f.id = ? AND f.deleted_utc IS NULL
		  AND EXISTS (SELECT 1 FROM paths p WHERE p.file_id = f.id AND p.valid_to_scan IS NULL)`, fileID).
		Scan(&fileDate, &hash, &coversTo)
	if errors.Is(err, sql.ErrNoRows) {
		return RetentionSet{}, fmt.Errorf("file %d is no longer present", fileID)
	}
	if err != nil {
		return RetentionSet{}, fmt.Errorf("read file %d: %w", fileID, err)
	}
	// A policy name puts the file on that policy, which must exist: this prompt cannot ask to create one.
	value, policy := retention, sql.NullInt64{}
	if IsPolicyRef(retention) {
		p, err := readPolicy(ctx, tx, retention)
		if err != nil {
			return RetentionSet{}, err
		}
		if IsPeriod(p.Value) && fileDate == "" && coversTo == "" {
			return RetentionSet{}, NeedsFileDateError{p.Name, p.Value}
		}
		value, policy = p.Value, sql.NullInt64{Int64: p.ID, Valid: true}
	}
	keep, err := KeepUntilCovered(fileDate, coversTo, value)
	if err != nil {
		return RetentionSet{}, err
	}
	fired, trigAfter, err := fileTrigger(ctx, tx, fileID)
	if err != nil {
		return RetentionSet{}, err
	}
	keep = withTrigger(keep, fired, trigAfter)
	after, err := latestScan(ctx, tx)
	if err != nil {
		return RetentionSet{}, err
	}
	batch, err := newBatch(ctx, tx, now, "delete", "filo dispose")
	if err != nil {
		return RetentionSet{}, err
	}
	cell, err := fileTriggerCell(ctx, tx, fileID)
	if err != nil {
		return RetentionSet{}, err
	}
	cover, err := fileCoversCell(ctx, tx, fileID)
	if err != nil {
		return RetentionSet{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO reviews (batch_id, file_id, file_date, retention, keep_until, hash,
		trigger, covers) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, batch, fileID, nullString(fileDate), nullString(retention),
		nullString(keep), hash, nullString(cell), nullString(cover)); err != nil {
		return RetentionSet{}, fmt.Errorf("record retention: %w", err)
	}
	// A retention of its own takes the file off its policy, if it had one; a policy name puts it on that one.
	own := nullString(retention)
	if policy.Valid {
		own = sql.NullString{}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE files SET retention = ?, policy_id = ?, keep_until = ?, reviewed_utc = ?,
		reviewed_after_scan = ?, reviewed_hash = ?, rule_id = CASE WHEN policy_id IS ? THEN rule_id END WHERE id = ?`,
		own, policy, nullString(keep), utc(now), nullInt(after), hash, policy, fileID); err != nil {
		return RetentionSet{}, fmt.Errorf("record retention: %w", err)
	}
	if err := s.commit(tx); err != nil {
		return RetentionSet{}, fmt.Errorf("record retention: %w", err)
	}
	return RetentionSet{KeepUntil: keep, Value: value}, nil
}

// RetentionSet is what SetRetention set: the file's keep_until ("" when it has none) and the retention it was worked
// out from (a policy's value; "" for a policy that has none yet).
type RetentionSet struct {
	KeepUntil, Value string
}

// NoEnd reports whether the file has no end (status no end): a period counting from the end of a cover that has none yet.
func (r RetentionSet) NoEnd() bool { return r.KeepUntil == "" && IsPeriod(r.Value) }

// DeletedTotals is what filo has deleted, in all and in its last run that deleted anything.
type DeletedTotals struct {
	Files, Bytes         int64
	LastRunUTC           string // when that run started; "" = none
	LastFiles, LastBytes int64
}

// Deleted returns the totals of the files filo deleted. Bytes count regular files only.
func (s *Store) Deleted(ctx context.Context) (DeletedTotals, error) {
	var d DeletedTotals
	if err := s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(CASE WHEN kind = 'file' THEN size END), 0)
		FROM files WHERE deleted_utc IS NOT NULL`).Scan(&d.Files, &d.Bytes); err != nil {
		return d, fmt.Errorf("deleted files: %w", err)
	}
	if d.Files == 0 {
		return d, nil
	}
	err := s.db.QueryRowContext(ctx, `SELECT sc.started_utc FROM events e JOIN scans sc ON sc.id = e.scan_id
		WHERE e.kind = 'deleted' ORDER BY e.id DESC LIMIT 1`).Scan(&d.LastRunUTC)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, fmt.Errorf("last delete run: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*), coalesce(sum(CASE WHEN f.kind = 'file' THEN f.size END), 0)
		FROM events e JOIN scans sc ON sc.id = e.scan_id JOIN files f ON f.id = e.file_id
		WHERE e.kind = 'deleted' AND sc.kind = 'delete' AND sc.started_utc = ?`, d.LastRunUTC).
		Scan(&d.LastFiles, &d.LastBytes); err != nil {
		return d, fmt.Errorf("last delete run: %w", err)
	}
	return d, nil
}

// DeletedByHash returns, for each of the given hashes held by a file filo deleted, when the latest such file was
// deleted (RFC 3339, UTC).
func (s *Store) DeletedByHash(ctx context.Context, hashes []string) (map[string]string, error) {
	out := map[string]string{}
	err := inBatches(hashes, func(in string, args []any) error {
		pairs, err := queryAll(ctx, s.db, func(rows *sql.Rows) ([2]string, error) {
			var p [2]string
			err := rows.Scan(&p[0], &p[1])
			return p, err
		}, `SELECT hash, max(deleted_utc) FROM files
			WHERE deleted_utc IS NOT NULL AND kind = 'file' AND hash IN (`+in+`) GROUP BY hash`, args...)
		for _, p := range pairs {
			out[p[0]] = p[1]
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("find deleted files: %w", err)
	}
	return out, nil
}

// decisionInConflict reports whether keys (a file's keys in conflict) hold its date, its retention, its trigger or its
// cover.
func decisionInConflict(keys []string) bool {
	for _, k := range keys {
		if k == "date" || k == "retention" || k == "trigger" || k == "covers" {
			return true
		}
	}
	return false
}
