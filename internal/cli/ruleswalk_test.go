package cli

import (
	"regexp"
	"strings"
	"testing"
)

// addedRuleID is a rule's random ID in the line that says it was added.
var addedRuleID = regexp.MustCompile(`added as rule [0-9a-f]{3,}\b`)

// arriveAndFile writes a file in inbox/, scans, files it by hand as filed (with its date and tags), and scans again.
func (rt ruleTest) arriveAndFile(name, filed, date string, tags ...string) {
	rt.t.Helper()
	rt.write("inbox/"+name, name)
	rt.filo(ExitOK, "", false, "scan")
	rt.moveFile("inbox/"+name, filed)
	rt.filo(ExitOK, "", false, "scan")
	rt.filo(ExitOK, "", false, "file", "set", rt.in(filed), "--file-date", date, "--retention", "statements", "-y")
	if len(tags) > 0 {
		rt.filo(ExitOK, "", false, append([]string{"tag", rt.in(filed)}, tags...)...)
	}
}

// TestRulesWalkGolden: the offer's e walks the rule's fields (docs/design/file-rules.md, "Editing"): the words
// chosen become named parts, followed into rename to, move to and the tags; then each field, and a tag added; the
// rule walked is offered again and accepted, and files the next file of the shape. filo rules set ID without flags
// walks a rule too, and the end of input changes nothing.
func TestRulesWalkGolden(t *testing.T) {
	rt := newRuleTest(t)
	rt.arriveAndFile("ABC British Gas Invoice 20261215.pdf", "bills/British Gas/2026-12-15 ABC British Gas Invoice.pdf",
		"2026-12-15", "sender:British Gas", "type:invoice")
	var out strings.Builder
	run := func(input string, args ...string) {
		r := rt.filo(ExitOK, input, true, args...)
		out.WriteString("$ filo " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	// e; the parts; their names; rename to, move to, file_date, covers, retention kept; covers asked; the tags kept;
	// a tag added; then the rule accepted.
	run("e\nx\n2-3, 4\nissuer\ntype\n\n\n\n?\n\n\n\nyear:{YYYY}\n\na\n", "rules", "apply")
	rt.fixRuleIDs()
	rt.write("inbox/ABC EDF Energy Bill 20261216.pdf", "edf")
	rt.filo(ExitOK, "", false, "scan")
	run("", "rules", "apply", "-y")
	run("", "rules")
	id := rt.ruleShortIDs()[0]
	// No parts; rename to kept; move to changed; the rest kept.
	run("\n\nbills/{issuer}/{YYYY}\n\n\n\n\n\n\n\n", "rules", "set", id)
	run("", "rules", "set", id)
	golden(t, "rules-walk.txt", rt.root, addedRuleID.ReplaceAllString(out.String(), "added as rule <id>"))
	if !rt.exists("bills/EDF Energy/2026-12-16 ABC EDF Energy Bill.pdf") {
		t.Error("the rule walked did not file the next file")
	}
}

// TestRulesSimilarGolden: an offer similar to a rule of its inbox is offered as that rule amended, or a new rule
// (docs/design/file-rules.md, "A similar rule"): a names the part and amends the rule, which then files a third
// sender's file; n makes the ordinary offer.
func TestRulesSimilarGolden(t *testing.T) {
	rt := newRuleTest(t)
	rt.arriveAndFile("EDF-Invoice_2026-12-01.pdf", "invoices/2026/2026-12-01 EDF Invoice.pdf", "2026-12-01",
		"sender:EDF", "type:invoice")
	rt.filo(ExitOK, "a\n", true, "rules", "apply")
	rt.fixRuleIDs()
	rt.arriveAndFile("British-Gas-Invoice_2026-12-15.pdf", "invoices/2026/2026-12-15 British-Gas Invoice.pdf",
		"2026-12-15", "sender:British Gas", "type:invoice")
	var out strings.Builder
	run := func(input string, args ...string) {
		r := rt.filo(ExitOK, input, true, args...)
		out.WriteString("$ filo " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	run("n\n", "rules", "apply") // the ordinary offer, then the end of input: nothing changes
	run("a\nissuer\n", "rules", "apply")
	run("", "rules")
	rt.write("inbox/Octopus-Energy-Invoice_2026-12-20.pdf", "octopus")
	rt.filo(ExitOK, "", false, "scan")
	run("", "rules", "apply", "-y")
	golden(t, "rules-similar.txt", rt.root, out.String())
	if !rt.exists("invoices/2026/2026-12-20 Octopus-Energy Invoice.pdf") {
		t.Error("the rule amended did not file a third sender's file")
	}
}
