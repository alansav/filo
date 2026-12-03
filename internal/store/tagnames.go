package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/alansav/filo/internal/tags"
)

const tagByRename = "rename"

// TagCount is one tag and how many files have it.
type TagCount struct {
	Tag   tags.Tag
	Files int64
}

// TagSummary is every tag with its count of files (files not deleted by filo: present or missing), in the order
// filo tags lists them (bare first, then by key and folded value), with how many such files have a tag and how many
// present regular files have none.
type TagSummary struct {
	Tags     []TagCount
	Tagged   int64
	Untagged int64
}

// TagSummary reads the tags in use (docs/design/tags.md, "filo tags"). A tag only files deleted by filo have is
// not in use.
func (s *Store) TagSummary(ctx context.Context) (TagSummary, error) {
	var out TagSummary
	var err error
	out.Tags, err = queryAll(ctx, s.db, func(rows *sql.Rows) (TagCount, error) {
		var c TagCount
		return c, rows.Scan(&c.Tag.Key, &c.Tag.Value, &c.Files)
	}, `SELECT t.key, (SELECT s.value FROM tags s JOIN files sf ON sf.id = s.file_id
			WHERE s.key = t.key AND s.folded = t.folded AND sf.deleted_utc IS NULL ORDER BY s.rowid LIMIT 1),
			count(*)
		FROM tags t JOIN files f ON f.id = t.file_id WHERE f.deleted_utc IS NULL
		GROUP BY t.key, t.folded ORDER BY t.key, t.folded`)
	if err != nil {
		return out, fmt.Errorf("read tags: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(DISTINCT t.file_id) FROM tags t JOIN files f ON f.id = t.file_id
		WHERE f.deleted_utc IS NULL`).Scan(&out.Tagged); err != nil {
		return out, fmt.Errorf("count tagged files: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM files f
		WHERE f.kind = 'file' AND f.deleted_utc IS NULL
		  AND EXISTS (SELECT 1 FROM paths p WHERE p.file_id = f.id AND p.valid_to_scan IS NULL)
		  AND NOT EXISTS (SELECT 1 FROM tags t WHERE t.file_id = f.id)`).Scan(&out.Untagged); err != nil {
		return out, fmt.Errorf("count untagged files: %w", err)
	}
	return out, nil
}

// renameMisfits checks the tags each file would have after a rename (its old tags, by file, each becoming its
// target, by the old tag's folded value) against their keys' definitions.
func renameMisfits(ctx context.Context, tx querier, old map[int64][]tags.Tag, target map[string]tags.Tag,
	defs map[string]tags.Key) ([]Misfit, error) {
	ids := slices.Sorted(maps.Keys(old))
	var bad misfits
	for _, id := range ids {
		had, err := fileTagsIn(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		will := slices.DeleteFunc(slices.Clone(had), func(t tags.Tag) bool { return slices.Contains(old[id], t) })
		for _, o := range old[id] {
			if nt := target[o.Folded()]; !slices.ContainsFunc(will, nt.Same) {
				will = append(will, nt)
			}
		}
		bad.add(id, tags.Check(had, will, defs))
	}
	return bad.withPaths(ctx, tx)
}

// ErrNoSuchTag means no file (not deleted by filo) has the tag, or no tag has the key.
var ErrNoSuchTag = errors.New("no file has the tag")

// Renamed is what RenameTag did: how many files that had the old tag it changed, how many of them had the new tag
// already (the two merged into one), and how many other files had the new tag in another spelling, now respelled.
// confirm, if not nil, is asked with what the rename would do before it is made; false leaves everything as it was.
type Renamed struct {
	Files     int
	Merged    int
	Respelled int
	// Existing is how many files had the new tag before (the new key, for a key): more than none, the rename merges
	// two tags that cannot be told apart again. A rename that changes only the spelling counts none.
	Existing int
	// Applied: the rename was made; false when confirm declined it, or nothing needed changing.
	Applied bool
	// Misfits: why the rename would break the new tag's key definition; when there are any, nothing was changed and
	// confirm was not asked.
	Misfits []Misfit
}

// RenameTag renames a tag across every file not deleted by filo that has it (docs/design/tags.md, "filo tags
// rename"): old, matched ignoring case, becomes to, spelled as typed, which every file with to then has (a rename
// that changes only the case respells it; a file that had to in another spelling is respelled, and counted apart).
// With old.AnyValue, every tag with old's key gets to's key instead, each value kept (spelled as the new key's tag is
// already, if it is). A file with both keeps one. Rows of files deleted by filo stay as they are. ErrNoSuchTag if no
// file has old. A rename that would give a file a value not fitting the new key's definition, or a second value of a
// once key, is refused (res.Misfits); a key renamed to a key with no definition takes the old one with it, so is
// not checked.
func (s *Store) RenameTag(ctx context.Context, old, to tags.Search, now time.Time,
	confirm func(Renamed) (bool, error)) (Renamed, error) {
	var res Renamed
	if old.AnyValue != to.AnyValue {
		return res, errors.New("give both as key: to rename a key, or both as tags")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	type row struct {
		fileID int64
		t      tags.Tag
	}
	cond, args := ` AND t.folded = ?`, []any{old.Key, tags.Fold(old.Value)}
	if old.AnyValue {
		cond, args = "", args[:1]
	}
	rows, err := queryAll(ctx, tx, func(rs *sql.Rows) (row, error) {
		var r row
		return r, rs.Scan(&r.fileID, &r.t.Key, &r.t.Value)
	}, `SELECT t.file_id, t.key, t.value FROM tags t JOIN files f ON f.id = t.file_id
		WHERE f.deleted_utc IS NULL AND t.key = ?`+cond+` ORDER BY t.key, t.folded, t.file_id`, args...)
	if err != nil {
		return res, fmt.Errorf("read tag: %w", err)
	}
	if len(rows) == 0 {
		return res, ErrNoSuchTag
	}
	// The files that have the new tag already, before anything changes: those a merge joins to the old tag's.
	existing := `SELECT COUNT(DISTINCT t.file_id) FROM tags t JOIN files f ON f.id = t.file_id
		WHERE f.deleted_utc IS NULL AND t.key = ? AND t.folded = ?`
	eargs := []any{to.Key, tags.Fold(to.Value)}
	sameTag := old.Key == to.Key && tags.Fold(old.Value) == tags.Fold(to.Value)
	if to.AnyValue {
		existing = `SELECT COUNT(DISTINCT t.file_id) FROM tags t JOIN files f ON f.id = t.file_id
			WHERE f.deleted_utc IS NULL AND t.key = ?`
		eargs = eargs[:1]
		sameTag = old.Key == to.Key
	}
	if !sameTag {
		if err := tx.QueryRowContext(ctx, existing, eargs...).Scan(&res.Existing); err != nil {
			return res, fmt.Errorf("read tag: %w", err)
		}
	}
	defs, err := keyDefs(ctx, tx) // before the old key's definition moves to a new key
	if err != nil {
		return res, err
	}
	var keys []string
	for _, k := range []string{old.Key, to.Key} {
		if k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if err := dropStaleKeys(ctx, tx, keys); err != nil {
		return res, err
	}
	if to.AnyValue && to.Key != old.Key {
		if err := moveKeyDefinition(ctx, tx, old.Key, to.Key, now); err != nil {
			return res, err
		}
	}
	// The new tag for each old one, spelled once.
	target := map[string]tags.Tag{} // by the old tag's folded value
	for _, r := range rows {
		if _, ok := target[r.t.Folded()]; ok {
			continue
		}
		if !old.AnyValue {
			target[r.t.Folded()] = tags.Tag{Key: to.Key, Value: to.Value}
			continue
		}
		t, err := spelling(ctx, tx, tags.Tag{Key: to.Key, Value: r.t.Value})
		if err != nil {
			return res, err
		}
		target[r.t.Folded()] = t
	}
	byFile := map[int64][]tags.Tag{}
	for _, r := range rows {
		byFile[r.fileID] = append(byFile[r.fileID], r.t)
	}
	if res.Misfits, err = renameMisfits(ctx, tx, byFile, target, defs); err != nil || len(res.Misfits) > 0 {
		return res, err
	}
	changed := map[int64]bool{}
	merged := map[int64]bool{}
	for _, r := range rows {
		nt := target[r.t.Folded()]
		if nt == r.t {
			continue // the same tag, spelled the same: nothing to do
		}
		if _, err := removeTags(ctx, tx, r.fileID, tags.Search{Key: r.t.Key, Value: r.t.Value}, tagByRename,
			now); err != nil {
			return res, err
		}
		added, err := addTag(ctx, tx, r.fileID, nt, tagByRename, now)
		if err != nil {
			return res, err
		}
		changed[r.fileID] = true
		if !added {
			merged[r.fileID] = true
		}
	}
	// Respell each new tag where it is spelled otherwise, so it has one spelling (a file that had it already, merged
	// or not, or two spellings stored before): to as typed, or for a key, the spelling the new key's tag had.
	respelled := map[int64]bool{}
	for _, nt := range target {
		others, err := queryAll(ctx, tx, func(rs *sql.Rows) (row, error) {
			var r row
			return r, rs.Scan(&r.fileID, &r.t.Key, &r.t.Value)
		}, `SELECT t.file_id, t.key, t.value FROM tags t JOIN files f ON f.id = t.file_id
			WHERE f.deleted_utc IS NULL AND t.key = ? AND t.folded = ? AND t.value <> ?`, nt.Key, nt.Folded(), nt.Value)
		if err != nil {
			return res, fmt.Errorf("read tag: %w", err)
		}
		for _, r := range others {
			if _, err := removeTags(ctx, tx, r.fileID, tags.Search{Key: r.t.Key, Value: r.t.Value}, tagByRename,
				now); err != nil {
				return res, err
			}
			if _, err := addTag(ctx, tx, r.fileID, nt, tagByRename, now); err != nil {
				return res, err
			}
			if !changed[r.fileID] {
				respelled[r.fileID] = true
			}
		}
	}
	res.Files, res.Merged, res.Respelled = len(changed), len(merged), len(respelled)
	if res.Files+res.Respelled == 0 {
		return res, nil
	}
	if err := settleKeys(ctx, tx, keys, now); err != nil {
		return res, err
	}
	if confirm != nil {
		ok, err := confirm(res)
		if err != nil || !ok {
			return res, err
		}
	}
	if err := s.commit(tx); err != nil {
		return res, fmt.Errorf("commit rename: %w", err)
	}
	res.Applied = true
	return res, nil
}
