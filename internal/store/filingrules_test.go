package store

import (
	"strconv"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/ruleid"
)

// File rules (docs/design/file-rules.md): the register and store, slice 1.

// dropFilingRules removes what schema 29 added, for a test that rebuilds schema 28.
const dropFilingRules = `DROP TABLE filing_declines; DROP TABLE filing_questions; DROP TABLE filing_rule_tags;
DROP TABLE filing_rules; DROP INDEX ux_rules_rid; ALTER TABLE rules DROP COLUMN rid;
ALTER TABLE rules DROP COLUMN disabled;`

// TestFilingRulesSchema: a register upgraded from schema 28 has the file rules' tables and the directory rules' new
// columns (a new register gets them from the same upgrade step, see TestDirectoryRuleIDs); the upgrade gives each
// directory rule a shared ID, derived inside a synced directory this device has joined (at its top, and in a
// directory inside it), random elsewhere and in an ignored one, and changes nothing else; the fields' checks refuse
// what a field cannot hold.
func TestFilingRulesSchema(t *testing.T) {
	db := tempDB(t)
	mustClose(t, mustOpen(t, Options{DBPath: db}))
	rawExec(t, db, dropFilingRules, `UPDATE meta SET value = '28' WHERE key = 'schema_version'`,
		`INSERT INTO roots (id, path, added_utc) VALUES (1, '/r', 'x')`,
		`INSERT INTO synced_dirs (sync_id, root_id, dir, state, added_utc) VALUES ('S1', 1, 'shared', 'joined', 'x'),
			('S2', 1, 'ignored', 'ignored', 'x')`,
		`INSERT INTO policies (id, name, value, added_utc, changed_utc) VALUES (1, 'bills', '7y', 'x', 'x')`,
		`INSERT INTO rules (id, root_id, dir, pattern, pattern_key, letters, policy_id, added_utc) VALUES
			(1, 1, 'shared', '*Bill*', '*bill*', 4, 1, 'x'),
			(2, 1, 'shared/bank', '*', '*', 0, 1, 'x'),
			(3, 1, 'bank', '*', '*', 0, 1, 'x'),
			(4, 1, 'ignored', '*', '*', 0, 1, 'x'),
			(5, 1, 'sharedx', '*', '*', 0, 1, 'x')`)
	s := mustOpen(t, Options{DBPath: db})
	if v := readMeta(t, s)[metaSchemaVersion]; v != strconv.Itoa(SchemaVersion) {
		t.Errorf("schema_version = %s, want %d", v, SchemaVersion)
	}
	mustClose(t, s)
	rids := rawStrings(t, db, `SELECT rid FROM rules ORDER BY id`)
	if len(rids) != 5 {
		t.Fatalf("rule IDs = %v, want 5", rids)
	}
	if want := ruleid.Derived("S1", "", "*bill*"); rids[0] != want {
		t.Errorf("rule at the synced directory's top: rid %s, want %s", rids[0], want)
	}
	if want := ruleid.Derived("S1", "bank", "*"); rids[1] != want {
		t.Errorf("rule inside the synced directory: rid %s, want %s", rids[1], want)
	}
	for i, rid := range rids[2:] {
		if !ruleid.Valid(rid) || rid == ruleid.Derived("S1", "", "*") || rid == ruleid.Derived("S2", "", "*") {
			t.Errorf("rule %d outside every joined synced directory: rid %q, want a random one", i+3, rid)
		}
	}
	if got := rawQueryString(t, db, `SELECT group_concat(dir || ' ' || pattern || ' ' || policy_id || ' ' ||
		disabled, ', ') FROM rules`); got != "shared *Bill* 1 0, shared/bank * 1 0, bank * 1 0, ignored * 1 0, "+
		"sharedx * 1 0" {
		t.Errorf("rules after opening = %s", got)
	}
	rawExec(t, db,
		`INSERT INTO filing_rules (id, rid, root_id, inbox, matches, rename_to, move_to, file_date, covers,
			policy_id, added_utc, changed_utc) VALUES (1, 'r1', 1, 'inbox', 'Acme {date}.pdf', '?', 'received',
			'name', '?', 1, 'x', 'x')`,
		`INSERT INTO filing_rules (id, rid, root_id, inbox, matches, file_date, retention_asked, added_utc,
			changed_utc) VALUES (2, 'r2', 1, 'inbox', 'Other.pdf', '?', 1, 'x', 'x')`,
		`INSERT INTO filing_rule_tags (rule_id, key, value, folded) VALUES (1, 'sender', 'Acme', 'acme'),
			(1, 'type', '?', '?')`,
		`INSERT INTO filing_declines (root_id, inbox, matches, declined_utc) VALUES (1, 'inbox', 'x.pdf', 'x')`)
	for _, bad := range []string{
		`UPDATE filing_rules SET file_date = 'today' WHERE id = 1`,
		`UPDATE filing_rules SET covers = '2026' WHERE id = 1`,
		`UPDATE filing_rules SET retention_asked = 1 WHERE id = 1`,
		`UPDATE filing_rules SET retention_asked = 2 WHERE id = 2`,
	} {
		if err := rawExecErr(db, bad); err == nil || !strings.Contains(err.Error(), "CHECK") {
			t.Errorf("%s: err = %v, want a CHECK failure", bad, err)
		}
	}
	for _, bad := range []string{
		`INSERT INTO filing_rules (rid, root_id, inbox, matches, added_utc, changed_utc)
			VALUES ('r1', 1, '', 'a', 'x', 'x')`,
		`UPDATE rules SET rid = (SELECT rid FROM rules WHERE id = 1) WHERE id = 2`,
	} {
		if err := rawExecErr(db, bad); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
			t.Errorf("%s: err = %v, want a UNIQUE failure", bad, err)
		}
	}
}

// TestDirectoryRuleIDs: a rule added gets its ID, derived inside a synced directory this device has joined and
// random elsewhere; a moved rule keeps its ID, and a rule added later where it was, which would derive the same ID,
// gets a random one; a copy gets an ID of its own.
func TestDirectoryRuleIDs(t *testing.T) {
	e := newReviewEnv(t)
	rawExec(t, e.db, `INSERT INTO synced_dirs (sync_id, root_id, dir, state, added_utc)
		VALUES ('S1', `+strconv.FormatInt(e.root.ID, 10)+`, 'shared', 'joined', 'x')`)
	in := e.addRule("shared/bank", "*Statement*", "statements")
	if want := ruleid.Derived("S1", "bank", "*statement*"); in.RID != want {
		t.Errorf("rule in the synced directory: rid %s, want %s", in.RID, want)
	}
	out := e.addRule("bank", "*", "bills")
	if !ruleid.Valid(out.RID) || out.RID == ruleid.Derived("S1", "", "*") {
		t.Errorf("rule outside: rid %q, want a random one", out.RID)
	}

	if _, _, err := e.s.MoveRules(e.ctx, RuleMove{FromRoot: e.root.ID, FromDir: "shared/bank", ToRoot: e.root.ID,
		ToDir: "banking"}, ruleToday, policyNow); err != nil {
		t.Fatal(err)
	}
	moved := e.ruleAt("banking", "*Statement*")
	if moved.RID != in.RID {
		t.Errorf("moved rule: rid %s, want it kept, %s", moved.RID, in.RID)
	}
	again := e.addRule("shared/bank", "*statement*", "statements")
	if again.RID == in.RID || !ruleid.Valid(again.RID) {
		t.Errorf("rule added where the moved one was: rid %q, want a random one", again.RID)
	}

	if _, _, err := e.s.MoveRules(e.ctx, RuleMove{FromRoot: e.root.ID, FromDir: "bank", ToRoot: e.root.ID,
		ToDir: "shared/old", Copy: true}, ruleToday, policyNow); err != nil {
		t.Fatal(err)
	}
	if c := e.ruleAt("shared/old", "*"); c.RID != ruleid.Derived("S1", "old", "*") {
		t.Errorf("copied rule: rid %s, want one derived for its new place", c.RID)
	}
	if o := e.ruleAt("bank", "*"); o.RID != out.RID {
		t.Errorf("copied-from rule: rid %s, want it kept, %s", o.RID, out.RID)
	}
}

// ruleAt returns the rule with exactly pattern at dir.
func (e *reviewEnv) ruleAt(dir, pattern string) Rule {
	e.t.Helper()
	r, err := findRule(e.ctx, e.s.db, e.root.ID, dir, pattern)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}
