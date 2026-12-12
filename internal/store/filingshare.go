package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alansav/filo/internal/ruleid"
)

// Filing rules as the journal shares them (docs/design/file-rules.md, Sharing): a rule given by its shared ID, as
// another device decided it, the offers declined in every inbox, and the rules with a field in conflict.

// FilingSettingPrefix starts the setting key of a filing rule's field: FilingSettingPrefix, the rule's shared ID,
// "//" and the field (FilingSettingKey).
const FilingSettingPrefix = "filing:"

// FilingSettingKey is the setting key of field of the filing rule with shared ID rid.
func FilingSettingKey(rid, field string) string { return FilingSettingPrefix + rid + "//" + field }

// ParseFilingSettingKey reads a filing rule's setting key: the rule's shared ID and the field (false: not one).
func ParseFilingSettingKey(key string) (string, string, bool) {
	rest, ok := strings.CutPrefix(key, FilingSettingPrefix)
	if !ok {
		return "", "", false
	}
	rid, field, ok := strings.Cut(rest, "//")
	if !ok || !ruleid.Valid(rid) || field == "" {
		return "", "", false
	}
	return rid, field, true
}

// FilingRuleByRID returns the filing rule with shared ID rid, with its tags, and whether there is one.
func (s *Store) FilingRuleByRID(ctx context.Context, rid string) (FilingRule, bool, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM filing_rules WHERE rid = ?`, rid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return FilingRule{}, false, nil
	}
	if err != nil {
		return FilingRule{}, false, fmt.Errorf("read filing rule: %w", err)
	}
	r, err := readFilingRule(ctx, s.db, id)
	return r, err == nil, err
}

// JournalFilingRule gives the filing rule with shared ID r.RID the inbox, fields and disabled of r, as another device
// decided them: added with that ID if this device has no rule with it, else changed, checked as adding or setting it
// is. It returns the rule as stored, and whether it changed (one that has them already is not written, so no
// snapshot).
func (s *Store) JournalFilingRule(ctx context.Context, r FilingRule, now time.Time) (FilingRule, bool, error) {
	if !ruleid.Valid(r.RID) {
		return FilingRule{}, false, fmt.Errorf("%q: not a rule's ID", r.RID)
	}
	r, err := CheckFilingRule(r)
	if err != nil {
		return FilingRule{}, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FilingRule{}, false, err
	}
	defer tx.Rollback()
	if err := checkRuleRoot(ctx, tx, r.RootID); err != nil {
		return FilingRule{}, false, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM filing_rules WHERE rid = ?`, r.RID).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return FilingRule{}, false, fmt.Errorf("read filing rule: %w", err)
	default:
		old, err := readFilingRule(ctx, tx, id)
		if err != nil {
			return FilingRule{}, false, err
		}
		if old.RootID == r.RootID && old.Inbox == r.Inbox && old.Disabled == r.Disabled && sameFields(old, r) {
			return old, false, nil
		}
	}
	if err := checkMatchesFree(ctx, tx, r, id); err != nil {
		return FilingRule{}, false, err
	}
	if err := checkStaysInside(ctx, tx, r); err != nil {
		return FilingRule{}, false, err
	}
	if id == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO filing_rules (rid, root_id, inbox, matches, disabled, added_utc,
			changed_utc) VALUES (?, ?, ?, ?, ?, ?, ?)`, r.RID, r.RootID, r.Inbox, r.Matches, r.Disabled, utc(now), utc(now))
		if err != nil {
			return FilingRule{}, false, fmt.Errorf("add filing rule: %w", err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return FilingRule{}, false, err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE filing_rules SET root_id = ?, inbox = ?, disabled = ? WHERE id = ?`,
		r.RootID, r.Inbox, r.Disabled, id); err != nil {
		return FilingRule{}, false, fmt.Errorf("set filing rule: %w", err)
	}
	if _, err := writeFilingFields(ctx, tx, id, r, now); err != nil {
		return FilingRule{}, false, fmt.Errorf("set filing rule: %w", err)
	}
	out, err := readFilingRule(ctx, tx, id)
	if err != nil {
		return FilingRule{}, false, err
	}
	return out, true, s.commit(tx)
}

// FilingDecline is an offer declined in an inbox: the shape of the names it was for.
type FilingDecline struct {
	RootID  int64
	Inbox   string
	Matches string
}

// AllFilingDeclines returns the offers declined in every inbox, by root, inbox, then shape.
func (s *Store) AllFilingDeclines(ctx context.Context) ([]FilingDecline, error) {
	ds, err := queryAll(ctx, s.db, func(rows *sql.Rows) (FilingDecline, error) {
		var d FilingDecline
		return d, rows.Scan(&d.RootID, &d.Inbox, &d.Matches)
	}, `SELECT root_id, inbox, matches FROM filing_declines ORDER BY root_id, inbox, matches`)
	if err != nil {
		return nil, fmt.Errorf("read declines: %w", err)
	}
	return ds, nil
}

// FilingConflicts returns, by shared ID, the fields of the filing rules whose current decisions in a joined synced
// directory differ (docs/design/file-rules.md, Conflicts): such a rule files nothing until one is settled.
func (s *Store) FilingConflicts(ctx context.Context) (map[string][]string, error) {
	keys, err := queryAll(ctx, s.db, func(rows *sql.Rows) (string, error) {
		var k string
		return k, rows.Scan(&k)
	}, `SELECT d.key FROM synced_dirs sd JOIN decisions d ON d.synced_id = sd.id AND d.fid = ? AND d.current = 1
		AND d.key >= ? AND d.key < ?
		WHERE sd.state = ? GROUP BY d.synced_id, d.key HAVING count(DISTINCT d.value) > 1 ORDER BY d.key`,
		SettingsFID, FilingSettingPrefix, strings.TrimSuffix(FilingSettingPrefix, ":")+";", SyncedJoined)
	if err != nil {
		return nil, fmt.Errorf("read filing rule conflicts: %w", err)
	}
	out := map[string][]string{}
	for _, k := range keys {
		if rid, field, ok := ParseFilingSettingKey(k); ok {
			out[rid] = append(out[rid], field)
		}
	}
	return out, nil
}

// ForgetSeenFilingRule forgets the setting values this device last wrote or took in for the filing rule with shared
// ID rid, in every synced directory: its next publish writes each field where this device holds another value than
// the one in effect, which settles a conflict (docs/design/file-rules.md, Conflicts).
func (s *Store) ForgetSeenFilingRule(ctx context.Context, rid string) error {
	// The keys starting with prefix ("filing:RID//") sort from it to the same with its last '/' made '0'.
	prefix := FilingSettingKey(rid, "")
	cond := `synced_id IN (SELECT id FROM synced_dirs) AND key >= ? AND key < ?`
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM settings_seen WHERE `+cond, prefix,
		prefix[:len(prefix)-1]+"0").Scan(&n); err != nil || n == 0 {
		return err // nothing seen: no write, so no snapshot
	}
	_, err := s.exec(ctx, `DELETE FROM settings_seen WHERE `+cond, prefix, prefix[:len(prefix)-1]+"0")
	return err
}
