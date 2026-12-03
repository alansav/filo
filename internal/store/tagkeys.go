package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/alansav/filo/internal/tags"
)

// Tag key definitions (docs/design/tags.md, "Tag key definitions"): each key has a definition, deduced from its
// values or set by the person. A deduced one goes with the key's last value on a file not deleted by filo; until a
// write removes its row, such a row is read as no definition.

// TagKey is a key's definition as the register keeps it.
type TagKey struct {
	Key string
	tags.Definition
	Set     bool     // the person set it (kept with no file); false: deduced from the values
	Allowed []string // a list key's allowed values, as spelled, in folded order
}

// liveKey is the condition on tag_keys k that it is a definition in effect: set, or deduced from values some file
// not deleted by filo has.
const liveKey = `(k.set_utc IS NOT NULL OR EXISTS (SELECT 1 FROM tags t JOIN files f ON f.id = t.file_id
	WHERE t.key = k.key AND f.deleted_utc IS NULL))`

// TagKeys returns the definitions in effect, by key.
func (s *Store) TagKeys(ctx context.Context) ([]TagKey, error) {
	return readTagKeys(ctx, s.db)
}

func readTagKeys(ctx context.Context, q querier) ([]TagKey, error) {
	keys, err := queryAll(ctx, q, func(rows *sql.Rows) (TagKey, error) {
		var k TagKey
		return k, rows.Scan(&k.Key, &k.Type, &k.Several, &k.Set)
	}, `SELECT k.key, k.type, k.several, k.set_utc IS NOT NULL FROM tag_keys k WHERE `+liveKey+` ORDER BY k.key`)
	if err != nil {
		return nil, fmt.Errorf("read tag keys: %w", err)
	}
	allowed, err := queryAll(ctx, q, func(rows *sql.Rows) ([2]string, error) {
		var kv [2]string
		return kv, rows.Scan(&kv[0], &kv[1])
	}, `SELECT key, value FROM tag_key_values ORDER BY key, folded`)
	if err != nil {
		return nil, fmt.Errorf("read allowed values: %w", err)
	}
	at := map[string]int{}
	for i, k := range keys {
		at[k.Key] = i
	}
	for _, kv := range allowed {
		if i, ok := at[kv[0]]; ok {
			keys[i].Allowed = append(keys[i].Allowed, kv[1])
		}
	}
	return keys, nil
}

// deduceKeys gives each key with no definition row that some file not deleted by filo has a definition deduced from
// all its values (tags.Deduce; mixed is the type a mix of dates and other values makes). keys limits it to those
// keys; nil is every key.
func deduceKeys(ctx context.Context, tx execer, keys []string, mixed tags.Type, now time.Time) error {
	type row struct {
		key    string
		fileID int64
		value  string
	}
	var rows []row
	read := func(cond string, args []any) error {
		rs, err := queryAll(ctx, tx, func(r *sql.Rows) (row, error) {
			var v row
			return v, r.Scan(&v.key, &v.fileID, &v.value)
		}, `SELECT t.key, t.file_id, t.value FROM tags t JOIN files f ON f.id = t.file_id
			WHERE f.deleted_utc IS NULL AND t.key <> ''`+cond+`
			AND NOT EXISTS (SELECT 1 FROM tag_keys k WHERE k.key = t.key) ORDER BY t.key, t.file_id, t.folded`, args...)
		rows = append(rows, rs...)
		return err
	}
	var err error
	if keys == nil {
		err = read("", nil)
	} else {
		err = inBatches(keys, func(in string, args []any) error { return read(` AND t.key IN (`+in+`)`, args) })
	}
	if err != nil {
		return fmt.Errorf("read tag values: %w", err)
	}
	for i := 0; i < len(rows); {
		key := rows[i].key
		var files [][]string
		for ; i < len(rows) && rows[i].key == key; i++ {
			if i > 0 && rows[i-1].key == key && rows[i-1].fileID == rows[i].fileID {
				files[len(files)-1] = append(files[len(files)-1], rows[i].value)
			} else {
				files = append(files, []string{rows[i].value})
			}
		}
		d := tags.Deduce(files, mixed)
		if _, err := tx.ExecContext(ctx, `INSERT INTO tag_keys (key, type, several, changed_utc) VALUES (?, ?, ?, ?)`,
			key, d.Type, d.Several, utc(now)); err != nil {
			return fmt.Errorf("define tag key %s: %w", key, err)
		}
	}
	return nil
}
