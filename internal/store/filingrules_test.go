package store

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/filetemplate"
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

// filingRule is a filing rule in the env's root with every kind of field, its date asked (so matches needs none).
func (e *reviewEnv) filingRule(inbox, matches string) FilingRule {
	return FilingRule{RootID: e.root.ID, Inbox: inbox, Matches: matches, RenameTo: "{YYYY}-{MM}-{DD} Acme Bill.pdf",
		MoveTo: "received/{YYYY}/{MM}", FileDate: Asked, Policy: "bills",
		Tags: []FilingTag{{"type", "Bill"}, {"sender", "Acme  Energy"}, {"", "paper"}, {"due", Asked}}}
}

func (e *reviewEnv) addFilingRule(r FilingRule) FilingRule {
	e.t.Helper()
	out, _, err := e.s.AddFilingRule(e.ctx, r, policyNow)
	if err != nil {
		e.t.Fatalf("add filing rule %s %s: %v", r.Inbox, r.Matches, err)
	}
	return out
}

// TestAddFilingRule: a rule is stored with each field as given (its templates as stored, move to with no trailing /;
// a tag's value cleaned, as a tag's is), a random ID and its policy, created with no value if new; each field asked,
// or not set, reads back the same; a field holding what it cannot (a template that is not one, a date used by a rule
// with none), a root that is not registered, and a policy name that cannot be one are refused; the rules are
// listed by inbox at and below a directory.
func TestAddFilingRule(t *testing.T) {
	e := newReviewEnv(t)
	dated := e.filingRule("inbox", "Acme Bill {date:DD.MM.YYYY}.pdf")
	dated.FileDate, dated.MoveTo = FileDateFromName, "received/{YYYY}/{MM}/"
	r, created, err := e.s.AddFilingRule(e.ctx, dated, policyNow)
	if err != nil || !created {
		t.Fatalf("AddFilingRule = %+v, %v, %v: want added, its policy created", r, created, err)
	}
	if !ruleid.Valid(r.RID) || r.RootPath != e.root.Path || r.Inbox != "inbox" ||
		r.Matches != "Acme Bill {date:DD.MM.YYYY}.pdf" ||
		r.RenameTo != "{YYYY}-{MM}-{DD} Acme Bill.pdf" || r.MoveTo != "received/{YYYY}/{MM}" ||
		r.FileDate != FileDateFromName || r.Covers != "" || r.Policy != "bills" || r.Disabled {
		t.Errorf("rule as stored = %+v", r)
	}
	var got []string
	for _, tg := range r.Tags {
		got = append(got, tg.String())
	}
	if want := "paper, due:?, sender:Acme Energy, type:Bill"; strings.Join(got, ", ") != want {
		t.Errorf("tags = %s, want %s", strings.Join(got, ", "), want)
	}

	asked := e.addFilingRule(FilingRule{RootID: e.root.ID, Inbox: "", Matches: "Scan {1}.pdf", RenameTo: Asked,
		MoveTo: Asked, FileDate: Asked, Covers: Asked, Policy: Asked, Disabled: true})
	if asked.RenameTo != Asked || asked.MoveTo != Asked || asked.FileDate != Asked || asked.Covers != Asked ||
		asked.Policy != Asked || !asked.Disabled || asked.RID == r.RID {
		t.Errorf("asked rule as stored = %+v", asked)
	}
	bare := e.addFilingRule(FilingRule{RootID: e.root.ID, Inbox: "inbox/sub", Matches: "a.pdf"})
	if bare.RenameTo != "" || bare.MoveTo != "" || bare.FileDate != "" || bare.Policy != "" || len(bare.Tags) != 0 {
		t.Errorf("rule with nothing set = %+v", bare)
	}

	list := func(dir string) []string {
		rs, err := e.s.FilingRules(e.ctx, e.root.ID, dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rs {
			out = append(out, r.Inbox+" "+r.Matches)
		}
		return out
	}
	want := " Scan {1}.pdf, inbox Acme Bill {date:DD.MM.YYYY}.pdf, inbox/sub a.pdf"
	if got := strings.Join(list(""), ", "); got != want {
		t.Errorf("FilingRules(root) = %s, want %s", got, want)
	}
	want = "inbox Acme Bill {date:DD.MM.YYYY}.pdf, inbox/sub a.pdf"
	if got := strings.Join(list("inbox"), ", "); got != want {
		t.Errorf("FilingRules(inbox) = %s, want %s", got, want)
	}

	for _, tc := range []struct {
		name string
		edit func(*FilingRule)
		want error
	}{
		{"no matches", func(r *FilingRule) { r.Matches = "" }, ErrFilingField},
		{"matches asked", func(r *FilingRule) { r.Matches = Asked }, ErrFilingField},
		{"a file_date of its own", func(r *FilingRule) { r.FileDate = "2026-01-01" }, ErrFilingField},
		{"a cover", func(r *FilingRule) { r.Covers = "2026" }, ErrFilingField},
		{"move to with a ..", func(r *FilingRule) { r.MoveTo = "../out" }, filetemplate.ErrTemplate},
		{"matches not a template", func(r *FilingRule) { r.Matches = "a {" }, filetemplate.ErrTemplate},
		{"a date with no format", func(r *FilingRule) { r.Matches = "a {date}" }, filetemplate.ErrTemplate},
		{"file_date from a name with no date", func(r *FilingRule) { r.FileDate = FileDateFromName }, ErrFilingField},
		{"the date used, but none", func(r *FilingRule) { r.FileDate = "" }, ErrFilingField},
		{"rename to with a /", func(r *FilingRule) { r.RenameTo = "a/b.pdf" }, filetemplate.ErrTemplate},
		{"rename to a part matches lacks", func(r *FilingRule) { r.RenameTo = "{1}.pdf" }, filetemplate.ErrTemplate},
		{"move to starting with /", func(r *FilingRule) { r.MoveTo = "/received" }, filetemplate.ErrTemplate},
		{"a tag that is not one", func(r *FilingRule) { r.Tags = []FilingTag{{"type", "a;b"}} }, ErrFilingField},
		{"a tag value with a part matches lacks", func(r *FilingRule) { r.Tags = []FilingTag{{"sender", "{x}"}} },
			filetemplate.ErrTemplate},
		{"a tag value with the date, but none", func(r *FilingRule) {
			r.FileDate, r.RenameTo, r.Tags = "", "", []FilingTag{{"year", "{YYYY}"}}
		}, ErrFilingField},
		{"a key asked that is not one", func(r *FilingRule) { r.Tags = []FilingTag{{"", Asked}} }, ErrFilingField},
		{"an inbox not in the register's form", func(r *FilingRule) { r.Inbox = "inbox/" }, ErrRuleDir},
		{"no such root", func(r *FilingRule) { r.RootID = 99 }, ErrRuleRoot},
		{"a policy name that cannot be one", func(r *FilingRule) { r.Policy = "Bills 2" }, nil},
	} {
		r := e.filingRule("inbox", "x.pdf")
		tc.edit(&r)
		_, _, err := e.s.AddFilingRule(e.ctx, r, policyNow)
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if n := len(list("")); n != 3 {
		t.Errorf("%d rules after the refusals, want 3", n)
	}
}

// TestResolveRule: a prefix of at least three characters names the one rule of either kind whose ID starts with
// it; a prefix two rules share is refused with both; one no rule has, or too short, is refused; RuleIDs has every
// rule's.
func TestResolveRule(t *testing.T) {
	e := newReviewEnv(t)
	d := e.addRule("bank", "*", "bills")
	f := e.addFilingRule(e.filingRule("inbox", "a.pdf"))
	rawExec(t, e.db, `UPDATE rules SET rid = 'abc1`+strings.Repeat("0", 28)+`' WHERE id = `+strconv.FormatInt(d.ID, 10),
		`UPDATE filing_rules SET rid = 'abc2`+strings.Repeat("0", 28)+`' WHERE id = `+strconv.FormatInt(f.ID, 10))
	for _, tc := range []struct {
		prefix string
		want   RuleRef
		err    error
	}{
		{"abc1", RuleRef{DirectoryRule, d.ID, "abc1" + strings.Repeat("0", 28)}, nil},
		{"ABC2", RuleRef{FilingRuleKind, f.ID, "abc2" + strings.Repeat("0", 28)}, nil},
		{"abd", RuleRef{}, ErrNoRuleID},
		{"ab", RuleRef{}, ruleid.ErrPrefix},
	} {
		got, err := e.s.ResolveRule(e.ctx, tc.prefix)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("ResolveRule(%s) = %+v, %v: want %+v, %v", tc.prefix, got, err, tc.want, tc.err)
		}
	}
	var amb *ruleid.AmbiguousError
	if _, err := e.s.ResolveRule(e.ctx, "abc"); !errors.As(err, &amb) || len(amb.Matches) != 2 {
		t.Errorf("ResolveRule(abc) err = %v, want ambiguous between both", err)
	}
	if ids, err := e.s.RuleIDs(e.ctx); err != nil || len(ids) != 2 {
		t.Errorf("RuleIDs = %v, %v: want both", ids, err)
	}
}

// TestFilingRulesFollowPolicies: a policy a filing rule names cannot be removed; a merge takes the rule along to
// the policy merged into, and a rename keeps it.
func TestFilingRulesFollowPolicies(t *testing.T) {
	e := newReviewEnv(t)
	r := e.addFilingRule(e.filingRule("inbox", "a.pdf"))
	if err := e.s.RemovePolicy(e.ctx, "bills", policyNow); !errors.Is(err, ErrPolicyInUse) {
		t.Errorf("RemovePolicy(bills) = %v, want refused: a filing rule names it", err)
	}
	policyOf := func() string {
		rs, err := e.s.FilingRules(e.ctx, e.root.ID, "")
		if err != nil || len(rs) != 1 || rs[0].ID != r.ID {
			t.Fatalf("FilingRules = %+v, %v", rs, err)
		}
		return rs[0].Policy
	}
	if _, err := e.s.MovePolicy(e.ctx, "bills", "invoices", policyNow); err != nil || policyOf() != "invoices" {
		t.Errorf("after a rename: policy %s, %v; want invoices", policyOf(), err)
	}
	e.addRule("bank", "*", "statements")
	if _, err := e.s.MovePolicy(e.ctx, "invoices", "statements", policyNow); err != nil || policyOf() != "statements" {
		t.Errorf("after a merge: policy %s, %v; want statements", policyOf(), err)
	}
}

// TestAbsorbQuotesMoveTo: a root taken in by a new root puts its place before its filing rules' move to quoted, so a
// directory whose name has a { or a } still names that directory, and the template still parses.
func TestAbsorbQuotesMoveTo(t *testing.T) {
	ctx := t.Context()
	base := tree(t, "home/Bills {old} x}/inbox")
	s := mustOpen(t, Options{DBPath: tempDB(t)})
	defer mustClose(t, s)
	bills, err := s.AddRoot(ctx, base+"/home/Bills {old} x}")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddFilingRule(ctx, FilingRule{RootID: bills.ID, Inbox: "inbox", Matches: "{date:YYYY-MM-DD}.pdf",
		MoveTo: "{YYYY}"}, policyNow); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddRootAbsorb(ctx, base+"/home", Settings{}); err != nil {
		t.Fatal(err)
	}
	rs, err := s.FilingRules(ctx, 0, "")
	if err != nil || len(rs) != 1 {
		t.Fatalf("FilingRules = %+v, %v: want the one rule", rs, err)
	}
	if want := "Bills {{old} x}/{YYYY}"; rs[0].MoveTo != want {
		t.Errorf("move to after the absorb = %q, want %q", rs[0].MoveTo, want)
	}
	if _, err := filetemplate.ParseDir(rs[0].MoveTo, mustShape(t, "{date:YYYY-MM-DD}.pdf")); err != nil {
		t.Errorf("move to after the absorb does not parse: %v", err)
	}
}

// TestFilingRulesFollowRoots: removing a root removes its filing rules, their tags, the questions they left and its
// declined offers; ignoring a directory removes the filing rules and declines whose inbox is in it, and counts the
// rules; a root added above takes them in, the inbox and a move to given the old root's place (an asked move to
// left as it is).
func TestFilingRulesFollowRoots(t *testing.T) {
	ctx := t.Context()
	base := tree(t, "home/Documents/inbox", "home/Documents/old")
	s := mustOpen(t, Options{DBPath: tempDB(t)})
	defer mustClose(t, s)
	docs, err := s.AddRoot(ctx, base+"/home/Documents")
	if err != nil {
		t.Fatal(err)
	}
	add := func(r FilingRule) FilingRule {
		t.Helper()
		out, _, err := s.AddFilingRule(ctx, r, policyNow)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	add(FilingRule{RootID: docs.ID, Inbox: "inbox", Matches: "a.pdf", MoveTo: "received", Tags: []FilingTag{{"t", "x"}}})
	add(FilingRule{RootID: docs.ID, Inbox: "", Matches: "b.pdf", MoveTo: Asked})
	old := add(FilingRule{RootID: docs.ID, Inbox: "old", Matches: "c.pdf"})
	if _, err := s.db.Exec(`INSERT INTO filing_declines (root_id, inbox, matches, declined_utc) VALUES
		(?1, 'inbox', 'd.pdf', 'x'), (?1, 'old', 'e.pdf', 'x')`, docs.ID); err != nil {
		t.Fatal(err)
	}

	shown, err := s.PreviewIgnore(ctx, docs.ID, "old")
	if err != nil || shown.Rules != 1 {
		t.Fatalf("PreviewIgnore(old) = %+v, %v: want 1 rule counted", shown, err)
	}
	res, err := s.AddIgnore(ctx, docs.ID, "old", shown)
	if err != nil || res.Rules != 1 {
		t.Fatalf("AddIgnore(old) = %+v, %v: want 1 rule removed", res, err)
	}
	if n := rawQueryString(t, s.dbPath, `SELECT count(*) FROM filing_rules WHERE id = `+strconv.FormatInt(old.ID, 10)); n != "0" {
		t.Errorf("the rule in the ignored directory is still there")
	}
	if got := rawQueryString(t, s.dbPath, `SELECT group_concat(inbox || ' ' || matches) FROM filing_declines`); got != "inbox d.pdf" {
		t.Errorf("declines after the ignore = %s, want only the inbox's", got)
	}

	home, _, err := s.AddRootAbsorb(ctx, base+"/home", Settings{})
	if err != nil {
		t.Fatal(err)
	}
	rs, err := s.FilingRules(ctx, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rs {
		if r.RootID != home.ID {
			t.Errorf("rule %s still in root %d", r.Matches, r.RootID)
		}
		got = append(got, r.Inbox+" "+r.Matches+" "+r.MoveTo)
	}
	if want := "Documents b.pdf ?, Documents/inbox a.pdf Documents/received"; strings.Join(got, ", ") != want {
		t.Errorf("rules after the absorb = %s, want %s", strings.Join(got, ", "), want)
	}
	if got := rawQueryString(t, s.dbPath, `SELECT inbox FROM filing_declines`); got != "Documents/inbox" {
		t.Errorf("decline after the absorb: inbox %s", got)
	}

	rawExec(t, s.dbPath, `INSERT INTO scans (id, started_utc, root_id) VALUES (900, 'x', `+strconv.FormatInt(home.ID, 10)+`)`,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan) VALUES (900, 'file', 1, 0, 900)`,
		`INSERT INTO paths (file_id, root_id, path, valid_from_scan) VALUES (900, `+strconv.FormatInt(home.ID, 10)+
			`, 'Documents/inbox/a.pdf', 900)`,
		`INSERT INTO filing_questions (file_id, field, rule_id, asked_utc) VALUES (900, 'covers', `+
			strconv.FormatInt(rs[0].ID, 10)+`, 'x')`)
	if err := s.RemoveRoot(ctx, home.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"filing_rules", "filing_rule_tags", "filing_questions", "filing_declines"} {
		if n := rawQueryString(t, s.dbPath, `SELECT count(*) FROM `+table); n != "0" {
			t.Errorf("%s: %s rows left after removing the root", table, n)
		}
	}
}

// mustShape is filetemplate.ParseShape's shape of matches, failing the test if it is not one.
func mustShape(t *testing.T, matches string) filetemplate.Shape {
	t.Helper()
	sh, err := filetemplate.ParseShape(matches)
	if err != nil {
		t.Fatal(err)
	}
	return sh
}
