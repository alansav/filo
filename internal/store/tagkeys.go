package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
	Held    bool     // deduced on another device, taken in from its journal: kept with no file here
	Allowed []string // a list key's allowed values, as spelled, in folded order
}

// liveKey is the condition on tag_keys k that it is a definition in effect: set, held (taken in from another
// device's journal), or deduced from values some file not deleted by filo has.
const liveKey = `(k.set_utc IS NOT NULL OR k.held = 1 OR EXISTS (SELECT 1 FROM tags t JOIN files f ON f.id = t.file_id
	WHERE t.key = k.key AND f.deleted_utc IS NULL))`

// TagKeys returns the definitions in effect, by key.
func (s *Store) TagKeys(ctx context.Context) ([]TagKey, error) {
	return readTagKeys(ctx, s.db)
}

func readTagKeys(ctx context.Context, q querier) ([]TagKey, error) {
	keys, err := queryAll(ctx, q, func(rows *sql.Rows) (TagKey, error) {
		var k TagKey
		return k, rows.Scan(&k.Key, &k.Type, &k.Several, &k.Set, &k.Held)
	}, `SELECT k.key, k.type, k.several, k.set_utc IS NOT NULL, k.held = 1 AND k.set_utc IS NULL FROM tag_keys k WHERE `+liveKey+` ORDER BY k.key`)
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

// keyDefs is the definitions in effect, by key, for checking values (tags.Check).
func keyDefs(ctx context.Context, q querier) (map[string]tags.Key, error) {
	keys, err := readTagKeys(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make(map[string]tags.Key, len(keys))
	for _, k := range keys {
		out[k.Key] = tags.Key{Definition: k.Definition, Allowed: k.Allowed}
	}
	return out, nil
}

// Misfit is why a command would break a key's definition (docs/design/tags.md, "Tag key definitions": refused where
// typed): about one file, a once key given a second value; or, FileID 0, about a value, whatever file it is given.
type Misfit struct {
	FileID int64
	Path   string // the file's, absolute; "" for a value, or a file with no current path (missing)
	Why    string
}

// misfits gathers the Misfits of a command's files, each value's once.
type misfits []Misfit

func (m *misfits) add(fileID int64, ms []tags.Misfit) {
	for _, x := range ms {
		f := Misfit{FileID: fileID, Why: x.Why}
		if !x.Once {
			f.FileID = 0
		}
		if !slices.Contains(*m, f) {
			*m = append(*m, f)
		}
	}
}

// withPaths gives each file's misfit the file's current path.
func (m misfits) withPaths(ctx context.Context, q querier) ([]Misfit, error) {
	for i := range m {
		if m[i].FileID == 0 {
			continue
		}
		var root, rel string
		switch err := q.QueryRowContext(ctx, `SELECT r.path, p.path FROM paths p JOIN roots r ON r.id = p.root_id
			WHERE p.file_id = ? AND p.valid_to_scan IS NULL`, m[i].FileID).Scan(&root, &rel); {
		case err == nil:
			m[i].Path = absPath(root, rel)
		case !errors.Is(err, sql.ErrNoRows):
			return nil, fmt.Errorf("read file %d: %w", m[i].FileID, err)
		}
	}
	return m, nil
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

// keysOf is the keys of ts, each once, bare tags left out.
func keysOf(ts ...[]tags.Tag) []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range ts {
		for _, t := range list {
			if t.Key != "" && !seen[t.Key] {
				seen[t.Key] = true
				out = append(out, t.Key)
			}
		}
	}
	return out
}

// dropStaleKeys removes the deduced definitions among keys that no file not deleted by filo has any more (its last
// value removed, or its files disposed or forgotten since): a key comes and goes with its tags, so one that comes
// back is deduced afresh from its new values. A transaction that adds tags calls it first, for their keys.
func dropStaleKeys(ctx context.Context, tx execer, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	return inBatches(keys, func(in string, args []any) error {
		stale := `SELECT k.key FROM tag_keys k WHERE k.key IN (` + in + `) AND k.set_utc IS NULL AND NOT ` + liveKey
		if _, err := tx.ExecContext(ctx, `DELETE FROM tag_key_values WHERE key IN (`+stale+`)`, args...); err != nil {
			return fmt.Errorf("drop tag key values: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tag_keys WHERE key IN (`+stale+`)`, args...); err != nil {
			return fmt.Errorf("drop tag keys: %w", err)
		}
		return nil
	})
}

// settleKeys ends a transaction that added or removed tags of keys: a deduced definition whose key went with its
// last value is dropped, and a key with none (new) gets one deduced from all its values, a mix of dates and other
// values making a string (docs/design/tags.md, "Tag key definitions": a new key's first values decide).
func settleKeys(ctx context.Context, tx execer, keys []string, now time.Time) error {
	if len(keys) == 0 {
		return nil
	}
	if err := dropStaleKeys(ctx, tx, keys); err != nil {
		return err
	}
	return deduceKeys(ctx, tx, keys, tags.TypeString, now)
}

// moveKeyDefinition gives key to the definition of key from, allowed values and all, when to has none in effect
// (docs/design/tags.md, "filo tags rename": a key renamed to a key no file has takes its definition with it). The
// caller has dropped to's stale row. A key with a definition of its own keeps it.
func moveKeyDefinition(ctx context.Context, tx execer, from, to string, now time.Time) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM tag_keys WHERE key = ?`, to).Scan(&n); err != nil {
		return fmt.Errorf("read tag key %s: %w", to, err)
	}
	if n > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tag_keys (key, type, several, set_utc, held, changed_utc)
		SELECT ?, type, several, set_utc, held, ? FROM tag_keys WHERE key = ?`, to, utc(now), from); err != nil {
		return fmt.Errorf("move the definition of %s to %s: %w", from, to, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tag_key_values SET key = ? WHERE key = ?`, to, from); err != nil {
		return fmt.Errorf("move the allowed values of %s to %s: %w", from, to, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tag_keys WHERE key = ?`, from); err != nil {
		return fmt.Errorf("move the definition of %s to %s: %w", from, to, err)
	}
	return nil
}

// KeysIn is the keys of ts and of defs (a definition set on a key no file has), each once, in order.
func KeysIn(ts []TagCount, defs []TagKey) []string {
	var keys []string
	for _, c := range ts {
		if c.Tag.Key != "" && !slices.Contains(keys, c.Tag.Key) {
			keys = append(keys, c.Tag.Key)
		}
	}
	for _, d := range defs {
		if !slices.Contains(keys, d.Key) {
			keys = append(keys, d.Key)
		}
	}
	slices.Sort(keys)
	return keys
}

// UnfitCount is how many problems the files' values of d's key have with d: each value that does not fit its type,
// and each file with two values of a once key.
func (d TagKey) UnfitCount(files []KeyFile) int {
	k := tags.Key{Definition: d.Definition, Allowed: d.Allowed}
	n := 0
	for _, f := range files {
		n += len(k.Unfit(d.Key, f.Values))
	}
	return n
}

// ListValues is a list key's values: those files have, and its allowed values no file has (none), in folded order.
func (d TagKey) ListValues(values []TagCount) []TagCount {
	out := slices.Clone(values)
	for _, a := range d.Allowed {
		if !slices.ContainsFunc(values, func(c TagCount) bool { return tags.Fold(c.Tag.Value) == tags.Fold(a) }) {
			out = append(out, TagCount{Tag: tags.Tag{Key: d.Key, Value: a}})
		}
	}
	slices.SortStableFunc(out, func(a, b TagCount) int { return cmp.Compare(a.Tag.Folded(), b.Tag.Folded()) })
	return out
}
