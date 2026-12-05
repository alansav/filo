package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// filo retention (docs/design/named-retention-policies.md; slice 3): list, add, set, move, remove and show, with
// their questions. Files are put on policies through the CSV from filo export, as a person would.

// policyTest is a tree of bills on the policy bills (7y), one without a file_date, and a policy bils (a typo, no value)
// holding one file.
type policyTest struct{ *cliTest }

func newPolicyTest(t *testing.T) policyTest {
	t.Helper()
	ct := newCLITest(t)
	setNow(t, time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local))
	for _, rel := range []string{"bills/2015-06.pdf", "bills/2022-01.pdf", "bills/undated.pdf", "bils/x.pdf",
		"notes.txt"} {
		ct.write(rel, rel)
	}
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	ct.filo(ExitOK, "", false, "retention", "add", "bills", "7y")
	csv := filepath.Join(ct.work, "r.csv")
	ct.contains("export", ct.filo(ExitOK, "", false, "export", "-o", csv).stdout,
		"[!] 2 file_dates read from the file name, marked !: remove the ! from each one you accept\n")
	// 2015-06.pdf: until 2022-06-30 (past); 2022-01.pdf: until 2029-01-31; undated.pdf: forever for now.
	editCSV(t, csv, accepting(setRetention(map[string]string{"2015-06.pdf": "bills", "2022-01.pdf": "bills",
		"undated.pdf": "forever", "x.pdf": "bils"})))
	ct.filo(ExitOK, "y\n", true, "update", csv)
	return policyTest{ct}
}

// TestRetentionAdd: A4, and adding with and without a value.
func TestRetentionAdd(t *testing.T) {
	p := newPolicyTest(t)
	p.contains("add", p.filo(ExitOK, "", false, "retention", "add", "Payslips", "forever").stdout,
		"Added   payslips . forever")
	p.contains("add without a value", p.filo(ExitOK, "", false, "retention", "add", "tax").stdout,
		"Added   tax . no value")
	p.contains("exists", p.filo(ExitError, "", false, "retention", "add", "BILLS", "10y").stderr,
		"bills: a policy of that name exists already (filo retention set bills VALUE changes it)")
	p.contains("forever", p.filo(ExitError, "", false, "retention", "add", "forever").stderr, "not forever")
	p.contains("a period", p.filo(ExitError, "", false, "retention", "add", "7y").stderr, "starting with a letter")
	p.contains("a bad value", p.filo(ExitError, "", false, "retention", "add", "x", "7q").stderr,
		`"7q" is not a policy value`)
	p.contains("a name as a value", p.filo(ExitError, "", false, "retention", "add", "x", "bills").stderr,
		`"bills" is not a policy value`)
}

// TestRetentionList: E1 and E2's flags: a policy with no value, a date that has passed, files without a file_date.
func TestRetentionList(t *testing.T) {
	p := newPolicyTest(t)
	p.filo(ExitOK, "", false, "retention", "add", "last-year", "2025-12-31")
	out := p.filo(ExitOK, "", false, "retention").stdout
	p.contains("list", out, "Policies   3 . 2 need attention", "bills       7y           from each file's file_date",
		"2 files", "bils        no value", "1 file   [!] needs a retention",
		"last-year   2025-12-31", "0 files   [!] passed: set a new date, or remove it")

	// undated.pdf goes on bills (as forever first, then bills: its file_date is blank, so the CSV refuses that) --
	// it reaches "needs a file_date" through a change of the policy: forever, then 7y.
	p.filo(ExitOK, "", false, "retention", "set", "bills", "forever", "-y")
	csv := filepath.Join(p.work, "r2.csv")
	p.filo(ExitOK, "", false, "export", "-o", csv)
	editCSV(t, csv, setRetention(map[string]string{"undated.pdf": "bills"}))
	p.filo(ExitOK, "", false, "update", csv)
	p.filo(ExitOK, "", false, "retention", "set", "bills", "7y", "-y")
	p.contains("without a file_date", p.filo(ExitOK, "", false, "retention").stdout,
		"3 files   [!] 1 without a file_date")

	p.contains("empty", newEmptyPolicies(t), "Policies   none yet",
		"Next: filo retention add NAME VALUE, or type a policy name in the retention column of a CSV from filo export")
}

func newEmptyPolicies(t *testing.T) string {
	ct := newCLITest(t)
	return ct.filo(ExitOK, "", false, "retention").stdout
}

// TestRetentionSet: C1-C4: lengthen without a question; shorten with none newly past without one; shorten putting
// files past their date asks (yes, no, no terminal, -y); a period for files without a file_date asks.
func TestRetentionSet(t *testing.T) {
	p := newPolicyTest(t)
	out := p.filo(ExitOK, "", false, "retention", "set", "bills", "10y").stdout
	p.contains("lengthen", out, "Done   bills is 10y . 2 files updated")
	p.lacks("lengthen", out, "?")

	p.contains("shorten, none newly past", p.filo(ExitOK, "", false, "retention", "set", "bills", "5y").stdout,
		"Done   bills is 5y . 2 files updated")

	// 3y puts 2022-01.pdf (2025-01-31) past its date.
	p.contains("no terminal", p.filo(ExitOK, "", false, "retention", "set", "bills", "3y").stdout,
		"Shorten bills   5y -> 3y . 2 files", "[!] 1 file would be past its retention:", "2022-01-31",
		"2025-01-31", "bills/2022-01.pdf",
		"Nothing changed: there is no terminal to ask in. Run it in a terminal, or pass -y.")
	p.contains("declined", p.filo(ExitOK, "n\n", true, "retention", "set", "bills", "3y").stdout,
		"Shorten bills for 2 files, putting 1 past its retention? [y/N]", "Nothing changed.")
	p.contains("still 5y", p.filo(ExitOK, "", false, "retention").stdout, "bills   5y")
	out = p.filo(ExitOK, "y\n", true, "retention", "set", "bills", "3y").stdout
	p.contains("confirmed", out, "Done   bills is 3y . 2 files updated . 1 past its retention", "Next: filo dispose")
	p.contains("-y", p.filo(ExitOK, "", false, "retention", "set", "bills", "2y", "-y").stdout,
		"Done   bills is 2y")

	// C4: a period for a file without a file_date, from a date policy.
	p.filo(ExitOK, "", false, "retention", "set", "bils", "2030-12-31")
	csv := filepath.Join(p.work, "r2.csv")
	p.filo(ExitOK, "", false, "export", "-o", csv)
	editCSV(t, csv, setRetention(map[string]string{"undated.pdf": "bils"}))
	p.filo(ExitOK, "", false, "update", csv)
	out = p.filo(ExitOK, "", false, "retention", "set", "bils", "7y").stdout
	p.contains("to a period", out, "[!] 2 files have no file_date to count 7y from: they would need one",
		"bils/x.pdf", "bills/undated.pdf", "Nothing changed: there is no terminal to ask in")
	out = p.filo(ExitOK, "y\n", true, "retention", "set", "bils", "7y").stdout
	p.contains("to a period, confirmed", out, "Change bils for 2 files, leaving 2 without a file_date? [y/N]",
		"Done   bils is 7y . 2 files updated . 2 need a file_date")

	p.contains("unknown", p.filo(ExitError, "", false, "retention", "set", "nope", "1y").stderr,
		"nope: no such policy (filo retention lists them)")
	p.contains("unchanged", p.filo(ExitOK, "", false, "retention", "set", "bils", "7y").stdout,
		"Unchanged   bils is 7y already")
}

// TestRetentionMoveRemove: D1, D2: a rename into a new name, a merge into an existing policy, and removing a policy in
// use (refused) and unused.
func TestRetentionMoveRemove(t *testing.T) {
	p := newPolicyTest(t)
	p.contains("in use", p.filo(ExitError, "", false, "retention", "remove", "bils").stderr,
		"bils is used by 1 file: rename it into another policy first (filo retention rename bils NAME)")
	p.contains("rename, no terminal", p.filo(ExitOK, "", false, "retention", "rename", "bils", "bilz").stdout,
		"Nothing changed: there is no terminal to ask in")
	p.contains("rename", p.filo(ExitOK, "y\n", true, "retention", "rename", "bils", "bilz").stdout,
		"Rename bils to bilz (1 file)? [y/N]", "Done   renamed bils to bilz")
	out := p.filo(ExitOK, "y\n", true, "retention", "rename", "bilz", "bills").stdout
	p.contains("merge", out, "Move 1 file from bilz to bills (7y)? [y/N]", "Done   moved 1 file to bills",
		"Next: filo retention remove bilz")
	p.contains("removed", p.filo(ExitOK, "", false, "retention", "remove", "bilz").stdout, "Removed   bilz")
	p.contains("gone", p.filo(ExitOK, "", false, "retention").stdout, "Policies   1")
	p.contains("-y", p.filo(ExitOK, "", false, "retention", "rename", "bills", "invoices", "-y").stdout,
		"Done   renamed bills to invoices")

	// A policy only a rule uses is refused for its rule, not as used by 0 files.
	p.filo(ExitOK, "", false, "retention", "add", "tax", "10y")
	p.filo(ExitOK, "", false, "rules", "add", "--directory", filepath.Join(p.root, "bils"), "--retention", "tax")
	p.contains("used by a rule", p.filo(ExitError, "", false, "retention", "remove", "tax").stderr,
		"filo: tax is used by 1 rule: policy in use (filo rules lists them)\n")
}

// TestRetentionShow: a policy's value and files, those that need a file_date first.
func TestRetentionShow(t *testing.T) {
	p := newPolicyTest(t)
	out := p.filo(ExitOK, "", false, "retention", "info", "bills").stdout
	p.contains("show", out, "Policy bills   7y from each file's file_date . 2 files", "file_date    until",
		"2015-06-30   2022-06-30   bills/2015-06.pdf", "2022-01-31   2029-01-31   bills/2022-01.pdf",
		"Next: filo retention set bills VALUE to change it for all of them")
	if i, j := strings.Index(out, "2015-06.pdf"), strings.Index(out, "2022-01.pdf"); i > j {
		t.Errorf("show is not ordered by path:\n%s", out)
	}
	p.contains("unknown", p.filo(ExitError, "", false, "retention", "info", "nope").stderr, "no such policy")
}

// TestRetentionUsage: the subcommands' arguments.
func TestRetentionUsage(t *testing.T) {
	ct := newCLITest(t)
	for _, args := range [][]string{{"retention", "add"}, {"retention", "add", "a", "1y", "x"}, {"retention", "set", "a"},
		{"retention", "rename", "a"}, {"retention", "remove"}, {"retention", "info"}, {"retention", "frob"},
		{"retention", "list", "x"}} {
		ct.filo(ExitUsage, "", false, args...)
	}
	ct.contains("-h", ct.filo(ExitOK, "", false, "retention", "-h").stdout, "filo retention set NAME VALUE")
}

// TestRetentionGolden: a session of filo retention, in plain text.
func TestRetentionGolden(t *testing.T) {
	p := newPolicyTest(t)
	var out string
	run := func(stdin string, terminal bool, args ...string) {
		out += "$ filo " + strings.Join(args, " ") + "\n\n" + p.filo(ExitOK, stdin, terminal, args...).stdout + "\n"
	}
	run("", false, "retention", "add", "last-year", "2025-12-31")
	run("", false, "retention")
	run("", false, "retention", "info", "bills")
	run("y\n", true, "retention", "set", "bills", "3y")
	run("y\n", true, "retention", "rename", "bils", "bills")
	run("", false, "retention", "remove", "bils")
	run("", false, "retention")
	golden(t, "retention.txt", p.root, out)
}

// TestRetentionReviewFindings: the cases found in the code review of slice 3 (2026-11-16).
func TestRetentionReviewFindings(t *testing.T) {
	t.Run("a move onto the same policy is refused", func(t *testing.T) {
		p := newPolicyTest(t)
		p.contains("same", p.filo(ExitError, "", false, "retention", "rename", "bills", "BILLS").stderr,
			"bills and BILLS are the same policy")
	})

	t.Run("a cut list offers l before the question", func(t *testing.T) {
		ct := newCLITest(t)
		setNow(t, time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local))
		names := map[string]string{}
		for m := 1; m <= 12; m++ {
			name := fmt.Sprintf("2020-%02d.pdf", m)
			ct.write("bills/"+name, name)
			names[name] = "bills"
		}
		ct.filo(ExitOK, "", false, "roots", "add", ct.root)
		ct.filo(ExitOK, "", false, "retention", "add", "bills", "7y")
		csv := filepath.Join(ct.work, "r.csv")
		ct.filo(ExitOK, "", false, "export", "-o", csv)
		editCSV(t, csv, accepting(setRetention(names)))
		ct.filo(ExitOK, "", false, "update", csv)
		out := ct.filo(ExitOK, "l\nn\n", true, "retention", "set", "bills", "1y").stdout
		ct.contains("cut", out, "[!] 12 files would be past their retention:", "... 2 more files",
			"Shorten bills for 12 files, putting 12 past their retention? [y/N/l]", "bills/2020-12.pdf",
			"Nothing changed.")
		if strings.Count(out, "bills/2020-12.pdf") != 1 || strings.Count(out, "bills/2020-01.pdf") != 2 {
			t.Errorf("l should show the whole list once more:\n%s", out)
		}
	})

	t.Run("a merge into a policy with no value says the files lose their keep_until", func(t *testing.T) {
		p := newPolicyTest(t)
		p.filo(ExitOK, "", false, "retention", "add", "tax")
		out := p.filo(ExitOK, "y\n", true, "retention", "rename", "bills", "tax").stdout
		p.contains("merge", out, "[!] 2 files would lose their keep_until: tax has no value yet, so they would "+
			"need a retention", "Move 2 files from bills to tax (no value)? [y/N]", "Done   moved 2 files to tax")
	})
}

// TestReportPolicies: the report says how many policies there are and how many need attention, and which policies'
// files need a file_date (slice 4). With no policies it says nothing about them.
func TestReportPolicies(t *testing.T) {
	p := newPolicyTest(t)
	p.filo(ExitOK, "", false, "retention", "set", "bills", "forever", "-y")
	csv := filepath.Join(p.work, "r2.csv")
	p.filo(ExitOK, "", false, "export", "-o", csv)
	editCSV(t, csv, setRetention(map[string]string{"undated.pdf": "bills"}))
	p.filo(ExitOK, "", false, "update", csv)
	p.filo(ExitOK, "", false, "retention", "set", "bills", "7y", "-y")
	out := p.filo(ExitOK, "", false, "report").stdout
	p.contains("report", out, "(no file_date for their policy 1, no retention 2)",
		"[!] 1 file needs a file_date: its policy counts from it (bills, 7y)",
		"[!] 2 policies, 2 need attention (filo retention)")

	ct := newCLITest(t)
	ct.write("a.txt", "a")
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	ct.lacks("no policies", ct.filo(ExitOK, "", false, "report").stdout, "polic")
}

// TestReportPoliciesReviewFindings: the cases found in the code review of slice 4 (2026-11-16).
func TestReportPoliciesReviewFindings(t *testing.T) {
	t.Run("the policies line with no files, marked by whether one needs attention", func(t *testing.T) {
		ct := newCLITest(t)
		ct.filo(ExitOK, "", false, "retention", "add", "bils")
		ct.contains("no files", ct.filo(ExitOK, "", false, "report").stdout, "Retention   none",
			"[!] 1 policy, 1 needs attention (filo retention)")
		ct.filo(ExitOK, "", false, "retention", "set", "bils", "7y")
		ct.contains("none needs attention", ct.filo(ExitOK, "", false, "report").stdout,
			"- 1 policy (filo retention)")
	})

	t.Run("the policies named are those of the files counted", func(t *testing.T) {
		p := newPolicyTest(t)
		// undated.pdf on bills (forever, then 7y): needs a file_date. x.pdf on bils (7y): needs one too, but is
		// made unreadable, so it counts as unreadable and bils is not named.
		p.filo(ExitOK, "", false, "retention", "set", "bills", "forever", "-y")
		csv := filepath.Join(p.work, "r2.csv")
		p.filo(ExitOK, "", false, "export", "-o", csv)
		editCSV(t, csv, setRetention(map[string]string{"undated.pdf": "bills"}))
		p.filo(ExitOK, "", false, "update", csv)
		p.filo(ExitOK, "", false, "retention", "set", "bills", "7y", "-y")
		p.filo(ExitOK, "", false, "retention", "set", "bils", "7y", "-y")
		if err := os.Chmod(p.in("bils/x.pdf"), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(p.in("bils/x.pdf"), 0o644) })
		p.filo(ExitOK, "", false, "scan")
		out := p.filo(ExitOK, "", false, "report").stdout
		p.contains("report", out, "[!] 1 file needs a file_date: its policy counts from it (bills, 7y)")
		p.lacks("report", out, "bils, 7y")
	})

	t.Run("a question names both what it puts past and what it leaves without a file_date", func(t *testing.T) {
		p := newPolicyTest(t)
		p.filo(ExitOK, "", false, "retention", "set", "bils", "2030-12-31")
		csv := filepath.Join(p.work, "r2.csv")
		p.filo(ExitOK, "", false, "export", "-o", csv)
		editCSV(t, csv, setRetention(map[string]string{"2022-01.pdf": "bils"}))
		p.filo(ExitOK, "", false, "update", csv)
		// bils: x.pdf (no file_date) and 2022-01.pdf (2022-01-31); 1y puts 2022-01.pdf past and x.pdf without one.
		p.contains("both", p.filo(ExitOK, "n\n", true, "retention", "set", "bils", "1y").stdout,
			"Shorten bils for 2 files, putting 1 past its retention and leaving 1 without a file_date? [y/N]")
	})
}
