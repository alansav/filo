package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/rules"
)

// Moving and copying directory rules (docs/design/lifespan.md, docs/design/directory-rules.md, filo rules move and
// copy).

var (
	// ErrNoRulesToMove means a move or copy from a directory with no rules at or below it.
	ErrNoRulesToMove = errors.New("no rules at or below it")
	// ErrRulesThere means a move or copy to a directory that has rules at or below it: they are never merged.
	ErrRulesThere = next.New("it has rules already", next.RemoveRulesFirst, "")
	// ErrRuleInside means a move or copy of a directory's rules to itself or a directory inside it.
	ErrRuleInside = errors.New("it is the directory moved from, or inside it")
)

// RulesThereError is ErrRulesThere, with the rules found at or below the directory moved or copied to.
type RulesThereError struct{ Rules []Rule }

func (e RulesThereError) Error() string {
	n := int64(len(e.Rules))
	return fmt.Sprintf("%d %s: %s", n, plural(n, "rule", "rules"), ErrRulesThere)
}

func (e RulesThereError) Unwrap() error { return ErrRulesThere }

// RuleMove is a move or copy of the rules at a directory and below it to the same places under another.
type RuleMove struct {
	FromRoot int64
	FromDir  string
	ToRoot   int64
	ToDir    string
	Copy     bool // keep the rules at FromDir too
}

// newDir is where a rule at dir (at or below m.FromDir) goes.
func (m RuleMove) newDir(dir string) string {
	rest := dir
	if m.FromDir != "" {
		rest = strings.TrimPrefix(strings.TrimPrefix(dir, m.FromDir), "/")
	}
	switch {
	case rest == "":
		return m.ToDir
	case m.ToDir == "":
		return rest
	}
	return m.ToDir + "/" + rest
}

// checkMove refuses a move of a directory's rules to itself or inside it, from a directory with no rules, or to one
// with rules at or below it, and returns the rules to move. A move to a directory above (bank/2024 to bank) does not
// count its own rules as there already: they leave as they arrive. A copy does, since they stay.
func checkMove(ctx context.Context, q querier, m RuleMove) ([]Rule, error) {
	for _, dir := range []string{m.FromDir, m.ToDir} {
		if err := checkRuleDir(dir); err != nil {
			return nil, err
		}
	}
	for _, root := range []int64{m.FromRoot, m.ToRoot} {
		if err := checkRuleRoot(ctx, q, root); err != nil {
			return nil, err
		}
	}
	if m.FromRoot == m.ToRoot && isAtOrUnder(m.ToDir, m.FromDir) {
		return nil, ErrRuleInside
	}
	from, err := readRules(ctx, q, m.FromRoot, m.FromDir)
	if err != nil {
		return nil, err
	}
	if len(from) == 0 {
		return nil, ErrNoRulesToMove
	}
	moving := map[int64]bool{}
	for _, r := range from {
		moving[r.ID] = !m.Copy
	}
	all, err := readRules(ctx, q, m.ToRoot, m.ToDir)
	if err != nil {
		return nil, err
	}
	var there []Rule
	for _, r := range all {
		if !moving[r.ID] {
			there = append(there, r)
		}
	}
	if len(there) > 0 {
		return nil, RulesThereError{Rules: there}
	}
	return from, nil
}

// isAtOrUnder reports whether rel is dir or below it ("" is the whole root): the Go side of atOrUnder.
func isAtOrUnder(rel, dir string) bool {
	return dir == "" || rel == dir || strings.HasPrefix(rel, dir+"/")
}

// MoveRules moves (or, with m.Copy, copies) the rules at m.FromDir and below it to the same places under m.ToDir,
// and dates the files they now decide there, in one transaction (the question before it is the CLI's, from
// PreviewMoveRules). It returns the rules as they are at their new places. Refused, with nothing changed, if m.ToDir
// is m.FromDir or inside it (ErrRuleInside), if there are no rules to move (ErrNoRulesToMove), or if m.ToDir or a
// directory below it has rules (RulesThereError: they are never merged). Files dated by a moved rule keep their
// policy and stay dated by it; a copy has dated none yet. today is the local date, YYYY-MM-DD.
func (s *Store) MoveRules(ctx context.Context, m RuleMove, today string, now time.Time) ([]Rule, RuleRun, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, RuleRun{}, err
	}
	defer tx.Rollback()
	moved, run, err := moveRules(ctx, tx, m, today, now)
	if err != nil {
		return nil, RuleRun{}, err
	}
	return moved, run, s.commit(tx)
}

// PreviewMoveRules works out what MoveRules would do, and changes nothing.
func (s *Store) PreviewMoveRules(ctx context.Context, m RuleMove, today string, now time.Time) ([]Rule, RuleRun,
	error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, RuleRun{}, err
	}
	defer tx.Rollback() // never committed: the same work as MoveRules, undone
	return moveRules(ctx, tx, m, today, now)
}

func moveRules(ctx context.Context, tx *sql.Tx, m RuleMove, today string, now time.Time) ([]Rule, RuleRun, error) {
	from, err := checkMove(ctx, tx, m)
	if err != nil {
		return nil, RuleRun{}, err
	}
	command := "rules move"
	if m.Copy {
		command = "rules copy"
	}
	for _, r := range from {
		dir := m.newDir(r.Dir)
		if m.Copy {
			// A copy is a new rule, with an ID of its own; a disabled rule's copy is disabled too.
			rid, err := newRuleID(ctx, tx, m.ToRoot, dir, rules.Key(r.Pattern))
			if err != nil {
				return nil, RuleRun{}, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO rules (rid, root_id, dir, pattern, pattern_key, letters,
				policy_id, disabled, added_utc) SELECT ?, ?, ?, pattern, pattern_key, letters, policy_id, disabled, ? FROM rules
				WHERE id = ?`, rid, m.ToRoot, dir, utc(now), r.ID); err != nil {
				return nil, RuleRun{}, fmt.Errorf("copy rules: %w", err)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE rules SET root_id = ?, dir = ? WHERE id = ?`, m.ToRoot, dir,
			r.ID); err != nil {
			return nil, RuleRun{}, fmt.Errorf("move rules: %w", err)
		}
	}
	moved, err := readRules(ctx, tx, m.ToRoot, m.ToDir)
	if err != nil {
		return nil, RuleRun{}, err
	}
	only := map[int64]bool{}
	for _, r := range moved {
		only[r.ID] = true
	}
	afterScan, err := latestScan(ctx, tx)
	if err != nil {
		return nil, RuleRun{}, err
	}
	run, err := dateByRules(ctx, tx, m.ToRoot, m.ToDir, only, afterScan, today, command, now)
	if err != nil {
		return nil, RuleRun{}, err
	}
	// Re-read: the rules' counts of files dated include what was just dated.
	moved, err = readRules(ctx, tx, m.ToRoot, m.ToDir)
	return moved, run, err
}
