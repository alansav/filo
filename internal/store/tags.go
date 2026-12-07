package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/alansav/filo/internal/tags"
)

// Commands that change tags, as tag_changes records them.
const (
	tagByTag   = "tag"
	tagByUntag = "untag"
	tagByScan  = "scan" // a new file took its copies' tags
	// tagByDuplicates: a copy kept took the tags of a copy filo duplicates apply deleted.
	tagByDuplicates = "duplicates apply"
)

// EventCopyTags is a scan's note that a new file took the tags of copies whose tags differed (docs/design/tags.md,
// "A copy keeps the tags"), or a delete run's that a copy kept took the tags of a copy deleted
// (docs/design/duplicates.md, "Tags of a deleted copy"): its detail names the tags it took.
const EventCopyTags = "copy_tags"

// FileTags returns the tags of each of the given files that has any, in the order filo tags lists them: bare tags
// first, then by key and by folded value.
func (s *Store) FileTags(ctx context.Context, ids []int64) (map[int64][]tags.Tag, error) {
	out := map[int64][]tags.Tag{}
	err := inBatches(ids, func(in string, args []any) error {
		rows, err := s.db.QueryContext(ctx, `SELECT file_id, key, value FROM tags WHERE file_id IN (`+in+`)
			ORDER BY file_id, key, folded`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var t tags.Tag
			if err := rows.Scan(&id, &t.Key, &t.Value); err != nil {
				return err
			}
			out[id] = append(out[id], t)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("read tags: %w", err)
	}
	return out, nil
}

// Copy is a file present with a content: one of its current paths, and its tags.
type Copy struct {
	FileID   int64
	RootID   int64
	RootPath string
	Path     string // relative to the root; the first current path, should it have several (hard links)
	Tags     []tags.Tag
}

// AbsPath is the copy's absolute path.
func (c Copy) AbsPath() string { return absPath(c.RootPath, c.Path) }

// Copies returns, for each of the given hashes, the regular files with that content that are present (in any root),
// not empty and not deleted by filo, each once with its tags: the copies a new file with that content takes its tags
// from (docs/design/tags.md, "A copy keeps the tags"). Files with no tag are among them.
func (s *Store) Copies(ctx context.Context, hashes []string) (map[string][]Copy, error) {
	var all []Copy
	var hashOf []string
	err := inBatches(hashes, func(in string, args []any) error {
		rows, err := s.db.QueryContext(ctx, `
			SELECT f.id, f.hash, p.root_id, r.path, min(p.path) FROM files f
			JOIN paths p ON p.file_id = f.id AND p.valid_to_scan IS NULL JOIN roots r ON r.id = p.root_id
			WHERE f.hash IN (`+in+`) AND f.kind = 'file' AND f.size > 0 AND f.deleted_utc IS NULL
			GROUP BY f.id ORDER BY f.id`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Copy
			var h string
			if err := rows.Scan(&c.FileID, &h, &c.RootID, &c.RootPath, &c.Path); err != nil {
				return err
			}
			all, hashOf = append(all, c), append(hashOf, h)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("find copies: %w", err)
	}
	ids := make([]int64, len(all))
	for i, c := range all {
		ids[i] = c.FileID
	}
	ts, err := s.FileTags(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[string][]Copy{}
	for i, c := range all {
		c.Tags = ts[c.FileID]
		out[hashOf[i]] = append(out[hashOf[i]], c)
	}
	return out, nil
}

// Respelled is a tag typed in another case than the one it has already: the tag is given its first spelling.
type Respelled struct {
	Typed, Spelled tags.Tag
}

// TagResult is what TagFiles or UntagFiles did.
type TagResult struct {
	Changed   map[int64]bool // the files that gained or lost a tag
	Respelled []Respelled    // tags given the spelling they have already, not the one typed (TagFiles only)
	// Misfits: why the tags would break their keys' definitions; when there are any, nothing was changed (TagFiles
	// only).
	Misfits []Misfit
}

// TagFiles gives each file every tag in add that it lacks, all in one transaction, each with the spelling the tag has
// already on a file not deleted by filo, or the one typed if it is new (docs/design/tags.md, "Spelling"). A tag the
// file has already, in any case, is left alone; a tag given twice is one. Every file's tags are checked against their
// keys' definitions first (tags.Check): if any would not fit, nothing is changed and res.Misfits says why. The files
// are files filo has not deleted; the caller checks.
func (s *Store) TagFiles(ctx context.Context, ids []int64, add []tags.Tag, now time.Time) (TagResult, error) {
	return s.TagNewFiles(ctx, ids, nil, add, now)
}

// TagNewFiles is TagFiles for files some of which (fresh) the command has just registered: their tags all came from
// their copies, untyped, so they are not checked (CheckTags checked what was typed for them before they were
// registered), and a once key their copies gave a value already may get a second one, kept and reported as any
// untyped arrival (docs/design/tags.md, "Tag key definitions").
func (s *Store) TagNewFiles(ctx context.Context, ids []int64, fresh map[int64]bool, add []tags.Tag,
	now time.Time) (TagResult, error) {
	res := TagResult{Changed: map[int64]bool{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if err := checkNotDeleted(ctx, tx, ids); err != nil {
		return res, err
	}
	spelled, err := spellTags(ctx, tx, add, &res)
	if err != nil {
		return res, err
	}
	var check []int64
	for _, id := range ids {
		if !fresh[id] {
			check = append(check, id)
		}
	}
	if res.Misfits, err = checkTags(ctx, tx, check, spelled); err != nil || len(res.Misfits) > 0 {
		return res, err
	}
	keys := keysOf(spelled)
	if err := dropStaleKeys(ctx, tx, keys); err != nil {
		return res, err
	}
	for _, id := range ids {
		for _, t := range spelled {
			added, err := addTag(ctx, tx, id, t, tagByTag, now)
			if err != nil {
				return res, err
			}
			if added {
				res.Changed[id] = true
			}
		}
	}
	if len(res.Changed) == 0 {
		return res, nil // nothing written: no snapshot
	}
	if err := settleKeys(ctx, tx, keys, now); err != nil {
		return res, err
	}
	if err := s.commit(tx); err != nil {
		return res, fmt.Errorf("commit tags: %w", err)
	}
	return res, nil
}

// CheckTags returns why giving each file the tags in add would break their keys' definitions, as TagFiles checks
// them, changing nothing. An id of 0 is a file not in the register yet: it has no tags, so only what was typed is
// checked (filo tag checks before it registers a file, docs/design/tags.md, "Tag key definitions").
func (s *Store) CheckTags(ctx context.Context, ids []int64, add []tags.Tag) ([]Misfit, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	spelled, err := spellTags(ctx, tx, add, &TagResult{})
	if err != nil {
		return nil, err
	}
	return checkTags(ctx, tx, ids, spelled)
}

// spellTags gives each tag in add the spelling it has already, one tag given twice once, and adds to res each tag
// typed in another spelling.
func spellTags(ctx context.Context, tx *sql.Tx, add []tags.Tag, res *TagResult) ([]tags.Tag, error) {
	var spelled []tags.Tag
	for _, t := range add {
		if i := slices.IndexFunc(spelled, t.Same); i >= 0 {
			if spelled[i].Value != t.Value { // typed twice, in two spellings: the first is kept
				res.Respelled = append(res.Respelled, Respelled{Typed: t, Spelled: spelled[i]})
			}
			continue
		}
		sp, err := spelling(ctx, tx, t)
		if err != nil {
			return nil, err
		}
		if sp.Value != t.Value {
			res.Respelled = append(res.Respelled, Respelled{Typed: t, Spelled: sp})
		}
		spelled = append(spelled, sp)
	}
	return spelled, nil
}

// checkTags returns why each file (0: one not registered yet, with no tags) given spelled would break its keys'
// definitions (tags.Check), with each file's path.
func checkTags(ctx context.Context, tx *sql.Tx, ids []int64, spelled []tags.Tag) ([]Misfit, error) {
	defs, err := keyDefs(ctx, tx)
	if err != nil {
		return nil, err
	}
	var bad misfits
	for _, id := range ids {
		var had []tags.Tag
		if id != 0 {
			if had, err = fileTagsIn(ctx, tx, id); err != nil {
				return nil, err
			}
		}
		will := slices.Clone(had)
		for _, t := range spelled {
			if !slices.ContainsFunc(will, t.Same) {
				will = append(will, t)
			}
		}
		bad.add(id, tags.Check(had, will, defs))
	}
	if len(bad) == 0 {
		return nil, nil
	}
	return bad.withPaths(ctx, tx)
}

// UntagFiles removes from each file every tag that one of remove names: a tag in any case, or every value of a key
// (AnyValue). Wildcards are not taken: the caller reads removals with tags.ParseRemoval.
func (s *Store) UntagFiles(ctx context.Context, ids []int64, remove []tags.Search, now time.Time) (TagResult, error) {
	res := TagResult{Changed: map[int64]bool{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if err := checkNotDeleted(ctx, tx, ids); err != nil {
		return res, err
	}
	for _, id := range ids {
		for _, q := range remove {
			n, err := removeTags(ctx, tx, id, q, tagByUntag, now)
			if err != nil {
				return res, err
			}
			if n > 0 {
				res.Changed[id] = true
			}
		}
	}
	if len(res.Changed) == 0 {
		return res, nil
	}
	var keys []string
	for _, q := range remove {
		if q.Key != "" {
			keys = append(keys, q.Key)
		}
	}
	if err := settleKeys(ctx, tx, keys, now); err != nil {
		return res, err
	}
	if err := s.commit(tx); err != nil {
		return res, fmt.Errorf("commit tags: %w", err)
	}
	return res, nil
}

// spelling is t with the spelling its tag has already on a file filo has not deleted, or t as it is if no such file
// has it. Should two spellings be stored (a tag added while its only other file was deleted), the earliest wins.
func spelling(ctx context.Context, q querier, t tags.Tag) (tags.Tag, error) {
	var value string
	err := q.QueryRowContext(ctx, `SELECT t.value FROM tags t JOIN files f ON f.id = t.file_id
		WHERE t.key = ? AND t.folded = ? AND f.deleted_utc IS NULL ORDER BY t.rowid LIMIT 1`, t.Key, t.Folded()).
		Scan(&value)
	switch {
	case err == sql.ErrNoRows:
		return t, nil
	case err != nil:
		return t, fmt.Errorf("read tag %s: %w", t, err)
	}
	return tags.Tag{Key: t.Key, Value: value}, nil
}

// addTag gives a file a tag, spelled as t is, unless it has it already in any case, and records the change. It
// reports whether the tag was added.
func addTag(ctx context.Context, tx execer, fileID int64, t tags.Tag, command string, now time.Time) (bool, error) {
	r, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tags (file_id, key, value, folded, added_utc)
		VALUES (?, ?, ?, ?, ?)`, fileID, t.Key, t.Value, t.Folded(), utc(now))
	if err != nil {
		return false, fmt.Errorf("tag file %d with %s: %w", fileID, t, err)
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	return true, recordTagChange(ctx, tx, "add", fileID, t, command, now)
}

// removeTags removes from a file the tags q names (q.Value matched ignoring case, never as a pattern) and records
// each change. It returns how many it removed.
func removeTags(ctx context.Context, tx execer, fileID int64, q tags.Search, command string, now time.Time) (int,
	error) {
	cond, args := ` AND folded = ?`, []any{fileID, q.Key, tags.Fold(q.Value)}
	if q.AnyValue {
		cond, args = "", args[:2]
	}
	gone, err := queryAll(ctx, tx, func(rows *sql.Rows) (tags.Tag, error) {
		var t tags.Tag
		return t, rows.Scan(&t.Key, &t.Value)
	}, `DELETE FROM tags WHERE file_id = ? AND key = ?`+cond+` RETURNING key, value`, args...)
	if err != nil {
		return 0, fmt.Errorf("untag file %d: %w", fileID, err)
	}
	for _, t := range gone {
		if err := recordTagChange(ctx, tx, "remove", fileID, t, command, now); err != nil {
			return 0, err
		}
	}
	return len(gone), nil
}

// recordTagChange adds a row to the tags' history.
func recordTagChange(ctx context.Context, tx execer, kind string, fileID int64, t tags.Tag, command string,
	now time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO tag_changes (kind, file_id, key, value, command, changed_utc)
		VALUES (?, ?, ?, ?, ?, ?)`, kind, fileID, t.Key, t.Value, command, utc(now)); err != nil {
		return fmt.Errorf("record tag change: %w", err)
	}
	return nil
}

// checkNotDeleted refuses ids that name no file, or a file filo deleted, whose tags no listing shows.
func checkNotDeleted(ctx context.Context, tx *sql.Tx, ids []int64) error {
	return inBatches(ids, func(in string, args []any) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE id IN (`+in+`) AND deleted_utc IS NULL`,
			args...).Scan(&n); err != nil {
			return fmt.Errorf("check files: %w", err)
		}
		if n != len(uniq(args)) {
			return fmt.Errorf("tag files: a file is not in the register or was deleted by filo")
		}
		return nil
	})
}

// uniq is args with each value once.
func uniq(args []any) map[any]bool {
	m := make(map[any]bool, len(args))
	for _, a := range args {
		m[a] = true
	}
	return m
}

// JournalTag gives a file a tag, or removes it, as another device decided: recorded with command CommandJournal, so
// it is never written to this device's journal again. A file deleted by Filo is left alone. It reports whether the
// file changed.
func (s *Store) JournalTag(ctx context.Context, fileID int64, t tags.Tag, add bool, now time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var deleted sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT deleted_utc FROM files WHERE id = ?`, fileID).Scan(&deleted); err != nil {
		return false, err
	}
	if deleted.Valid {
		return false, nil
	}
	changed := false
	keys := keysOf([]tags.Tag{t})
	if add {
		if err := dropStaleKeys(ctx, tx, keys); err != nil {
			return false, err
		}
		sp, err := spelling(ctx, tx, t)
		if err != nil {
			return false, err
		}
		if changed, err = addTag(ctx, tx, fileID, sp, CommandJournal, now); err != nil {
			return false, err
		}
	} else {
		n, err := removeTags(ctx, tx, fileID, tags.Search{Key: t.Key, Value: t.Value}, CommandJournal, now)
		if err != nil {
			return false, err
		}
		changed = n > 0
	}
	if !changed {
		return false, nil
	}
	if err := settleKeys(ctx, tx, keys, now); err != nil {
		return false, err
	}
	return true, s.commit(tx)
}
