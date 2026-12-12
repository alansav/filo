package cli

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/store"
)

// filo rules (docs/design/lifespan.md, docs/design/directory-rules.md; slice 2): the list, add (with --dry-run), set
// and remove.

// ruleTest is a tree of bank statements, a 2024 directory and an electric bill, registered and scanned.
type ruleTest struct{ *cliTest }

// rule is the arguments of filo rules add, set or remove (sub) for a rule on dir: its pattern and its policy as
// flags, each left out when "", then extra (--dry-run).
func rule(sub, dir, pattern, policy string, extra ...string) []string {
	args := []string{"rules", sub, "--directory", dir}
	if pattern != "" {
		args = append(args, "--name", pattern)
	}
	if policy != "" {
		args = append(args, "--retention", policy)
	}
	return append(args, extra...)
}

func newRuleTest(t *testing.T) ruleTest {
	t.Helper()
	ct := newCLITest(t)
	setNow(t, time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local))
	for _, rel := range []string{"bank/DailyStatement-2019-03.pdf", "bank/QuarterlyStatement-Q1.pdf",
		"bank/bank-2024.pdf", "bank/letter.pdf", "bank/2024/DailyStatement-01.pdf",
		"personal/home/electric/2023-01.pdf", "notes.txt"} {
		ct.write(rel, rel)
	}
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	ct.filo(ExitOK, "", false, "retention", "add", "statements", "7y")
	return ruleTest{ct}
}

// ruleIDColumn is a rule's short ID at the start of its row in filo rules, with the spaces after it.
var ruleIDColumn = regexp.MustCompile(`(?m)^(    )[0-9a-f]{3,32}   `)

// fixRuleIDs gives every rule in the register a shared ID made from its kind and row, in place of the random one it
// was given, so the list shows the same short IDs on every run.
func (ct *cliTest) fixRuleIDs() {
	ct.t.Helper()
	db, err := sql.Open("sqlite", ct.db)
	if err != nil {
		ct.t.Fatal(err)
	}
	defer db.Close()
	for _, table := range []string{"rules", "filing_rules"} {
		rows, err := db.Query(`SELECT id FROM ` + table)
		if err != nil {
			ct.t.Fatal(err)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				ct.t.Fatal(err)
			}
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			sum := sha256.Sum256([]byte(table + " " + id))
			if _, err := db.Exec(`UPDATE `+table+` SET rid = ? WHERE id = ?`, hex.EncodeToString(sum[:16]),
				id); err != nil {
				ct.t.Fatal(err)
			}
		}
	}
}

// ruleShortIDs are the short IDs of every rule in the register, as filo rules lists them, in the order of the IDs.
func (ct *cliTest) ruleShortIDs() []string {
	ct.t.Helper()
	s, err := store.OpenReadOnly(ct.ctx, ct.db)
	if err != nil {
		ct.t.Fatal(err)
	}
	defer s.Close()
	ids, err := s.RuleIDs(ct.ctx)
	if err != nil {
		ct.t.Fatal(err)
	}
	slices.Sort(ids)
	short := ruleid.Short(ids)
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = short[id]
	}
	return out
}

// TestRulesGolden: the agreed output (docs/design/directory-rules.md, Output) of a session: a dry run, adds (one
// creating its policy), the list with a tie and a directory gone, set and remove.
func TestRulesGolden(t *testing.T) {
	rt := newRuleTest(t)
	var out strings.Builder
	run := func(code int, args ...string) {
		rt.fixRuleIDs()
		r := rt.filo(code, "", false, append([]string{"rules"}, args...)...)
		out.WriteString("$ filo rules " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	run(ExitOK)
	run(ExitOK, rule("add", rt.in("bank"), "*Statement*", "statements", "--dry-run")[1:]...)
	run(ExitOK, rule("add", rt.in("bank"), "*Statement*", "statements")[1:]...)
	run(ExitOK, rule("add", rt.in("bank"), "*bank*", "banking")[1:]...)
	run(ExitOK, rule("add", rt.in("bank/2024"), "", "tax")[1:]...)
	run(ExitOK, rule("add", rt.in("bank"), "*2024*", "tax")[1:]...)
	rt.write("bank/new-2024-bank.pdf", "new") // after the rules: *bank* and *2024* tie on it
	rt.filo(ExitOK, "", false, "scan")
	if err := os.MkdirAll(rt.in("scans/old"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(ExitOK, rule("add", rt.in("scans/old"), "", "statements")[1:]...)
	if err := os.Remove(rt.in("scans/old")); err != nil {
		t.Fatal(err)
	}
	run(ExitOK)
	run(ExitOK, rule("set", rt.in("bank"), "*statement*", "financial")[1:]...)
	run(ExitOK, rule("remove", rt.in("bank"), "*bank*", "")[1:]...)
	run(ExitOK, rule("remove", rt.in("scans/old"), "", "")[1:]...)
	run(ExitOK, rt.in("bank"))
	golden(t, "rules.txt", rt.root, out.String())
}

// TestRulesFilingGolden: filo rules lists the filing rules after the directory rules, a group per inbox, each rule
// with its short ID, its matches and each field that is set under it (asked ones as ?); the heading counts both
// kinds and the inboxes; a policy with no value, and an inbox gone from the disk, need attention; filo rules DIR
// lists the filing rules whose inbox is at or below DIR (docs/design/file-rules.md, "Commands"). No command adds a
// filing rule yet, so the test adds them through the store.
func TestRulesFilingGolden(t *testing.T) {
	rt := newRuleTest(t)
	for _, d := range []string{"inbox", "scans/inbox"} {
		if err := os.MkdirAll(rt.in(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rt.filo(ExitOK, "", false, rule("add", rt.in("bank"), "*Statement*", "statements")...)
	s, err := store.Open(rt.ctx, store.Options{DBPath: rt.db})
	if err != nil {
		t.Fatal(err)
	}
	for _, fr := range []store.FilingRule{
		{Inbox: "inbox", Matches: "Acme Energy Bill {date:DD.MM.YYYY}.pdf", RenameTo: "{YYYY}-{MM}-{DD} Acme Energy Bill.pdf",
			MoveTo: "received/{YYYY}/{MM}", FileDate: store.FileDateFromName, Policy: "statements",
			Tags: []store.FilingTag{{Key: "sender", Value: "Acme Energy"}, {Key: "type", Value: "bill"}}},
		{Inbox: "inbox", Matches: "Scan {1}.pdf", MoveTo: store.Asked, FileDate: store.Asked, Covers: store.Asked,
			Policy: store.Asked, Tags: []store.FilingTag{{Key: "sender", Value: store.Asked}}},
		{Inbox: "scans/inbox", Matches: "IMG_{1}.jpg", MoveTo: "scans", Policy: "receipts"},
		{Inbox: "gone", Matches: "a.pdf", RenameTo: "b.pdf"},
	} {
		fr.RootID = 1
		if _, _, err := s.AddFilingRule(rt.ctx, fr, now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	run := func(args ...string) {
		rt.fixRuleIDs()
		r := rt.filo(ExitOK, "", false, append([]string{"rules"}, args...)...)
		out.WriteString("$ filo rules " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	run()
	run(rt.in("scans"))
	golden(t, "rules-filing.txt", rt.root, out.String())
}

// shortRuleID is the short ID filo rules lists for the rule in row id of table (rules or filing_rules).
func (ct *cliTest) shortRuleID(table string, id int64) string {
	ct.t.Helper()
	db, err := sql.Open("sqlite", ct.db)
	if err != nil {
		ct.t.Fatal(err)
	}
	defer db.Close()
	var rid string
	if err := db.QueryRow(`SELECT rid FROM `+table+` WHERE id = ?`, id).Scan(&rid); err != nil {
		ct.t.Fatal(err)
	}
	s, err := store.OpenReadOnly(ct.ctx, ct.db)
	if err != nil {
		ct.t.Fatal(err)
	}
	defer s.Close()
	ids, err := s.RuleIDs(ct.ctx)
	if err != nil {
		ct.t.Fatal(err)
	}
	return ruleid.Short(ids)[rid]
}

// newRuleID is a result line's rule ID, random for a rule just added, masked in a golden file.
var newRuleID = regexp.MustCompile(`(?m)^(Done   )[0-9a-f]{3,32}( . )`)

// TestRulesManageGolden: the agreed output (docs/design/file-rules.md, "Managing rules") of a session: a filing rule
// added by hand and refused a second time, set (and set again, unchanged), copied to another inbox, disabled one at
// a time and with --all, the list showing them disabled, enabled, a directory rule set and removed by its ID, a
// filing rule removed with its questions, and a directory typed where an ID goes.
func TestRulesManageGolden(t *testing.T) {
	rt := newRuleTest(t)
	for _, d := range []string{"inbox", "scans/inbox"} {
		if err := os.MkdirAll(rt.in(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	run := func(code int, args ...string) {
		rt.fixRuleIDs()
		r := rt.filo(code, "", false, append([]string{"rules"}, args...)...)
		got := r.stdout
		if len(args) > 0 && (args[0] == "add" || args[0] == "copy") {
			got = newRuleID.ReplaceAllString(got, "${1}<id>${2}")
		}
		out.WriteString("$ filo rules " + strings.Join(args, " ") + "\n" + got + r.stderr + "\n")
	}
	run(ExitOK, "add", "--directory", rt.in("inbox"), "--matches", "Acme Bill {date:DD.MM.YYYY}.pdf", "--file-date",
		"name", "--rename-to", "{YYYY}-{MM}-{DD} Acme Bill.pdf", "--move-to", "received/{YYYY}/{MM}/",
		"--retention", "statements", "--tag", "sender:Acme", "--tag", "type:bill")
	run(ExitError, "add", "--directory", rt.in("inbox"), "--matches", "ACME BILL {date:DD.MM.YYYY}.pdf")
	rt.fixRuleIDs()
	acme := rt.shortRuleID("filing_rules", 1)
	run(ExitOK, "set", acme, "--move-to", "-", "--tag", "due:?", "--untag", "type:")
	run(ExitOK, "set", acme, "--file-date", "name")
	run(ExitOK, "copy", acme, "--directory", rt.in("scans/inbox"), "--matches", "Scan {date:DD.MM.YYYY}.pdf",
		"--rename-to", "-", "--retention", "receipts")
	run(ExitOK, "disable", acme)
	run(ExitOK, "disable", acme)
	run(ExitOK, rule("add", rt.in("bank"), "*Statement*", "statements")[1:]...)
	run(ExitOK, "disable", "--all", rt.in("bank"))
	run(ExitOK)
	run(ExitOK, "enable", rt.in("bank"), "--all")
	run(ExitOK, "enable", "--all")
	bank := rt.shortRuleID("rules", 1)
	run(ExitOK, "set", bank, "--retention", "banking")
	run(ExitUsage, "set", bank, "--move-to", "x")
	run(ExitOK, "remove", bank)
	s, err := store.Open(rt.ctx, store.Options{DBPath: rt.db})
	if err != nil {
		t.Fatal(err)
	}
	rs, err := s.FilingRules(rt.ctx, 1, "inbox")
	if err != nil || len(rs) != 1 {
		t.Fatalf("filing rules: %v, %v", rs, err)
	}
	if err := s.AddFilingQuestions(rt.ctx, 1, rs[0].ID, []string{store.QuestionCovers}, now()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	run(ExitOK, "remove", acme)
	run(ExitError, "disable", rt.in("bank"))
	golden(t, "rules-manage.txt", rt.root, out.String())
}

// TestRulesManageRefused: the forms of add, set, copy, remove, disable and enable a rule is not managed in are refused,
// each with its own line; so are a directory rule given a filing rule's field, and copy ID of a directory rule.
func TestRulesManageRefused(t *testing.T) {
	rt := newRuleTest(t)
	if err := os.MkdirAll(rt.in("inbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	inbox := rt.in("inbox")
	rt.filo(ExitOK, "", false, rule("add", rt.in("bank"), "", "statements")...)
	rt.fixRuleIDs()
	id := rt.shortRuleID("rules", 1)
	for _, c := range []struct {
		code int
		args []string
		want string
	}{
		{ExitUsage, []string{"copy", id}, "rules copy ID needs --directory DIR"},
		{ExitUsage, []string{"disable"}, "rules disable needs a rule's ID, or --all [DIR]"},
		{ExitUsage, []string{"set", id, "--all"}, "--all is for rules disable and enable"},
		{ExitUsage, []string{"add", "--directory", inbox, "--matches", "a.pdf", "--dry-run"}, "a filing rule files nothing"},
		{ExitUsage, []string{"remove", id, "--directory", inbox}, "--directory is for rules add, copy ID, and set and remove without an ID"},
		{ExitUsage, []string{"remove", "--directory", inbox, "--move-to", "a"}, "are for a filing rule's add, set ID and copy ID"},
		{ExitUsage, []string{"add", "--directory", inbox, "--name", "a", "--matches", "a.pdf"}, "--name is a directory rule's pattern"},
		{ExitUsage, []string{"add", "--directory", inbox, "--move-to", "a"}, "a filing rule's add needs --matches TEMPLATE"},
		{ExitUsage, []string{"add", "--matches", "a.pdf"}, "rules add needs --directory DIR"},
		{ExitUsage, []string{"add", "--directory", inbox, "--matches", "a.pdf", "--untag", "a:"}, "rules add takes no --untag"},
		{ExitUsage, []string{"remove", id, "--retention", "x"}, "rules remove takes no --retention: the ID names the rule"},
		{ExitUsage, []string{"disable", id, "-y"}, "-y is for rules apply"},
		{ExitUsage, []string{"copy", id, "--directory", inbox}, "rules copy ID is for a filing rule"},
		{ExitError, []string{"set", "fff"}, "no rule has that ID"},
		{ExitError, []string{"add", "--directory", inbox, "--matches", "a.pdf", "--file-date", "2026-01-01"}, "not a value this field takes"},
		{ExitError, []string{"add", "--directory", inbox, "--matches", "a.pdf", "--rename-to", "{YYYY}.pdf"}, "the rule has no date"},
	} {
		rt.contains(strings.Join(c.args, " "), rt.filo(c.code, "", false, append([]string{"rules"}, c.args...)...).stderr,
			c.want)
	}
	rt.filo(ExitOK, "", false, "rules", "add", "--directory", inbox, "--matches", "a.pdf")
	rt.fixRuleIDs()
	rt.contains("set ID with nothing to set", rt.filo(ExitUsage, "", false, "rules", "set",
		rt.shortRuleID("filing_rules", 1)).stderr, "rules set ID walks the rule's fields in a terminal")
}

// TestRulesAdd: scenarios A1-A4 through the command.
func TestRulesAdd(t *testing.T) {
	rt := newRuleTest(t)
	bank := rt.in("bank")

	// A1: a dry run changes nothing and shows the files; add dates them and says how many, terminal or not.
	dry := rt.filo(ExitOK, "", false, rule("add", bank, "*Statement*", "statements", "--dry-run")...).stdout
	rt.contains("dry run", dry, "Dry run   bank . *Statement* -> statements (7y) . policy would be set on 3 files . 3 need a "+
		"file_date", "needs a file_date   bank/QuarterlyStatement-Q1.pdf", "Dry run: nothing was changed.")
	rt.contains("nothing added", rt.filo(ExitOK, "", false, "rules").stdout, "Rules   none yet")
	rt.contains("add in a terminal", rt.filo(ExitOK, "", true, rule("add", bank, "*Statement*", "statements")...).stdout, "policy set on 3 files", "3 need a file_date",
		"Next: filo export "+bank+" -o FILE, fill in file_date, then filo update FILE")
	rt.contains("add, not a terminal", rt.filo(ExitOK, "", false, rule("add", rt.in("personal"), "", "bills")...).stdout,
		"Done   personal . * -> bills . policy set on 1 file")

	// A2: a policy that does not exist is created with no value, and said so.
	rt.contains("new policy", rt.filo(ExitOK, "", false, "retention").stdout, "bills", "no value")
	// A3: a pattern the directory has, in another case.
	rt.contains("exists", rt.filo(ExitError, "", false, rule("add", bank, "*statement*", "x")...).stderr,
		"filo: bank: already has the rule *statement* (filo rules set changes its policy)")
	rt.lacks("no policy x", rt.filo(ExitOK, "", false, "retention").stdout, "\n  x ")
	// A4: the wrong number of arguments, a directory outside every root, a file, a bad pattern, a bad policy.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"add", bank, "statements"}, "rules add takes no arguments, only flags"},
		{[]string{"add", "--directory", bank}, "rules add needs --retention POLICY"},
		{[]string{"set", "--name", "*.pdf", "--retention", "x"}, "rules set needs --directory DIR"},
		{[]string{"remove"}, "rules remove needs --directory DIR"},
		{[]string{"remove", "--directory", bank, "--retention", "x"}, "rules remove takes no --retention"},
		{[]string{"move", bank, bank, "--directory", bank}, "--directory is for rules add, copy ID, and set and remove without an ID"},
	} {
		rt.contains("usage "+strings.Join(c.args, " "), rt.filo(ExitUsage, "", false,
			append([]string{"rules"}, c.args...)...).stderr, c.want)
	}
	rt.contains("outside", rt.filo(ExitError, "", false, rule("add", rt.work, "", "x")...).stderr, "not inside any root")
	rt.contains("a file", rt.filo(ExitError, "", false, rule("add", rt.in("notes.txt"), "", "x")...).stderr,
		"is not a directory: a rule is for a directory's files")
	rt.contains("a pattern with /", rt.filo(ExitError, "", false, rule("add", bank, "a/b", "x")...).stderr,
		`"a/b": a pattern is a file name, without / or a backslash`)
	rt.contains("a pattern with \\", rt.filo(ExitError, "", false, rule("add", bank, `a\b`, "x")...).stderr,
		`"a\\b": a pattern is a file name, without / or a backslash`) // escaped once, by the error line
	rt.contains("a bad policy", rt.filo(ExitError, "", false, rule("add", bank, "*.pdf", "7y")...).stderr,
		"starting with a letter")
	rt.contains("dry run elsewhere", rt.filo(ExitUsage, "", false, rule("remove", bank, "", "", "--dry-run")...).stderr,
		"--dry-run is for rules add, move, copy and apply")
	rt.contains("unknown", rt.filo(ExitUsage, "", false, "rules", "ad", bank, "x").stderr,
		`unknown rules command "ad"`)
}

// TestRulesSetRemove: scenarios D1, D2 and F1 through the command.
func TestRulesSetRemove(t *testing.T) {
	rt := newRuleTest(t)
	bank := rt.in("bank")
	rt.filo(ExitOK, "", false, rule("add", bank, "", "statements")...)
	rt.fixRuleIDs()
	id := rt.shortRuleID("rules", 1)

	// D1: set is for new files; the files dated keep their policy.
	rt.contains("set", rt.filo(ExitOK, "", false, rule("set", bank, "", "statements")...).stdout,
		"Unchanged   "+id+" . bank . * -> statements already")
	rt.contains("set", rt.filo(ExitOK, "", false, rule("set", bank, "*", "Financial")...).stdout,
		"Done   "+id+" . bank . * -> financial (was statements)",
		"- 5 files keep the policy it set: the change is for new files",
		"- policy financial was created with no value", "Next: filo retention set financial VALUE")
	// D2: set and remove name the pattern exactly.
	for _, sub := range []string{"set", "remove"} {
		policy := ""
		if sub == "set" {
			policy = "x"
		}
		rt.contains(sub+" a pattern not stored", rt.filo(ExitError, "", false, rule(sub, bank, "*.pdf", policy)...).stderr,
			"filo: bank: no rule *.pdf there (filo rules lists them)")
	}
	rt.contains("remove", rt.filo(ExitOK, "", false, rule("remove", bank, "", "")...).stdout,
		"Removed   "+id+" . bank . * -> financial", "- 5 files keep the policy it set")

	// F1: a rule whose directory went is flagged, and can still be listed, changed and removed by its path.
	if err := os.MkdirAll(rt.in("old/scans"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt.filo(ExitOK, "", false, rule("add", rt.in("old/scans"), "", "statements")...)
	rt.fixRuleIDs()
	old := rt.shortRuleID("rules", 1) // the first was removed: its row is taken again
	if err := os.RemoveAll(rt.in("old")); err != nil {
		t.Fatal(err)
	}
	rt.contains("gone", rt.filo(ExitOK, "", false, "rules").stdout,
		"Rules   1 . 1 directory . 1 needs attention", "  old/scans", "[!] no such directory")
	rt.contains("listed by its path", rt.filo(ExitOK, "", false, "rules", rt.in("old")).stdout, "  old/scans")
	rt.contains("set by its path", rt.filo(ExitOK, "", false, rule("set", rt.in("old/scans"), "", "x")...).stdout,
		"Done   "+old+" . old/scans . * -> x (was statements)")
	rt.contains("add there", rt.filo(ExitError, "", false, rule("add", rt.in("old/scans"), "*.pdf", "x")...).stderr, "old/scans")
	rt.contains("removed by its path", rt.filo(ExitOK, "", false, rule("remove", rt.in("old/scans"), "", "")...).stdout,
		"Removed   "+old+" . old/scans . * -> x")
}

// TestRulesListScope: filo rules DIR lists the rules at DIR and below, not those above; several roots get a section
// each.
func TestRulesListScope(t *testing.T) {
	rt := newRuleTest(t)
	rt.filo(ExitOK, "", false, rule("add", rt.in("bank"), "", "statements")...)
	rt.filo(ExitOK, "", false, rule("add", rt.in("bank/2024"), "*Daily*", "statements")...)
	rt.filo(ExitOK, "", false, rule("add", rt.in("personal"), "", "statements")...)
	out := strings.ReplaceAll(rt.filo(ExitOK, "", false, "rules", rt.in("bank/2024")).stdout, rt.root, "<root>")
	rt.contains("scoped", out, "Rules   1 . 1 directory . <root>, under bank/2024/", "  bank/2024", "*Daily*")
	rt.lacks("scoped", out, "  personal", "  bank\n")

	other := rt.work + "/other"
	if err := os.MkdirAll(other+"/inbox", 0o755); err != nil {
		t.Fatal(err)
	}
	rt.filo(ExitOK, "", false, "roots", "add", other)
	rt.filo(ExitOK, "", false, rule("add", other, "*.eml", "statements")...)
	out = ruleIDColumn.ReplaceAllString(rt.filo(ExitOK, "", false, "rules").stdout, "$1")
	rt.contains("two roots", strings.ReplaceAll(out, rt.root, "<root>"), "Rules   4 . 4 directories . 2 roots",
		"<root>\n", "other\n", "  .\n    *.eml")
}

// TestRulesReviewFindings: the cases found in the code review of slice 2 (2026-11-16).
func TestRulesReviewFindings(t *testing.T) {
	rt := newRuleTest(t)
	bank := rt.in("bank")
	rt.filo(ExitOK, "", false, rule("add", bank, "", "statements")...)

	// set naming the policy a rule has changes nothing, so it leaves no snapshot.
	snaps := func() int {
		es, err := os.ReadDir(store.SnapshotDir(rt.db))
		if err != nil {
			t.Fatal(err)
		}
		return len(es)
	}
	before := snaps()
	rt.contains("unchanged", rt.filo(ExitOK, "", false, rule("set", bank, "", "Statements")...).stdout, "Unchanged")
	if after := snaps(); after != before {
		t.Errorf("a set that changed nothing left a snapshot: %d, was %d", after, before)
	}

	// Scenario C4: a hard link is a file of its own, dated by its own directory's rule (docs/design/directory-rules.md);
	// its other link follows the rule of its directory.
	rt.write("docs/a.pdf", "linked")
	if err := os.MkdirAll(rt.in("private"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(rt.in("docs/a.pdf"), rt.in("private/a.pdf")); err != nil {
		t.Fatal(err)
	}
	rt.filo(ExitOK, "", false, "scan")
	rt.contains("first link", rt.filo(ExitOK, "", false, rule("add", rt.in("docs"), "", "statements")...).stdout,
		"policy set on 1 file")
	rt.contains("other link", rt.filo(ExitOK, "", false, rule("add", rt.in("private"), "", "private")...).stdout,
		"policy set on 1 file")
	rt.contains("each on its own policy", ruleIDColumn.ReplaceAllString(rt.filo(ExitOK, "", false, "rules").stdout, "$1"),
		"  docs\n    *   statements", "  private\n    *   private")

	// A DIR with no rules at or below it says so, not "none yet".
	rt.contains("none below", rt.filo(ExitOK, "", false, "rules", rt.in("bank/2024")).stdout,
		"none at or below it (the rules above it are listed by filo rules)")
}

// TestScanRulesGolden: what a scan says about the directory rules (docs/design/directory-rules.md, Output): the
// policies they set, a line per rule lined up, and every tie, every scan.
func TestScanRulesGolden(t *testing.T) {
	rt := newRuleTest(t)
	bank := rt.in("bank")
	rt.filo(ExitOK, "", false, rule("add", bank, "*DailyStatement*", "statements")...)
	rt.filo(ExitOK, "", false, rule("add", bank, "*2024*", "tax")...)
	rt.filo(ExitOK, "", false, rule("add", bank, "*bank*", "banking")...)
	rt.filo(ExitOK, "", false, rule("add", rt.in("personal/home/electric"), "", "bills")...)
	rt.write("bank/DailyStatement-2020-01.pdf", "1")
	rt.write("bank/DailyStatement-2020-02.pdf", "2")
	rt.write("personal/home/electric/2024-02.pdf", "3")
	rt.write("bank/new-2024-bank.pdf", "4")
	var out strings.Builder
	for _, what := range []string{"four new files", "again: the tie is still listed"} {
		out.WriteString("$ filo scan (" + what + ")\n" + rt.filo(ExitOK, "", false, "scan").stdout + "\n")
	}
	golden(t, "scan-rules.txt", rt.root, took.ReplaceAllString(out.String(), "<took>"))
}

// TestReportRules: filo report's Retention section counts the files with a policy set by rules, lists the files no
// rule could give one with the rules that tie on them, and names filo rules add in its next step (golden
// report-rules.txt).
func TestReportRules(t *testing.T) {
	rt := newRuleTest(t)
	bank := rt.in("bank")
	rt.filo(ExitOK, "", false, rule("add", bank, "*Statement*", "statements")...)
	rt.filo(ExitOK, "", false, rule("add", bank, "*2024*", "tax")...)
	rt.filo(ExitOK, "", false, rule("add", bank, "*bank*", "banking")...)
	rt.write("bank/new-2024-bank.pdf", "4")
	rt.filo(ExitOK, "", false, "scan")
	out := "$ filo report\n" + rt.filo(ExitOK, "", false, "report").stdout
	out = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllString(out, "<time>")
	out = strings.ReplaceAll(out, rt.root, "<root>") // the root first: it is inside the work directory
	out = strings.ReplaceAll(out, rt.work, "<work>")
	golden(t, "report-rules.txt", rt.root, out)
	rt.contains("report", out, "  - 4 with a policy set by directory rules (filo rules)",
		"  [!] 1 not given a policy: two rules match it equally\n    bank/new-2024-bank.pdf   rules of bank: *2024*, *bank*",
		"Next: filo export [DIR] -o FILE, then filo update FILE, or filo rules add --directory DIR --retention POLICY")
}
