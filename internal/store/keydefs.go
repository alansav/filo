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

// Reading and changing a key's definition (docs/design/tags.md, "Tag key definitions": filo tags, filo tags info,
// set, add and remove). A change never touches a tag: one that a value the files have now would not fit is refused.

// KeyFile is one file's values of a key.
type KeyFile struct {
	FileID int64
	// Path is the file's path, absolute: its current one, or, Missing, the last it had; "" if it never had one.
	Path    string
	Missing bool
	Values  []string // as spelled on the file, in folded order
}

// KeyFiles returns, by key, every file not deleted by filo that has a value of it, with its values, files by id; key
// "" is every key, without the files' paths, and any other key only that key, with them. A bare tag has no key.
func (s *Store) KeyFiles(ctx context.Context, key string) (map[string][]KeyFile, error) {
	return keyFiles(ctx, s.db, key)
}

func keyFiles(ctx context.Context, q querier, key string) (map[string][]KeyFile, error) {
	type row struct {
		key     string
		fileID  int64
		value   string
		root    sql.NullString
		path    sql.NullString
		missing bool
	}
	cond, args, paths := `t.key <> ''`, []any{}, `NULL, NULL, 0`
	if key != "" {
		// The current path first, then the last one a missing file had.
		last := `FROM paths p JOIN roots r ON r.id = p.root_id WHERE p.file_id = t.file_id
			ORDER BY p.valid_to_scan IS NULL DESC, p.valid_to_scan DESC, p.id DESC LIMIT 1`
		cond, args = `t.key = ?`, []any{key}
		paths = `(SELECT r.path ` + last + `), (SELECT p.path ` + last + `),
			NOT EXISTS (SELECT 1 FROM paths p WHERE p.file_id = t.file_id AND p.valid_to_scan IS NULL)`
	}
	rows, err := queryAll(ctx, q, func(rs *sql.Rows) (row, error) {
		var r row
		return r, rs.Scan(&r.key, &r.fileID, &r.value, &r.root, &r.path, &r.missing)
	}, `SELECT t.key, t.file_id, t.value, `+paths+` FROM tags t JOIN files f ON f.id = t.file_id
		WHERE f.deleted_utc IS NULL AND `+cond+` ORDER BY t.key, t.file_id, t.folded`, args...)
	if err != nil {
		return nil, fmt.Errorf("read tag values: %w", err)
	}
	out := map[string][]KeyFile{}
	for i, r := range rows {
		files := out[r.key]
		if i > 0 && rows[i-1].key == r.key && rows[i-1].fileID == r.fileID {
			files[len(files)-1].Values = append(files[len(files)-1].Values, r.value)
			continue
		}
		f := KeyFile{FileID: r.fileID, Values: []string{r.value}}
		if r.path.Valid {
			f.Path, f.Missing = absPath(r.root.String, r.path.String), r.missing
		}
		out[r.key] = append(files, f)
	}
	return out, nil
}

// Errors of a change to a key's definition.
var (
	// ErrNoKeyDefinition: the key has no definition in effect (no file has it, and none was set).
	ErrNoKeyDefinition = errors.New("no definition")
	// ErrKeyDeduced: the definition was deduced from the key's values, not set, so there is none to remove.
	ErrKeyDeduced = errors.New("deduced, not set")
	// ErrNotList: the key is not a list key, so it has no allowed values.
	ErrNotList = errors.New("not a list")
	// ErrNotAllowed: the value is not one of the list key's allowed values.
	ErrNotAllowed = errors.New("not an allowed value")
)

// KeyChange is what a change of a key's definition did, or why it was refused.
type KeyChange struct {
	Before *TagKey // the definition in effect before; nil: none
	After  *TagKey // the definition asked for; nil: removed
	// Unfit is the files whose values the change would not fit (or, removing a value or a definition, that have it):
	// when there are any, nothing changed.
	Unfit []KeyFile
	// Changed: the change was made; false when refused, or when the definition was set so already.
	Changed bool
}

// SetKeyType sets key's type, date, string or list (docs/design/tags.md, "Changing a definition"): date is refused
// while some value is not a date, string always fits, and list takes the values the key has now as its allowed
// values (a list key keeps its own). A key with no definition is defined ahead, once per file.
func (s *Store) SetKeyType(ctx context.Context, key string, typ tags.Type, now time.Time) (KeyChange, error) {
	if typ != tags.TypeDate && typ != tags.TypeString && typ != tags.TypeList {
		return KeyChange{}, fmt.Errorf("a key cannot be set to %q", typ)
	}
	return s.changeKey(ctx, key, now, func(c *KeyChange, files []KeyFile) error {
		next := defined(key, c.Before)
		if next.Type != typ {
			next.Allowed = nil
		}
		next.Type = typ
		switch typ {
		case tags.TypeDate:
			for _, f := range files {
				if slices.ContainsFunc(f.Values, func(v string) bool { return !tags.IsDate(v) }) {
					c.Unfit = append(c.Unfit, f)
				}
			}
		case tags.TypeList:
			if c.Before == nil || c.Before.Type != tags.TypeList {
				next.Allowed = valuesOf(files)
			}
		}
		c.After = &next
		return nil
	})
}

// SetKeySeveral sets whether a file may have several values of key: once is refused while some file has two. A key
// with no definition is defined ahead, a string.
func (s *Store) SetKeySeveral(ctx context.Context, key string, several bool, now time.Time) (KeyChange, error) {
	return s.changeKey(ctx, key, now, func(c *KeyChange, files []KeyFile) error {
		next := defined(key, c.Before)
		next.Several = several
		if !several {
			for _, f := range files {
				if len(f.Values) > 1 {
					c.Unfit = append(c.Unfit, f)
				}
			}
		}
		c.After = &next
		return nil
	})
}

// AddKeyValue adds an allowed value to a list key (ErrNotList otherwise), spelled as a file has it if one does, else
// as given; one allowed already, matched ignoring case, changes nothing.
func (s *Store) AddKeyValue(ctx context.Context, key, value string, now time.Time) (KeyChange, error) {
	return s.changeKey(ctx, key, now, func(c *KeyChange, files []KeyFile) error {
		if c.Before == nil || c.Before.Type != tags.TypeList {
			return ErrNotList
		}
		next := defined(key, c.Before)
		if !slices.ContainsFunc(next.Allowed, sameValue(value)) {
			spelled := value
			if i := slices.IndexFunc(valuesOf(files), sameValue(value)); i >= 0 {
				spelled = valuesOf(files)[i]
			}
			next.Allowed = sortedValues(append(slices.Clone(next.Allowed), spelled))
		}
		c.After = &next
		return nil
	})
}

// RemoveKeyValue removes an allowed value from a list key (ErrNotList otherwise; ErrNotAllowed if it is not one),
// refused while a file has it.
func (s *Store) RemoveKeyValue(ctx context.Context, key, value string, now time.Time) (KeyChange, error) {
	return s.changeKey(ctx, key, now, func(c *KeyChange, files []KeyFile) error {
		if c.Before == nil || c.Before.Type != tags.TypeList {
			return ErrNotList
		}
		if !slices.ContainsFunc(c.Before.Allowed, sameValue(value)) {
			return ErrNotAllowed
		}
		for _, f := range files {
			if slices.ContainsFunc(f.Values, sameValue(value)) {
				c.Unfit = append(c.Unfit, f)
			}
		}
		next := defined(key, c.Before)
		next.Allowed = slices.DeleteFunc(slices.Clone(next.Allowed), sameValue(value))
		c.After = &next
		return nil
	})
}

// RemoveKey removes a definition the person set, or one held from another device's journal (ErrNoKeyDefinition
// with none, ErrKeyDeduced for one deduced here, which goes with the key's last value), refused while files have the
// key.
func (s *Store) RemoveKey(ctx context.Context, key string, now time.Time) (KeyChange, error) {
	return s.changeKey(ctx, key, now, func(c *KeyChange, files []KeyFile) error {
		switch {
		case c.Before == nil:
			return ErrNoKeyDefinition
		case !c.Before.Set && !c.Before.Held:
			return ErrKeyDeduced
		}
		c.Unfit = files
		return nil
	})
}

// defined is the definition a change starts from: the one in effect, or a new string key, once per file; set by the
// person either way.
func defined(key string, cur *TagKey) TagKey {
	next := TagKey{Key: key, Definition: tags.Definition{Type: tags.TypeString}}
	if cur != nil {
		next = *cur
		next.Allowed = slices.Clone(cur.Allowed)
	}
	next.Set = true
	return next
}

// sameValue matches a value ignoring case.
func sameValue(v string) func(string) bool {
	f := tags.Fold(v)
	return func(o string) bool { return tags.Fold(o) == f }
}

// valuesOf is the files' values, each once (the first spelling found), in folded order.
func valuesOf(files []KeyFile) []string {
	var out []string
	for _, f := range files {
		for _, v := range f.Values {
			if !slices.ContainsFunc(out, sameValue(v)) {
				out = append(out, v)
			}
		}
	}
	return sortedValues(out)
}

func sortedValues(vs []string) []string {
	slices.SortStableFunc(vs, func(a, b string) int { return cmp.Compare(tags.Fold(a), tags.Fold(b)) })
	return vs
}

// changeKey reads key's definition in effect and its files, has f work out the change, and writes it unless f
// refused it (an error, or Unfit files) or it changes nothing.
func (s *Store) changeKey(ctx context.Context, key string, now time.Time,
	f func(c *KeyChange, files []KeyFile) error) (KeyChange, error) {
	var c KeyChange
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	keys, err := readTagKeys(ctx, tx)
	if err != nil {
		return c, err
	}
	if i := slices.IndexFunc(keys, func(k TagKey) bool { return k.Key == key }); i >= 0 {
		c.Before = &keys[i]
	}
	files, err := keyFiles(ctx, tx, key)
	if err != nil {
		return c, err
	}
	if err := f(&c, files[key]); err != nil {
		return c, err
	}
	if len(c.Unfit) > 0 || sameKey(c.Before, c.After) {
		return c, nil
	}
	if err := dropStaleKeys(ctx, tx, []string{key}); err != nil {
		return c, err
	}
	if err := writeKey(ctx, tx, key, c.After, now); err != nil {
		return c, err
	}
	c.Changed = true
	return c, s.commit(tx)
}

// sameKey reports whether two definitions are the same, set or deduced included.
func sameKey(a, b *TagKey) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Definition == b.Definition && a.Set == b.Set && slices.Equal(a.Allowed, b.Allowed)
}

// writeKey writes key's definition, set by the person now, keeping the allowed values it had that it still has; nil
// removes it.
func writeKey(ctx context.Context, tx execer, key string, k *TagKey, now time.Time) error {
	if k == nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tag_key_values WHERE key = ?`, key); err != nil {
			return fmt.Errorf("remove the allowed values of %s: %w", key, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tag_keys WHERE key = ?`, key); err != nil {
			return fmt.Errorf("remove the definition of %s: %w", key, err)
		}
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tag_keys (key, type, several, set_utc, changed_utc)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET type = excluded.type, several = excluded.several,
		set_utc = excluded.set_utc, held = 0, changed_utc = excluded.changed_utc`,
		key, k.Type, k.Several, utc(now), utc(now)); err != nil {
		return fmt.Errorf("define tag key %s: %w", key, err)
	}
	folded := make([]any, 0, len(k.Allowed)+1)
	folded = append(folded, key)
	marks := ""
	for i, v := range k.Allowed {
		folded = append(folded, tags.Fold(v))
		if i > 0 {
			marks += ", "
		}
		marks += "?"
	}
	drop := `DELETE FROM tag_key_values WHERE key = ?`
	if marks != "" {
		drop += ` AND folded NOT IN (` + marks + `)`
	}
	if _, err := tx.ExecContext(ctx, drop, folded...); err != nil {
		return fmt.Errorf("remove allowed values of %s: %w", key, err)
	}
	for _, v := range k.Allowed {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tag_key_values (key, value, folded, added_utc) VALUES (?, ?, ?, ?)
			ON CONFLICT (key, folded) DO NOTHING`, key, v, tags.Fold(v), utc(now)); err != nil {
			return fmt.Errorf("add an allowed value of %s: %w", key, err)
		}
	}
	return nil
}
