package cli

import (
	"strings"
	"testing"
	"time"
)

// filo triggers (docs/design/triggers.md): list, add and info, then set, rename and remove with their questions.
// Files are given their trigger with filo file set, as a person would.

// triggerTest is a tree of car papers on the trigger prius-sold (one with no retention, one kept 7y, one a year after
// it), and a trigger terms-v2 with no description and no files, made on 2026-12-06.
type triggerTest struct{ *cliTest }

func newTriggerTest(t *testing.T) triggerTest {
	t.Helper()
	ct := newCLITest(t)
	setNow(t, time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local))
	for _, rel := range []string{"car/v5c.pdf", "car/insurance.pdf", "car/service.pdf", "notes.txt"} {
		ct.write(rel, rel)
	}
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	ct.filo(ExitOK, "", false, "triggers", "add", "prius-sold", "--description",
		"when the DVLA confirms the Prius is no longer mine", "--next", "2026-12-01")
	ct.filo(ExitOK, "", false, "file", "set", ct.in("car/v5c.pdf"), "--trigger", "prius-sold")
	ct.filo(ExitOK, "", false, "file", "set", ct.in("car/insurance.pdf"), "--file-date", "2026-01-15",
		"--retention", "7y", "--trigger", "prius-sold")
	ct.filo(ExitOK, "", false, "file", "set", ct.in("car/service.pdf"), "--retention", "forever", "--trigger",
		"1y after prius-sold")
	ct.filo(ExitOK, "", false, "triggers", "add", "terms-v2")
	return triggerTest{ct}
}

// TestTriggersAdd: A3, and the defaults: review every 3m, the next review the review period from today, or the date
// or period given.
func TestTriggersAdd(t *testing.T) {
	tt := newTriggerTest(t)
	tt.contains("defaults", tt.filo(ExitOK, "", false, "triggers", "add", "Boiler-Replaced").stdout,
		"Added   boiler-replaced . waiting . review every 3m . next on 2027-03-06",
		"Next: filo triggers set boiler-replaced --description TEXT, to say what it waits for")
	out := tt.filo(ExitOK, "", false, "triggers", "add", "lease-ends", "--review", "1Y", "--next", "6w",
		"--description", "the flat's lease").stdout
	tt.contains("given", out, "Added   lease-ends . waiting . review every 1y . next on 2027-01-17")
	tt.lacks("given", out, "Next:")
	tt.contains("exists", tt.filo(ExitError, "", false, "triggers", "add", "PRIUS-SOLD").stderr,
		"prius-sold: a trigger of that name exists already (filo triggers set prius-sold changes it)")
	tt.contains("a period", tt.filo(ExitError, "", false, "triggers", "add", "7y").stderr, "starting with a letter")
	tt.contains("a bad review", tt.filo(ExitError, "", false, "triggers", "add", "x", "--review", "soon").stderr,
		`"soon" is not a period`)
	tt.contains("a bad next", tt.filo(ExitError, "", false, "triggers", "add", "x", "--next", "soon").stderr,
		`"soon" is not a date or a period`)
}

// TestTriggersList: D1's flag in the list, the flag for no description, and D2's filters.
func TestTriggersList(t *testing.T) {
	tt := newTriggerTest(t)
	out := tt.filo(ExitOK, "", false, "triggers").stdout
	tt.contains("list", out, "Triggers   2 . 2 need attention",
		"prius-sold   waiting   review on 2026-12-01   3 files   [!] due: has it happened?",
		"terms-v2     waiting   review on 2027-03-06   0 files   [!] no description",
		"Next: has prius-sold happened? filo triggers set prius-sold --fired DATE, or if not yet, "+
			"filo triggers set prius-sold --next 3m")
	tt.contains("due", tt.filo(ExitOK, "", false, "triggers", "--due").stdout, "Triggers   1 due . 2 in all",
		"prius-sold")
	tt.lacks("due", tt.filo(ExitOK, "", false, "triggers", "--due").stdout, "terms-v2")
	tt.contains("waiting", tt.filo(ExitOK, "", false, "triggers", "--waiting").stdout,
		"Triggers   2 waiting . 2 in all")
	tt.contains("none fired", tt.filo(ExitOK, "", false, "triggers", "--fired").stdout,
		"Triggers   none fired . 2 in all")
	tt.contains("due or fired", tt.filo(ExitOK, "", false, "triggers", "--due", "--fired").stdout,
		"Triggers   1 due or fired . 2 in all")
	tt.contains("empty", newCLITest(t).filo(ExitOK, "", false, "triggers").stdout, "Triggers   none yet",
		"Next: filo triggers add NAME, or type a trigger's name in the trigger column of a CSV from filo export")
}

// TestTriggersInfo: a trigger's fields and its files, each with its cell, retention and until.
func TestTriggersInfo(t *testing.T) {
	tt := newTriggerTest(t)
	out := tt.filo(ExitOK, "", false, "triggers", "info", "Prius-Sold").stdout
	tt.contains("info", out, "Trigger prius-sold   waiting . 3 files . "+tt.root,
		"description  when the DVLA confirms the Prius is no longer mine",
		"next review  2026-12-01   every 3m   [!] due: has it happened?",
		"trigger               retention   until",
		"prius-sold            7y          2033-01-15         car/insurance.pdf",
		"1y after prius-sold   forever     after prius-sold   car/service.pdf",
		"prius-sold                        after prius-sold   car/v5c.pdf")
	out = tt.filo(ExitOK, "", false, "triggers", "info", "terms-v2").stdout
	tt.contains("no files", out, "Trigger terms-v2   waiting . 0 files", "description  [!] no description",
		"Next: filo triggers set terms-v2 --fired DATE when it happens")
	tt.contains("none", tt.filo(ExitError, "", false, "triggers", "info", "nope").stderr,
		"nope: no such trigger (filo triggers lists them)")
}

// TestTriggersUsage: wrong arguments and flags given to the wrong subcommand are usage errors.
func TestTriggersUsage(t *testing.T) {
	ct := newCLITest(t)
	for _, args := range [][]string{{"triggers", "x"}, {"triggers", "add"}, {"triggers", "add", "a", "b"},
		{"triggers", "info"}, {"triggers", "--next", "3m"}, {"triggers", "add", "a", "--fired"},
		{"triggers", "info", "a", "--due"}} {
		ct.filo(ExitUsage, "", false, args...)
	}
	ct.contains("-h", ct.filo(ExitOK, "", false, "triggers", "-h").stdout, "filo triggers add NAME")
}

// TestTriggersGolden: a session of filo triggers, in plain text.
func TestTriggersGolden(t *testing.T) {
	tt := newTriggerTest(t)
	var out string
	run := func(stdin string, terminal bool, args ...string) {
		out += "$ filo " + strings.Join(args, " ") + "\n\n" + tt.filo(ExitOK, stdin, terminal, args...).stdout + "\n"
	}
	run("", false, "triggers", "add", "lease-ends", "--review", "1y")
	run("", false, "triggers")
	run("", false, "triggers", "info", "prius-sold")
	golden(t, "triggers.txt", tt.root, out)
}
