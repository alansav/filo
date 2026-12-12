package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// moveFile moves a file under the root by hand, as the person filing it would, making the directories it needs.
func (c *cliTest) moveFile(from, to string) {
	c.t.Helper()
	if err := os.MkdirAll(filepath.Dir(c.in(to)), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Rename(c.in(from), c.in(to)); err != nil {
		c.t.Fatal(err)
	}
}

// newApplyTest is a root where files arrived in inbox/ after its first scan and were filed by hand: a dated bill
// (given its date, a policy and tags), statement.pdf twice (to two names), and a.pdf once, which offers nothing.
func newApplyTest(t *testing.T) ruleTest {
	t.Helper()
	rt := newRuleTest(t)
	arrive := func(name, content, filed string) {
		t.Helper()
		rt.write("inbox/"+name, content)
		rt.filo(ExitOK, "", false, "scan")
		rt.moveFile("inbox/"+name, filed)
		rt.filo(ExitOK, "", false, "scan")
	}
	bill := "received/2026/10/2026-10-03 Acme Energy Bill.pdf"
	arrive("Acme Energy Bill 03.10.2026.pdf", "bill", bill)
	rt.filo(ExitOK, "", false, "file", "set", rt.in(bill), "--file-date", "2026-10-03", "--retention", "statements",
		"-y")
	rt.filo(ExitOK, "", false, "tag", rt.in(bill), "sender:Acme Energy", "type:bill")
	arrive("statement.pdf", "s1", "statements/st-1.pdf")
	arrive("statement.pdf", "s2", "statements/st-2.pdf")
	arrive("a.pdf", "a", "b.pdf")
	return rt
}

// TestRulesApplyGolden: filo rules apply shows the offers learned from the files filed by hand: with --dry-run, -y
// or no terminal it asks nothing and changes nothing; with DIR, only the inboxes at or under DIR
// (docs/design/file-rules.md, "Learning").
func TestRulesApplyGolden(t *testing.T) {
	rt := newApplyTest(t)
	var out strings.Builder
	run := func(args ...string) {
		r := rt.filo(ExitOK, "", false, append([]string{"rules", "apply"}, args...)...)
		out.WriteString("$ filo rules apply " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	run("--dry-run")
	run("-y")
	run()
	run(rt.in("received"))
	golden(t, "rules-apply.txt", rt.root, out.String())
	if r := rt.filo(ExitOK, "", false, "rules"); strings.Contains(r.stdout, "Filing rules") {
		t.Errorf("an offer was accepted without being asked:\n%s", r.stdout)
	}
}

// TestRulesApplyAnswers: at a terminal each offer is asked about: an unknown answer asks again, a accepts it (the
// rule listed by filo rules), Enter declines it (not offered again); the end of input stops the run, the offers
// left made again next time; o opens the latest example where there is a display, and is not offered where there
// is not; -y and --dry-run are only for apply among the rules commands that take them.
func TestRulesApplyAnswers(t *testing.T) {
	rt := newApplyTest(t)
	question := "Accept, edit or decline? [a/e/D] "
	r := rt.filo(ExitOK, "", true, "rules", "apply")
	rt.contains("the end of input", r.stdout, "[1/2]  New rule . files arriving in inbox/ . learned from 1 file",
		question, "Stopped: the offers left are made again next time.")
	rt.lacks("the end of input", r.stdout, "declined", "[2/2]")

	// o: xdg-open is started on the latest example, then the question is asked again.
	bin := t.TempDir()
	log := filepath.Join(bin, "opened")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > " + log + ".tmp && mv " + log + ".tmp " + log + "\n"
	if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rt.env["DISPLAY"], rt.env["PATH"] = ":0", bin
	r = rt.filo(ExitOK, "o\n", true, "rules", "apply")
	rt.contains("open", r.stdout, "Accept, edit, open or decline? [a/e/o/D] ")
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(log)
		if err == nil {
			if want := rt.in("received/2026/10/2026-10-03 Acme Energy Bill.pdf"); string(b) != want {
				t.Errorf("opened %q, want %q", b, want)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("o did not open the example")
		}
		time.Sleep(10 * time.Millisecond)
	}
	delete(rt.env, "DISPLAY")
	delete(rt.env, "PATH")

	r = rt.filo(ExitOK, "x\na\n\n", true, "rules", "apply")
	if n := strings.Count(r.stdout, question); n != 3 {
		t.Errorf("asked %d times, want 3 (once again after x):\n%s", n, r.stdout)
	}
	rt.contains("answers", r.stdout, "answer a (accept), e (edit) or d (decline)", "declined: not offered again",
		"Done   1 rule added . 1 offer declined", "Next: filo rules lists them")
	if !regexp.MustCompile(`\[ok\] added as rule [0-9a-f]{3,}\n`).MatchString(r.stdout) {
		t.Errorf("no rule added:\n%s", r.stdout)
	}
	r = rt.filo(ExitOK, "", false, "rules")
	rt.contains("filo rules", r.stdout, "Acme Energy Bill {date}.pdf", "rename to {YYYY}-{MM}-{DD} Acme Energy Bill.pdf",
		"move to received/{YYYY}/{MM}/", "file_date from the date in the name", "retention statements (7y)",
		"tags sender:Acme Energy, type:bill")
	r = rt.filo(ExitOK, "", true, "rules", "apply")
	rt.contains("after the answers", r.stdout, "Nothing to offer")

	for _, args := range [][]string{{"rules", "-y"}, {"rules", "set", "-y"}} {
		r := rt.filo(ExitUsage, "", false, args...)
		rt.contains("-y elsewhere", r.stderr, "-y is for rules apply")
	}
}

// TestInboxWaitingLine: once an inbox has a rule, filo scan and filo report show its waiting line: the files its
// rules match, and those none does; nothing while no file waits.
func TestInboxWaitingLine(t *testing.T) {
	rt := newApplyTest(t)
	rt.filo(ExitOK, "a\n", true, "rules", "apply")
	r := rt.filo(ExitOK, "", false, "scan")
	rt.lacks("nothing waiting", r.stdout, "inbox/:")
	rt.write("inbox/Acme Energy Bill 05.11.2026.pdf", "bill 2")
	rt.write("inbox/unknown.pdf", "?")
	rt.write("inbox/sub/deeper.pdf", "deeper")
	line := "[!] inbox/: 1 to file, 1 no rule matches, the oldest under a day (filo rules apply)"
	r = rt.filo(ExitOK, "", false, "scan")
	rt.contains("scan", r.stdout, line)
	r = rt.filo(ExitOK, "", false, "scan", rt.in("inbox"))
	rt.contains("scan of the inbox", r.stdout, line)
	r = rt.filo(ExitOK, "", false, "scan", rt.in("received"))
	rt.lacks("scan elsewhere", r.stdout, "inbox/:")
	r = rt.filo(ExitOK, "", false, "report")
	rt.contains("report", r.stdout, line)
}

// newFilingTest is newApplyTest with both offers accepted (the bill's rule, and statement.pdf's, which asks its new
// name), and three files arrived in inbox/ since: a bill, a statement, and a bill whose date is not one.
func newFilingTest(t *testing.T) ruleTest {
	t.Helper()
	rt := newApplyTest(t)
	rt.filo(ExitOK, "a\na\n", true, "rules", "apply")
	rt.write("inbox/Acme Energy Bill 05.11.2026.pdf", "bill 2")
	rt.write("inbox/statement.pdf", "s3")
	rt.write("inbox/Acme Energy Bill 31.02.2026.pdf", "bill 3")
	rt.filo(ExitOK, "", false, "scan")
	return rt
}

// TestRulesApplyFilingGolden: filo rules apply files the files waiting in the inboxes: --dry-run shows what each
// would get; -y files each as far as its rule says (the bill moved, given its date, retention and tags; the
// statement left in the inbox with its new name waiting); a file whose date is not one is reported, and stays;
// the next run in a terminal asks the question waiting, and the answer moves the file (docs/design/file-rules.md,
// "Filing").
func TestRulesApplyFilingGolden(t *testing.T) {
	rt := newFilingTest(t)
	var out strings.Builder
	run := func(input string, tty bool, args ...string) {
		r := rt.filo(ExitOK, input, tty, append([]string{"rules", "apply"}, args...)...)
		out.WriteString("$ filo rules apply " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	run("", false, "--dry-run")
	run("", false, "-y")
	run("st-3.pdf\n", true)
	// A rule's ID is random: shown as <id>.
	golden(t, "rules-apply-filing.txt", rt.root, regexp.MustCompile(`rule [0-9a-f]{3,}\b`).ReplaceAllString(out.String(),
		"rule <id>"))
	for rel, want := range map[string]bool{
		"received/2026/11/2026-11-05 Acme Energy Bill.pdf": true, "inbox/Acme Energy Bill 05.11.2026.pdf": false,
		"statements/st-3.pdf": true, "inbox/statement.pdf": false, "inbox/Acme Energy Bill 31.02.2026.pdf": true,
	} {
		if _, err := os.Stat(rt.in(rel)); (err == nil) != want {
			t.Errorf("%s: there %v, want %v", rel, err == nil, want)
		}
	}
	r := rt.filo(ExitOK, "", false, "info", rt.in("received/2026/11/2026-11-05 Acme Energy Bill.pdf"))
	rt.contains("the filed bill", r.stdout, "2026-11-05", "statements (7y)", "sender:Acme Energy", "type:bill",
		"by filo rules apply")
}

// TestRulesApplyDryRunWinsOverYes: filo rules apply --dry-run -y files nothing: the inbox is as it was, and the
// run says nothing changed.
func TestRulesApplyDryRunWinsOverYes(t *testing.T) {
	rt := newFilingTest(t)
	r := rt.filo(ExitOK, "", false, "rules", "apply", "--dry-run", "-y")
	rt.contains("dry run", r.stdout, "Dry run: nothing changed")
	for _, rel := range []string{"inbox/Acme Energy Bill 05.11.2026.pdf", "inbox/statement.pdf"} {
		if _, err := os.Stat(rt.in(rel)); err != nil {
			t.Errorf("%s left in the inbox: %v", rel, err)
		}
	}
	if _, err := os.Stat(rt.in("received/2026/11/2026-11-05 Acme Energy Bill.pdf")); err == nil {
		t.Error("the bill filed by a dry run")
	}
	r = rt.filo(ExitOK, "", false, "rules", "apply", "--dry-run")
	rt.contains("still to file", r.stdout, "2 files to file")
}

// TestRulesApplyFileIt: at a terminal each file is asked about: an answer that is not a value of its field says why
// and asks again; n leaves the file in the inbox, asked again next time; y files it; the end of input stops the run.
func TestRulesApplyFileIt(t *testing.T) {
	rt := newFilingTest(t)
	r := rt.filo(ExitOK, "\n", true, "rules", "apply")
	rt.contains("Enter", r.stdout, "[1/2]  inbox/Acme Energy Bill 05.11.2026.pdf . rule ",
		"to         received/2026/11/2026-11-05 Acme Energy Bill.pdf", "File it? yes or no [y/N] ",
		"left in the inbox: asked again next time", "Stopped: the files left are filed next time")
	r = rt.filo(ExitOK, "y\nst/3.pdf\nst-3.pdf\nn\n", true, "rules", "apply")
	rt.contains("answers", r.stdout, "filed as received/2026/11/2026-11-05 Acme Energy Bill.pdf",
		"rename to: the new name (Enter leaves it waiting)", `"st/3.pdf" is not a file name`,
		"Done   1 file filed . 1 left in the inbox",
		"[!] inbox/: 1 to file, 1 that cannot be filed, the oldest under a day")
	if n := strings.Count(r.stdout, "rename to: the new name"); n != 2 {
		t.Errorf("rename to asked %d times, want 2:\n%s", n, r.stdout)
	}
	if _, err := os.Stat(rt.in("inbox/statement.pdf")); err != nil {
		t.Errorf("the statement left in the inbox: %v", err)
	}
	r = rt.filo(ExitOK, "\ny\n", true, "rules", "apply")
	rt.contains("left waiting", r.stdout, "waiting: rename to, move to", "Done   0 files filed . 1 waiting for an answer")
	r = rt.filo(ExitOK, "", false, "rules", "apply")
	rt.contains("no terminal", r.stdout, "1 file waiting for an answer", "Nothing asked")
}

// TestRulesApplyMovedDestination: when the files a rule filed were all moved to one new place, rules apply offers
// its move to with the new start, the parts kept: shown only by --dry-run and -y; n leaves the rule and asks again
// next time; y changes it, and the next file goes there.
func TestRulesApplyMovedDestination(t *testing.T) {
	ct := newCLITest(t)
	ct.write("inbox/keep.txt", "k")
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	ct.write("inbox/Acme 03.10.2026.pdf", "a")
	ct.write("inbox/Acme 05.11.2025.pdf", "b")
	ct.filo(ExitOK, "", false, "scan")
	ct.filo(ExitOK, "", false, "rules", "add", "--directory", ct.in("inbox"), "--matches", "Acme {date:DD.MM.YYYY}.pdf",
		"--file-date", "name", "--move-to", "Bills/{YYYY}")
	ct.filo(ExitOK, "", false, "rules", "apply", "-y")
	if err := os.MkdirAll(ct.in("Archive"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(ct.in("Bills"), ct.in("Archive/Bills")); err != nil {
		t.Fatal(err)
	}
	ct.filo(ExitOK, "", false, "scan")
	for _, flag := range []string{"--dry-run", "-y"} {
		r := ct.filo(ExitOK, "", false, "rules", "apply", flag)
		ct.contains(flag, r.stdout, "Moved", "the files it filed were all moved", "move to  Bills/{YYYY}/",
			"now at   Archive/Bills/{YYYY}/", "othing changed")
		if strings.Contains(r.stdout, "Nothing to offer") {
			t.Errorf("%s: says nothing to offer before the moved offer:\n%s", flag, r.stdout)
		}
	}
	r := ct.filo(ExitOK, "n\n", true, "rules", "apply")
	ct.contains("n", r.stdout, "Change move to? yes or no [y/N] ", "left as it is")
	ct.write("inbox/Acme 01.02.2027.pdf", "c")
	ct.filo(ExitOK, "", false, "scan")
	r = ct.filo(ExitOK, "y\ny\n", true, "rules", "apply")
	ct.contains("y", r.stdout, "changed: move to Archive/Bills/{YYYY}/")
	if !ct.exists("Archive/Bills/2027/Acme 01.02.2027.pdf") {
		t.Errorf("the next file was not filed in the new place:\n%s", r.stdout)
	}
	r = ct.filo(ExitOK, "", false, "rules", "apply", "--dry-run")
	if strings.Contains(r.stdout, "]  Moved") {
		t.Errorf("offered again after the change:\n%s", r.stdout)
	}
}
