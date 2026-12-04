package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/alansav/filo/internal/tags"
)

// Applying a key's definition as another device decided it (docs/design/sharing.md, tag key definitions). From the
// journal, a change of definition never touches a tag, and is never refused: the values here that no longer fit
// are kept, and reported by filo tags. Each part is its own setting: the type (and whether set), once or several,
// and each allowed value.

// JournalKeyType gives key type typ, set by the person (kept with no file) or deduced. A deduced definition taken in
// while no file here has the key is held: kept until the journal removes it. A list key's allowed values are left
// as they are (each is a setting of its own). It reports whether the register changed.
func (s *Store) JournalKeyType(ctx context.Context, key string, typ tags.Type, set bool, now time.Time) (bool,
	error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var has bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tags t JOIN files f ON f.id = t.file_id
		WHERE t.key = ? AND f.deleted_utc IS NULL)`, key).Scan(&has); err != nil {
		return false, fmt.Errorf("read tag key %s: %w", key, err)
	}
	if err := dropStaleKeys(ctx, tx, []string{key}); err != nil {
		return false, err
	}
	var setUTC any
	if set {
		setUTC = utc(now)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO tag_keys (key, type, several, set_utc, held, changed_utc)
		VALUES (?, ?, 0, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET type = excluded.type,
		set_utc = CASE WHEN excluded.set_utc IS NULL THEN NULL ELSE coalesce(set_utc, excluded.set_utc) END,
		held = CASE WHEN ? THEN held ELSE excluded.held END, changed_utc = excluded.changed_utc
		WHERE type != excluded.type OR (set_utc IS NULL) != (excluded.set_utc IS NULL)`,
		key, typ, setUTC, !set && !has, utc(now), has)
	if err != nil {
		return false, fmt.Errorf("define tag key %s: %w", key, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	return true, s.commit(tx)
}

// JournalKeySeveral sets whether a file may have several values of key. A key with no definition in effect here
// (removed since, or a deduced one whose last value went with a file disposed of) is left alone: a stale row is
// dropped by the next tag write, and what was written to it with it. It reports whether the register changed.
func (s *Store) JournalKeySeveral(ctx context.Context, key string, several bool, now time.Time) (bool, error) {
	res, err := s.exec(ctx, `UPDATE tag_keys SET several = ?, changed_utc = ? WHERE key = ? AND several != ?
		AND key IN (SELECT k.key FROM tag_keys k WHERE `+liveKey+`)`,
		several, utc(now), key, several)
	if err != nil {
		return false, fmt.Errorf("define tag key %s: %w", key, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// JournalKeyValue adds value to key's allowed values (spelled so, unless allowed already, matched ignoring case),
// or removes it. A key with no definition in effect here is left alone, as for JournalKeySeveral. It reports whether
// the register changed.
func (s *Store) JournalKeyValue(ctx context.Context, key, value string, add bool, now time.Time) (bool, error) {
	var res sql.Result
	var err error
	if add {
		res, err = s.exec(ctx, `INSERT INTO tag_key_values (key, value, folded, added_utc)
			SELECT k.key, ?, ?, ? FROM tag_keys k WHERE k.key = ? AND `+liveKey+` ON CONFLICT (key, folded) DO NOTHING`,
			value, tags.Fold(value), utc(now), key)
	} else {
		res, err = s.exec(ctx, `DELETE FROM tag_key_values WHERE key = ? AND folded = ?`, key, tags.Fold(value))
	}
	if err != nil {
		return false, fmt.Errorf("change an allowed value of %s: %w", key, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// JournalRemoveKey removes key's definition, set or deduced, and its allowed values; the key is then deduced again
// from its values here, if any file has it (a tag on a file outside the synced directory keeps its key). It reports
// whether the register changed.
func (s *Store) JournalRemoveKey(ctx context.Context, key string, now time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM tag_keys WHERE key = ?`, key).Scan(&n); err != nil {
		return false, fmt.Errorf("read tag key %s: %w", key, err)
	}
	if n == 0 {
		return false, nil
	}
	if err := writeKey(ctx, tx, key, nil, now); err != nil {
		return false, err
	}
	if err := settleKeys(ctx, tx, []string{key}, now); err != nil {
		return false, err
	}
	return true, s.commit(tx)
}
