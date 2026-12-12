package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/tags"
)

// Filing rules (docs/design/file-rules.md): a rule that files the files arriving in an inbox. This file keeps the
// rules themselves, and finds a rule of either kind by its shared ID; its templates are internal/filetemplate's.

// Asked is the value of a field asked for each file, in a FilingRule and in the register.
const Asked = "?"

// FileDateFromName is the file_date of a rule that reads it from the date in the name.
const FileDateFromName = "name"

var (
	// ErrFilingField means a field holding what it cannot: an empty matches, a file_date other than from the name or
	// asked, a covers other than asked, or a tag that is not one.
	ErrFilingField = errors.New("not a value this field of a filing rule can hold")
	// ErrFilingRuleExists means the inbox has a filing rule with that matches already (in any case).
	ErrFilingRuleExists = errors.New("the inbox has a filing rule with that matches already")
	// ErrNoRuleID means no rule of either kind has the ID typed.
	ErrNoRuleID = next.New("no rule has that ID", next.ListRules, "")
)

// FilingRule is a filing rule. Each field is "" (not set), Asked, or its value: a template for Matches (always set),
// RenameTo and MoveTo (relative to the root, '/'-separated); FileDateFromName for FileDate; only Asked for Covers; a
// policy's name for Policy.
type FilingRule struct {
	ID          int64
	RID         string
	RootID      int64
	RootPath    string
	Inbox       string // relative to the root, '/'-separated; "" for the root itself
	Matches     string
	RenameTo    string
	MoveTo      string
	FileDate    string
	Covers      string
	Policy      string
	PolicyValue string      // the policy's value; "" = none yet, or no policy
	Tags        []FilingTag // in the order key, then folded value
	Disabled    bool
	AddedUTC    string
	ChangedUTC  string
}

// FilingTag is a tag a filing rule gives: Value is the tag's value as spelled, or Asked for a key asked for each
// file. A bare tag has Key "".
type FilingTag struct {
	Key, Value string
}

// String is the tag as it is typed: KEY:VALUE, or the bare tag.
func (t FilingTag) String() string {
	if t.Key == "" {
		return t.Value
	}
	return t.Key + ":" + t.Value
}

const filingRulesQuery = `
	SELECT fr.id, fr.rid, fr.root_id, ro.path, fr.inbox, fr.matches, coalesce(fr.rename_to, ''),
	       coalesce(fr.move_to, ''), coalesce(fr.file_date, ''), coalesce(fr.covers, ''),
	       CASE WHEN fr.retention_asked = 1 THEN '?' ELSE coalesce(pol.name, '') END, coalesce(pol.value, ''),
	       fr.disabled, fr.added_utc, fr.changed_utc
	FROM filing_rules fr
	JOIN roots ro ON ro.id = fr.root_id
	LEFT JOIN policies pol ON pol.id = fr.policy_id`

func scanFilingRule(rows *sql.Rows) (FilingRule, error) {
	var r FilingRule
	err := rows.Scan(&r.ID, &r.RID, &r.RootID, &r.RootPath, &r.Inbox, &r.Matches, &r.RenameTo, &r.MoveTo, &r.FileDate,
		&r.Covers, &r.Policy, &r.PolicyValue, &r.Disabled, &r.AddedUTC, &r.ChangedUTC)
	return r, err
}

// readFilingRules reads the filing rules whose inbox is at dir or below it in a root (rootID 0: every one) through q,
// with their tags, ordered by root path, inbox, then matches.
func readFilingRules(ctx context.Context, q querier, rootID int64, dir string) ([]FilingRule, error) {
	cond, args := "", []any(nil)
	if rootID != 0 {
		under, uargs := atOrUnder("fr.inbox", dir)
		cond, args = ` WHERE fr.root_id = ? AND `+under, append([]any{rootID}, uargs...)
	}
	rs, err := queryAll(ctx, q, scanFilingRule, filingRulesQuery+cond+` ORDER BY ro.path, fr.inbox, fr.matches, fr.id`,
		args...)
	if err != nil {
		return nil, fmt.Errorf("read filing rules: %w", err)
	}
	for i := range rs {
		if rs[i].Tags, err = readFilingTags(ctx, q, rs[i].ID); err != nil {
			return nil, err
		}
	}
	return rs, nil
}

// FilingRules returns the filing rules whose inbox is at dir or below it in a root, or every one with rootID 0,
// ordered by root, inbox, then matches.
func (s *Store) FilingRules(ctx context.Context, rootID int64, dir string) ([]FilingRule, error) {
	return readFilingRules(ctx, s.db, rootID, dir)
}

// CheckFilingRule checks the fields of r, as adding or setting it does, and returns it with its templates as
// stored: the inbox's form; matches, rename to and move to as templates (internal/filetemplate), move to without a
// trailing /; file_date and covers; that the rule uses the date only if it has one; and each tag.
func CheckFilingRule(r FilingRule) (FilingRule, error) {
	if err := checkRuleDir(r.Inbox); err != nil {
		return FilingRule{}, err
	}
	field := func(name, v string, err error) (FilingRule, error) {
		if err != nil {
			return FilingRule{}, fmt.Errorf("%s %q: %w: %w", name, v, ErrFilingField, err)
		}
		return FilingRule{}, fmt.Errorf("%s %q: %w", name, v, ErrFilingField)
	}
	switch {
	case r.FileDate != "" && r.FileDate != Asked && r.FileDate != FileDateFromName:
		return field("file_date", r.FileDate, nil)
	case r.Covers != "" && r.Covers != Asked:
		return field("covers", r.Covers, nil)
	case r.Matches == Asked:
		return field("matches", r.Matches, nil) // always set, never asked
	}
	shape, err := filetemplate.ParseShape(r.Matches)
	if err != nil {
		return field("matches", r.Matches, err)
	}
	r.Matches = shape.String()
	if r.FileDate == FileDateFromName && !shape.HasDate() {
		return field("file_date", r.FileDate, errors.New("matches has no {date} to read it from"))
	}
	templates := []struct {
		name  string
		v     *string
		parse func(string, filetemplate.Shape) (filetemplate.Template, error)
	}{{"rename to", &r.RenameTo, filetemplate.ParseName}, {"move to", &r.MoveTo, filetemplate.ParseDir}}
	for _, tpl := range templates {
		if *tpl.v == "" || *tpl.v == Asked {
			continue
		}
		t, err := tpl.parse(*tpl.v, shape)
		if err != nil {
			return field(tpl.name, *tpl.v, err)
		}
		if t.UsesDate() && !shape.HasDate() && r.FileDate != Asked {
			return field(tpl.name, *tpl.v, errors.New("the rule has no date: no {date} in matches, and file_date not asked"))
		}
		*tpl.v = t.String()
	}
	for _, t := range r.Tags {
		if t.Value == Asked {
			if !tags.ValidKey(t.Key) || t.Key != strings.ToLower(t.Key) {
				return field("tags", t.String(), nil)
			}
			continue
		}
		p, err := tags.Parse(t.String())
		if err != nil || p.Key != t.Key {
			return field("tags", t.String(), nil)
		}
		// Its value is a template: a part of the name, or a field of the date, as rename to has them.
		v, err := filetemplate.ParseValue(t.Value, shape)
		if err != nil {
			return field("tags", t.String(), err)
		}
		if v.UsesDate() && !shape.HasDate() && r.FileDate != Asked {
			return field("tags", t.String(), errors.New("the rule has no date: no {date} in matches, and file_date not asked"))
		}
	}
	return r, nil
}

// AddFilingRule adds a filing rule with a new random ID and returns it as stored. Its policy, if named, is created
// with no value if there is none (as a directory rule's is); created says so. An inbox's matches are unique, in any
// case (ErrFilingRuleExists).
func (s *Store) AddFilingRule(ctx context.Context, r FilingRule, now time.Time) (FilingRule, bool, error) {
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
	if err := checkMatchesFree(ctx, tx, r, 0); err != nil {
		return FilingRule{}, false, err
	}
	if err := checkStaysInside(ctx, tx, r); err != nil {
		return FilingRule{}, false, err
	}
	rid, err := ruleid.New()
	if err != nil {
		return FilingRule{}, false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO filing_rules (rid, root_id, inbox, matches, disabled, added_utc,
		changed_utc) VALUES (?, ?, ?, ?, ?, ?, ?)`, rid, r.RootID, r.Inbox, r.Matches, r.Disabled, utc(now), utc(now))
	if err != nil {
		return FilingRule{}, false, fmt.Errorf("add filing rule: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return FilingRule{}, false, err
	}
	created, err := writeFilingFields(ctx, tx, id, r, now)
	if err != nil {
		return FilingRule{}, false, fmt.Errorf("add filing rule: %w", err)
	}
	out, err := readFilingRule(ctx, tx, id)
	if err != nil {
		return FilingRule{}, false, err
	}
	return out, created, s.commit(tx)
}

// checkMatchesFree refuses r if another rule of its inbox (not the rule with row self) has its matches, in any case.
func checkMatchesFree(ctx context.Context, tx *sql.Tx, r FilingRule, self int64) error {
	others, err := queryAll(ctx, tx, func(rows *sql.Rows) (string, error) {
		var m string
		return m, rows.Scan(&m)
	}, `SELECT matches FROM filing_rules WHERE root_id = ? AND inbox = ? AND id != ?`, r.RootID, r.Inbox, self)
	if err != nil {
		return fmt.Errorf("read filing rules: %w", err)
	}
	if slices.ContainsFunc(others, func(m string) bool { return strings.EqualFold(m, r.Matches) }) {
		return fmt.Errorf("%s in %s: %w", r.Matches, dirName(r.Inbox), ErrFilingRuleExists)
	}
	return nil
}

// writeFilingFields writes the fields of r, checked, to the filing rule with row id in tx, its tags replacing those
// it had, and stamps it changed. Its policy, if named, is created with no value if there is none; created says so.
func writeFilingFields(ctx context.Context, tx *sql.Tx, id int64, r FilingRule, now time.Time) (bool, error) {
	var policyID sql.NullInt64
	created := false
	if r.Policy != "" && r.Policy != Asked {
		var err error
		if policyID.Int64, created, err = rulePolicy(ctx, tx, r.Policy, now); err != nil {
			return false, err
		}
		policyID.Valid = true
	}
	if _, err := tx.ExecContext(ctx, `UPDATE filing_rules SET matches = ?, rename_to = ?, move_to = ?, file_date = ?,
		covers = ?, policy_id = ?, retention_asked = ?, changed_utc = ? WHERE id = ?`, r.Matches,
		nullString(r.RenameTo), nullString(r.MoveTo), nullString(r.FileDate), nullString(r.Covers), policyID,
		r.Policy == Asked, utc(now), id); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM filing_rule_tags WHERE rule_id = ?`, id); err != nil {
		return false, err
	}
	for _, t := range r.Tags {
		value, folded := t.Value, Asked
		if value != Asked {
			p, _ := tags.Parse(t.String()) // checked by CheckFilingRule
			value, folded = p.Value, tags.Fold(p.Value)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO filing_rule_tags (rule_id, key, value, folded)
			VALUES (?, ?, ?, ?)`, id, t.Key, value, folded); err != nil {
			return false, err
		}
	}
	return created, nil
}

// readFilingRule reads the filing rule with row id, with its tags, through q (ErrNoRuleID if there is none).
func readFilingRule(ctx context.Context, q querier, id int64) (FilingRule, error) {
	rs, err := queryAll(ctx, q, scanFilingRule, filingRulesQuery+` WHERE fr.id = ?`, id)
	if err != nil {
		return FilingRule{}, fmt.Errorf("read filing rule: %w", err)
	}
	if len(rs) == 0 {
		return FilingRule{}, ErrNoRuleID
	}
	out := rs[0]
	if out.Tags, err = readFilingTags(ctx, q, id); err != nil {
		return FilingRule{}, err
	}
	return out, nil
}

// readFilingTags reads the tags of the filing rule with row id, in the order key, then folded value.
func readFilingTags(ctx context.Context, q querier, id int64) ([]FilingTag, error) {
	ts, err := queryAll(ctx, q, func(rows *sql.Rows) (FilingTag, error) {
		var t FilingTag
		return t, rows.Scan(&t.Key, &t.Value)
	}, `SELECT key, value FROM filing_rule_tags WHERE rule_id = ? ORDER BY key, folded`, id)
	if err != nil {
		return nil, fmt.Errorf("read filing rule tags: %w", err)
	}
	return ts, nil
}

// RuleKind is which kind of rule a RuleRef names.
type RuleKind int

const (
	// DirectoryRule is a rule that gives a policy to the files under a directory (docs/design/directory-rules.md).
	DirectoryRule RuleKind = iota + 1
	// FilingRuleKind is a rule that files the files arriving in an inbox (docs/design/file-rules.md).
	FilingRuleKind
)

// RuleRef names one rule of either kind: its kind, its row and its shared ID.
type RuleRef struct {
	Kind RuleKind
	ID   int64
	RID  string
}

// RuleIDs returns the shared IDs of every rule, of both kinds, from which each is shortened (ruleid.Short): a rule
// is shown by the shortest prefix no other rule's ID starts with, whatever part of the rules is listed.
func (s *Store) RuleIDs(ctx context.Context) ([]string, error) {
	refs, err := ruleRefs(ctx, s.db)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.RID
	}
	return ids, nil
}

func ruleRefs(ctx context.Context, q querier) ([]RuleRef, error) {
	refs, err := queryAll(ctx, q, func(rows *sql.Rows) (RuleRef, error) {
		var r RuleRef
		return r, rows.Scan(&r.Kind, &r.ID, &r.RID)
	}, `SELECT ?, id, rid FROM rules UNION ALL SELECT ?, id, rid FROM filing_rules`, DirectoryRule, FilingRuleKind)
	if err != nil {
		return nil, fmt.Errorf("read rule IDs: %w", err)
	}
	return refs, nil
}

// ResolveRule returns the one rule, of either kind, whose shared ID starts with prefix (at least ruleid.MinPrefix
// characters): ErrNoRuleID if none does, and a prefix several start with is refused with them
// (*ruleid.AmbiguousError), never guessed.
func (s *Store) ResolveRule(ctx context.Context, prefix string) (RuleRef, error) {
	refs, err := ruleRefs(ctx, s.db)
	if err != nil {
		return RuleRef{}, err
	}
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.RID
	}
	rid, err := ruleid.Resolve(prefix, ids)
	if errors.Is(err, ruleid.ErrNone) {
		return RuleRef{}, fmt.Errorf("%s: %w", strings.ToLower(prefix), ErrNoRuleID)
	}
	if err != nil {
		return RuleRef{}, err
	}
	i := slices.IndexFunc(refs, func(r RuleRef) bool { return r.RID == rid })
	return refs[i], nil
}
