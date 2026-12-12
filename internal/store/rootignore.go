package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/walk"
)

// A root's ignore list (docs/design/roots.md, "The ignore list"): adding an entry forgets the registered files it
// newly covers, as removing a root forgets its files; removing one only takes it off the list. No file on disk is
// touched, and no journal line is written, so another device keeps every decision.

// ErrIgnoreChanged refuses an ignore whose register changed since the person was shown what it would forget, so
// that it would now forget work not shown.
var ErrIgnoreChanged = errors.New("the register changed since what the ignore removes was shown; run it again")

// ErrIgnoreCoversIndex refuses an ignore list entry that covers a tag index's directory: its pages would no longer
// be under a scanned directory, and only filo indexes remove removes them (hard rules).
var ErrIgnoreCoversIndex = errors.New("a tag index has its pages there")

// IgnoreRemoval is what adding an entry to a root's ignore list forgets, counted. Only what the entry newly covers
// counts: what the list already covered was forgotten when the entry covering it was added.
type IgnoreRemoval struct {
	Root       Root
	Entry      string
	Already    bool        // the entry is in the list already, character for character: nothing is written
	Files      int64       // the files whose last path it newly covers: present, missing or deleted by filo
	Retentions int64       // of them, those with a retention or a policy set by hand or in the CSV, not by a rule
	FileDates  int64       // of them, those with a file_date (only the person sets one)
	Covers     int64       // of them, those with a cover (only the person sets one)
	Tagged     int64       // of them, those with a tag
	Tags       []TagCount  // their tags, the most files first
	Rules      int64       // the directory rules on or under a directory it newly covers
	Duplicates int64       // the duplicates decisions forgotten: records of those files, excluded directories
	Synced     []SyncedDir // the synced directories it newly covers: this device leaves them
	Indexes    []TagIndex  // the tag indexes whose directory it covers: the entry is refused while there is one
}

// WorkLost reports whether the ignore would forget any of the person's work, and so must ask first: a retention, a
// file date, a cover or a tag of a file not deleted by filo, a directory rule, a duplicates decision, or a synced directory
// this device would leave.
func (r IgnoreRemoval) WorkLost() bool {
	return r.Retentions+r.FileDates+r.Covers+r.Tagged+r.Rules+r.Duplicates > 0 || len(r.Synced) > 0
}

// PreviewIgnore counts what adding entry to the ignore list of root rootID would forget. It writes nothing.
func (s *Store) PreviewIgnore(ctx context.Context, rootID int64, entry string) (IgnoreRemoval, error) {
	res, tx, err := s.ignore(ctx, rootID, entry, false)
	if tx != nil {
		tx.Rollback()
	}
	return res, err
}

// AddIgnore adds entry to the ignore list of root rootID and forgets, in one transaction that leaves a snapshot, what
// it newly covers: the files whose last path it covers (and that have no current path in another root) with
// everything recorded about them, the directory rules on or under a directory it covers (a file one dated keeps its
// policy, no longer counted as the rule's), the directories excluded from duplicates and the marks found there, and
// the synced directories there (this device leaves them, as RemoveSynced does). An entry already in the list writes
// nothing (Already). Refused with ErrIgnoreCoversIndex when the entry covers a tag index's directory, and with the
// reason when the entry is not valid (walk.CheckEntry). shown is what the person was shown (PreviewIgnore): if the
// register changed since so that more work would be forgotten, it is refused with ErrIgnoreChanged and writes nothing.
func (s *Store) AddIgnore(ctx context.Context, rootID int64, entry string, shown IgnoreRemoval) (IgnoreRemoval, error) {
	res, tx, err := s.ignore(ctx, rootID, entry, true)
	if tx == nil {
		return res, err
	}
	defer tx.Rollback()
	if err != nil {
		return res, err
	}
	if res.moreWorkThan(shown) {
		return res, ErrIgnoreChanged
	}
	return res, s.commit(tx)
}

// moreWorkThan reports whether r would forget work that shown did not count: more of any kind of work.
func (r IgnoreRemoval) moreWorkThan(shown IgnoreRemoval) bool {
	return r.Retentions > shown.Retentions || r.FileDates > shown.FileDates || r.Covers > shown.Covers ||
		r.Tagged > shown.Tagged || r.Rules > shown.Rules || r.Duplicates > shown.Duplicates || len(r.Synced) > len(shown.Synced)
}

// ignore counts what adding entry to root rootID's ignore list forgets and, if apply, forgets it and adds the entry,
// in the transaction it returns (nil when it began none: the entry is refused, or already in the list). The caller
// commits or rolls it back.
func (s *Store) ignore(ctx context.Context, rootID int64, entry string, apply bool) (IgnoreRemoval, *sql.Tx, error) {
	var res IgnoreRemoval
	if err := walk.CheckEntry(entry); err != nil {
		return res, nil, err
	}
	roots, err := s.Roots(ctx)
	if err != nil {
		return res, nil, err
	}
	for _, r := range roots {
		if r.ID == rootID {
			res.Root = r
		}
	}
	if res.Root.ID == 0 {
		return res, nil, fmt.Errorf("root %d: %w", rootID, ErrNoRoot)
	}
	res.Entry = entry
	if slices.Contains(res.Root.Ignore, entry) {
		res.Already = true
		return res, nil, nil
	}
	covers := func(rel string) bool { return walk.Ignores(rel, []string{entry}) }
	newly := func(rel string) bool { return covers(rel) && !walk.Ignores(rel, res.Root.Ignore) }

	ixs, err := s.TagIndexes(ctx)
	if err != nil {
		return res, nil, err
	}
	for _, ix := range ixs {
		if ix.RootID == rootID && covers(ix.Dir) {
			res.Indexes = append(res.Indexes, ix)
		}
	}
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return res, nil, err
	}
	for _, d := range dirs {
		if d.RootID == rootID && newly(d.Dir) {
			res.Synced = append(res.Synced, d)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, nil, err
	}
	// The ids of what goes, chosen here by matching paths, into temporary tables the statements read.
	for _, q := range []string{
		`CREATE TEMP TABLE ig_files (id INTEGER PRIMARY KEY)`, `CREATE TEMP TABLE ig_rules (id INTEGER PRIMARY KEY)`,
		`CREATE TEMP TABLE ig_synced (id INTEGER PRIMARY KEY)`, `CREATE TEMP TABLE ig_filing (id INTEGER PRIMARY KEY)`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return res, tx, fmt.Errorf("ignore: %w", err)
		}
	}
	files, err := matching(ctx, tx, `SELECT p.file_id, p.path `+lastPathIn, rootID, newly)
	if err != nil {
		return res, tx, err
	}
	rules, err := matching(ctx, tx, `SELECT id, dir FROM rules WHERE root_id = ?1`, rootID, newly)
	if err != nil {
		return res, tx, err
	}
	filing, err := matching(ctx, tx, `SELECT id, inbox FROM filing_rules WHERE root_id = ?1`, rootID, newly)
	if err != nil {
		return res, tx, err
	}
	for _, t := range []struct {
		table string
		ids   []int64
	}{{"ig_files", files}, {"ig_rules", rules}, {"ig_synced", syncedIDs(res.Synced)}, {"ig_filing", filing}} {
		for _, id := range t.ids {
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+t.table+` (id) VALUES (?)`, id); err != nil {
				return res, tx, fmt.Errorf("ignore: %w", err)
			}
		}
	}
	excluded, err := matchingDirs(ctx, tx, `SELECT path FROM excluded_dirs WHERE root_id = ?`, rootID, newly)
	if err != nil {
		return res, tx, err
	}
	marks, err := matchingDirs(ctx, tx, `SELECT dir FROM found_marks WHERE root_id = ?`, rootID, newly)
	if err != nil {
		return res, tx, err
	}
	declined, err := matchingDirs(ctx, tx, `SELECT DISTINCT inbox FROM filing_declines WHERE root_id = ?`, rootID,
		newly)
	if err != nil {
		return res, tx, err
	}

	res.Files, res.Rules = int64(len(files)), int64(len(rules)+len(filing))
	counts := []struct {
		to *int64
		q  string
	}{
		{&res.Retentions, `SELECT count(*) FROM files WHERE id IN ig_files AND deleted_utc IS NULL
			AND (retention IS NOT NULL OR policy_id IS NOT NULL) AND rule_id IS NULL`},
		{&res.FileDates, `SELECT count(*) FROM files WHERE id IN ig_files AND deleted_utc IS NULL
			AND file_date IS NOT NULL`},
		{&res.Covers, `SELECT count(*) FROM files WHERE id IN ig_files AND deleted_utc IS NULL
			AND covers_from IS NOT NULL`},
		{&res.Tagged, `SELECT count(DISTINCT t.file_id) FROM tags t JOIN files f ON f.id = t.file_id
			WHERE t.file_id IN ig_files AND f.deleted_utc IS NULL`},
		{&res.Duplicates, `SELECT count(*) FROM duplicate_records WHERE file_id IN ig_files`},
	}
	for _, c := range counts {
		if err := tx.QueryRowContext(ctx, c.q).Scan(c.to); err != nil {
			return res, tx, fmt.Errorf("count: %w", err)
		}
	}
	res.Duplicates += int64(len(excluded))
	res.Tags, err = queryAll(ctx, tx, func(rows *sql.Rows) (TagCount, error) {
		var c TagCount
		return c, rows.Scan(&c.Tag.Key, &c.Tag.Value, &c.Files)
	}, `SELECT t.key, (SELECT s.value FROM tags s WHERE s.key = t.key AND s.folded = t.folded
			AND s.file_id IN ig_files ORDER BY s.rowid LIMIT 1), count(*)
		FROM tags t JOIN files f ON f.id = t.file_id WHERE t.file_id IN ig_files AND f.deleted_utc IS NULL
		GROUP BY t.key, t.folded ORDER BY count(*) DESC, t.key, t.folded`)
	if err != nil {
		return res, tx, fmt.Errorf("count tags: %w", err)
	}
	if !apply {
		return res, tx, nil
	}
	if len(res.Indexes) > 0 {
		return res, tx, ErrIgnoreCoversIndex
	}

	list := append(slices.Clone(res.Root.Ignore), entry)
	ignores, err := Settings{Ignore: list}.ignoresJSON()
	if err != nil {
		return res, tx, err
	}
	steps := []string{`CREATE TEMP TABLE ig_paths AS SELECT id FROM paths WHERE file_id IN ig_files`}
	steps = append(steps, leaveSynced("ig_synced")...)
	steps = append(steps,
		`UPDATE files SET rule_id = NULL WHERE rule_id IN ig_rules`,
		`DELETE FROM rules WHERE id IN ig_rules`)
	steps = append(steps, forgetFilingRules("ig_filing")...)
	steps = append(steps, forgetFileRows("ig_files", "ig_paths")...)
	steps = append(steps, lowerCursors()...)
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return res, tx, fmt.Errorf("ignore: %w", err)
		}
	}
	for _, d := range excluded {
		if _, err := tx.ExecContext(ctx, `DELETE FROM excluded_dirs WHERE root_id = ? AND path = ?`, rootID, d); err != nil {
			return res, tx, fmt.Errorf("ignore: %w", err)
		}
	}
	for _, d := range declined {
		if _, err := tx.ExecContext(ctx, `DELETE FROM filing_declines WHERE root_id = ? AND inbox = ?`, rootID,
			d); err != nil {
			return res, tx, fmt.Errorf("ignore: %w", err)
		}
	}
	for _, d := range marks {
		if _, err := tx.ExecContext(ctx, `DELETE FROM found_marks WHERE root_id = ? AND dir = ?`, rootID, d); err != nil {
			return res, tx, fmt.Errorf("ignore: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE roots SET ignores = ? WHERE id = ?`, ignores, rootID); err != nil {
		return res, tx, fmt.Errorf("ignore: %w", err)
	}
	for _, t := range []string{"ig_files", "ig_rules", "ig_synced", "ig_paths", "ig_filing"} {
		if _, err := tx.ExecContext(ctx, `DROP TABLE `+t); err != nil {
			return res, tx, fmt.Errorf("ignore: %w", err)
		}
	}
	res.Root.Ignore = list
	return res, tx, nil
}

// matching reads the (id, path) rows of query, given rootID as ?1, and returns the ids whose path match accepts.
func matching(ctx context.Context, tx *sql.Tx, query string, rootID int64, match func(string) bool) ([]int64, error) {
	type row struct {
		id   int64
		path string
	}
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.path)
	}, query, rootID)
	if err != nil {
		return nil, fmt.Errorf("ignore: %w", err)
	}
	var out []int64
	for _, r := range rows {
		if match(r.path) {
			out = append(out, r.id)
		}
	}
	return out, nil
}

// matchingDirs reads the directories of query, given rootID, and returns those match accepts.
func matchingDirs(ctx context.Context, tx *sql.Tx, query string, rootID int64, match func(string) bool) ([]string, error) {
	dirs, err := queryAll(ctx, tx, func(r *sql.Rows) (string, error) {
		var d string
		return d, r.Scan(&d)
	}, query, rootID)
	if err != nil {
		return nil, fmt.Errorf("ignore: %w", err)
	}
	return slices.DeleteFunc(dirs, func(d string) bool { return !match(d) }), nil
}

func syncedIDs(dirs []SyncedDir) []int64 {
	var out []int64
	for _, d := range dirs {
		out = append(out, d.ID)
	}
	return out
}

// RemoveIgnore takes entry, character for character, off the ignore list of root rootID: nothing else changes, and
// the files it covered are found as new by the next scan. It reports whether the entry was in the list; one that was
// not writes nothing, so it takes no snapshot.
func (s *Store) RemoveIgnore(ctx context.Context, rootID int64, entry string) (Root, bool, error) {
	roots, err := s.Roots(ctx)
	if err != nil {
		return Root{}, false, err
	}
	i := slices.IndexFunc(roots, func(r Root) bool { return r.ID == rootID })
	if i < 0 {
		return Root{}, false, fmt.Errorf("root %d: %w", rootID, ErrNoRoot)
	}
	r := roots[i]
	at := slices.Index(r.Ignore, entry)
	if at < 0 {
		return r, false, nil
	}
	r.Ignore = slices.Delete(slices.Clone(r.Ignore), at, at+1)
	if len(r.Ignore) == 0 {
		r.Ignore = nil
	}
	ignores, err := r.ignoresJSON()
	if err != nil {
		return Root{}, false, err
	}
	if _, err := s.exec(ctx, `UPDATE roots SET ignores = ? WHERE id = ?`, ignores, rootID); err != nil {
		return Root{}, false, fmt.Errorf("include in root %s: %w", r.Path, err)
	}
	return r, true, nil
}

// underPrefix is an absorbed root's path entry as an entry of the root that absorbs it, at prefix ('/'-separated):
// the prefix comes first with its wildcard characters escaped, so it matches only itself.
func underPrefix(prefix, entry string) string {
	var b strings.Builder
	for _, c := range prefix {
		if strings.ContainsRune(`*?[\`, c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String() + "/" + entry
}
