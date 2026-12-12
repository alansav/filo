package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alansav/filo/internal/tags"
)

// Managing rules by their ID (docs/design/file-rules.md, "Managing rules"): reading one rule of either kind, changing
// and removing a filing rule, and disabling or enabling rules of both kinds.

// FilingRule returns the filing rule with row id, with its tags (ErrNoRuleID if there is none).
func (s *Store) FilingRule(ctx context.Context, id int64) (FilingRule, error) {
	return readFilingRule(ctx, s.db, id)
}

// DirectoryRule returns the directory rule with row id, with the present files it has dated (ErrNoRuleID if there
// is none).
func (s *Store) DirectoryRule(ctx context.Context, id int64) (Rule, error) {
	rs, err := queryAll(ctx, s.db, scanRule, rulesQuery+` WHERE ru.id = ?`, id)
	if err != nil {
		return Rule{}, fmt.Errorf("read rule: %w", err)
	}
	if len(rs) == 0 {
		return Rule{}, ErrNoRuleID
	}
	return rs[0], nil
}

// SetFilingRule changes the fields of the filing rule with row r.ID to those of r, checked as a whole, as AddFilingRule
// checks a new one; its inbox, ID and disabled stay. It returns the rule as stored, and whether its policy was created
// with no value, and changed whether the rule changed: one given with the fields it has already changes nothing (no
// write, so no snapshot). The files it filed keep what they got: the change is for the files filed from now on.
func (s *Store) SetFilingRule(ctx context.Context, r FilingRule, now time.Time) (rule FilingRule, created, changed bool,
	err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FilingRule{}, false, false, err
	}
	defer tx.Rollback()
	old, err := readFilingRule(ctx, tx, r.ID)
	if err != nil {
		return FilingRule{}, false, false, err
	}
	r.RootID, r.Inbox = old.RootID, old.Inbox
	if r, err = CheckFilingRule(r); err != nil {
		return FilingRule{}, false, false, err
	}
	if sameFields(old, r) {
		return old, false, false, nil
	}
	if err := checkMatchesFree(ctx, tx, r, r.ID); err != nil {
		return FilingRule{}, false, false, err
	}
	if err := checkStaysInside(ctx, tx, r); err != nil {
		return FilingRule{}, false, false, err
	}
	if created, err = writeFilingFields(ctx, tx, r.ID, r, now); err != nil {
		return FilingRule{}, false, false, fmt.Errorf("set filing rule: %w", err)
	}
	if rule, err = readFilingRule(ctx, tx, r.ID); err != nil {
		return FilingRule{}, false, false, err
	}
	return rule, created, true, s.commit(tx)
}

// sameFields says whether a filing rule as stored (old) already has the fields of r, checked: its templates and
// values, its policy (by name, as the register keeps it) and its tags (their values as the register keeps them).
func sameFields(old, r FilingRule) bool {
	policy := r.Policy
	if policy != "" && policy != Asked {
		if n, err := PolicyName(policy); err == nil {
			policy = n
		}
	}
	tagKeys := func(ts []FilingTag) []string {
		out := make([]string, len(ts))
		for i, t := range ts {
			if p, err := tags.Parse(t.String()); err == nil && t.Value != Asked {
				t.Value = p.Value // as the register keeps it
			}
			out[i] = t.Key + "\x00" + t.Value
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return old.Matches == r.Matches && old.RenameTo == r.RenameTo && old.MoveTo == r.MoveTo &&
		old.FileDate == r.FileDate && old.Covers == r.Covers && old.Policy == policy &&
		slices.Equal(tagKeys(old.Tags), tagKeys(r.Tags))
}

// RemoveFilingRule removes the filing rule with row id and returns it, with how many questions waiting about the
// files it filed went with it (they fill in its fields). The files it filed keep what they got, and their filed
// events stay; the offers declined in its inbox stay too, as they are the inbox's. Each question dropped is
// recorded in the questions' history as answered, so the other devices drop it too.
func (s *Store) RemoveFilingRule(ctx context.Context, id int64, now time.Time) (FilingRule, int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FilingRule{}, 0, err
	}
	defer tx.Rollback()
	r, err := readFilingRule(ctx, tx, id)
	if err != nil {
		return FilingRule{}, 0, err
	}
	var dropped int64
	if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT file_id) FROM filing_questions WHERE rule_id = ?`,
		id).Scan(&dropped); err != nil {
		return FilingRule{}, 0, fmt.Errorf("remove filing rule: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO filing_question_changes (file_id, field, rid, command, changed_utc)
		SELECT file_id, field, '', '', ? FROM filing_questions WHERE rule_id = ? ORDER BY file_id, field`, utc(now),
		id); err != nil {
		return FilingRule{}, 0, fmt.Errorf("remove filing rule: %w", err)
	}
	for _, q := range []string{`DELETE FROM filing_questions WHERE rule_id = ?`,
		`DELETE FROM filing_rule_tags WHERE rule_id = ?`, `DELETE FROM filing_rules WHERE id = ?`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return FilingRule{}, 0, fmt.Errorf("remove filing rule: %w", err)
		}
	}
	return r, dropped, s.commit(tx)
}

// SetRuleDisabled disables (or, with disabled false, enables) the rule ref names, of either kind, and says whether
// that changed it: a rule already so is left as it is, with no write. Either kind keeps its fields, and what it did.
func (s *Store) SetRuleDisabled(ctx context.Context, ref RuleRef, disabled bool, now time.Time) (bool, error) {
	q := `UPDATE rules SET disabled = ? WHERE id = ? AND disabled != ?`
	args := []any{disabled, ref.ID, disabled}
	if ref.Kind == FilingRuleKind {
		q = `UPDATE filing_rules SET disabled = ?, changed_utc = ? WHERE id = ? AND disabled != ?`
		args = []any{disabled, utc(now), ref.ID, disabled}
	}
	res, err := s.exec(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("disable rule: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RulesDisabled counts what SetRulesDisabled did: the rules of each kind it changed, and those already so.
type RulesDisabled struct {
	Directory, Filing, Already int64
}

// SetRulesDisabled disables (or enables) every rule at dir and below it in a root, or every rule with rootID 0: the
// directory rules there and the filing rules of the inboxes there. Nothing to change writes nothing.
func (s *Store) SetRulesDisabled(ctx context.Context, rootID int64, dir string, disabled bool,
	now time.Time) (RulesDisabled, error) {
	var out RulesDisabled
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	scope := func(col string) (string, []any) {
		if rootID == 0 {
			return "1", nil
		}
		under, args := atOrUnder(col, dir)
		return "root_id = ? AND " + under, append([]any{rootID}, args...)
	}
	for _, k := range []struct {
		table, col, stamp string
		n                 *int64
	}{{"rules", "dir", "", &out.Directory}, {"filing_rules", "inbox", ", changed_utc = ?", &out.Filing}} {
		cond, args := scope(k.col)
		var all int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+k.table+` WHERE `+cond, args...).Scan(&all); err != nil {
			return out, fmt.Errorf("disable rules: %w", err)
		}
		set := []any{disabled}
		if k.stamp != "" {
			set = append(set, utc(now))
		}
		res, err := tx.ExecContext(ctx, `UPDATE `+k.table+` SET disabled = ?`+k.stamp+` WHERE disabled != ? AND `+cond,
			append(append(set, disabled), args...)...)
		if err != nil {
			return out, fmt.Errorf("disable rules: %w", err)
		}
		if *k.n, err = res.RowsAffected(); err != nil {
			return out, err
		}
		out.Already += all - *k.n
	}
	if out.Directory+out.Filing == 0 {
		return out, nil
	}
	return out, s.commit(tx)
}
