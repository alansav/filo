package cli

import (
	"path/filepath"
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

// TestTriggersSetFired: C1 and C2: firing gives each file the earlier of its retention's date and the fire's (plus
// its period), listing those put past their date and asking: no terminal and --dry-run change nothing, y and -y do.
func TestTriggersSetFired(t *testing.T) {
	tt := newTriggerTest(t)
	fire := []string{"triggers", "set", "prius-sold", "--fired", "2026-03-01"}
	r := tt.filo(ExitOK, "", false, fire...)
	tt.contains("no terminal", r.stdout, "Fire prius-sold   on 2026-03-01 . 3 files . "+tt.root,
		"[!] 2 files would be past their retention:", "trigger      was                until",
		"prius-sold   2033-01-15         2026-03-01   car/insurance.pdf",
		"prius-sold   after prius-sold   2026-03-01   car/v5c.pdf",
		"- 1 file would end sooner:", "1y after prius-sold   after prius-sold   2027-03-01   car/service.pdf",
		"Nothing changed: there is no terminal to ask in.")
	tt.contains("dry run", tt.filo(ExitOK, "", false, append(fire, "--dry-run")...).stdout,
		"Dry run: nothing changed. The question would be: Fire prius-sold on 2026-03-01, for 3 files, putting 2 "+
			"past their retention?")
	tt.contains("still waiting", tt.filo(ExitOK, "", false, "triggers", "--waiting").stdout, "prius-sold")
	r = tt.filo(ExitOK, "y\n", true, fire...)
	tt.contains("yes", r.stdout, "Done   prius-sold fired on 2026-03-01 . 3 files with a new date . 2 past their "+
		"retention", "Nothing has been deleted. Next: filo dispose")
	tt.contains("get", tt.filo(ExitOK, "", false, "file", "get", tt.in("car/service.pdf"), "--keep-until").stdout,
		"2027-03-01")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, fire...).stdout,
		"Unchanged   prius-sold fired on 2026-03-01 already")
	tt.contains("fired list", tt.filo(ExitOK, "", false, "triggers", "--fired").stdout,
		"Triggers   1 fired . 2 in all", "prius-sold   fired   on 2026-03-01   3 files")

	// C3: a later fired date puts their ends back, asked; -y answers.
	r = tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--fired", "2026-11-01", "-y")
	tt.contains("later date", r.stdout, "Change prius-sold   fired on 2026-03-01 -> 2026-11-01 . 3 files",
		"- 3 files would end later, or not by this trigger:", "Done   prius-sold fired on 2026-11-01 . 3 files "+
			"with a new date")
	tt.lacks("later date", r.stdout, "past their retention")

	// A trigger that cannot have fired yet, and a fire that changes no file's date (none uses it).
	tt.contains("future", tt.filo(ExitError, "", false, "triggers", "set", "terms-v2", "--fired",
		"2026-12-07").stderr, "2026-12-07 is after today")
	tt.contains("no files", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--fired", "today").stdout,
		"Done   terms-v2 fired on 2026-12-06 . 0 files with a new date")
}

// TestTriggersSetNext: D1's answer "not yet" moves the next review without asking, and clears the flag; on a fired
// trigger (C3) it takes the fire back, after asking.
func TestTriggersSetNext(t *testing.T) {
	tt := newTriggerTest(t)
	r := tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--next", "3m")
	tt.contains("not yet", r.stdout, "Done   prius-sold . next review: 2026-12-01 -> 2027-03-06")
	tt.lacks("not yet", tt.filo(ExitOK, "", false, "triggers").stdout, "due: has it happened?")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--next",
		"2027-03-06").stdout, "Unchanged   prius-sold's next review is 2027-03-06 already")
	tt.contains("dry run", tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--next", "1y",
		"--dry-run").stdout, "Change prius-sold   next review: 2027-03-06 -> 2027-12-06", "Dry run: nothing changed.")

	tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--fired", "2026-03-01", "-y")
	take := []string{"triggers", "set", "prius-sold", "--next", "2027-01-31"}
	r = tt.filo(ExitOK, "", false, take...)
	tt.contains("take back", r.stdout, "Take back prius-sold   fired on 2026-03-01 -> waiting . 3 files",
		"- 3 files would end later, or not by this trigger:",
		"prius-sold            2026-03-01   2033-01-15         car/insurance.pdf",
		"prius-sold            2026-03-01   after prius-sold   car/v5c.pdf",
		"Nothing changed: there is no terminal to ask in.")
	r = tt.filo(ExitOK, "y\n", true, take...)
	tt.contains("taken back", r.stdout, "Take back prius-sold's fire on 2026-03-01, for 3 files, and review it on "+
		"2027-01-31?", "Done   prius-sold is waiting again . next review 2027-01-31 . 3 files with a new date")
	tt.contains("waiting", tt.filo(ExitOK, "", false, "triggers", "--waiting").stdout, "prius-sold   waiting")
}

// TestTriggersSetFields: a description and a review period change without a question, with old -> new.
func TestTriggersSetFields(t *testing.T) {
	tt := newTriggerTest(t)
	tt.contains("description", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--description",
		" new terms published ").stdout, "Done   terms-v2 . description: none -> new terms published")
	tt.lacks("described", tt.filo(ExitOK, "", false, "triggers").stdout, "no description")
	tt.contains("review", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--review", "6W").stdout,
		"Done   terms-v2 . review: 3m -> 6w")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--review", "6w").stdout,
		"Unchanged   terms-v2's review is 6w already")
	tt.contains("bad review", tt.filo(ExitError, "", false, "triggers", "set", "terms-v2", "--review",
		"2027-01-01").stderr, `"2027-01-01" is not a period`)
	tt.contains("none", tt.filo(ExitError, "", false, "triggers", "set", "nope", "--review", "1m").stderr,
		"nope: no such trigger (filo triggers lists them)")
}

// TestTriggersRename: E1: into a new name a rename, asked; into an existing trigger a merge, its files taking that
// trigger's state, listed and asked, and OLD removed.
func TestTriggersRename(t *testing.T) {
	tt := newTriggerTest(t)
	r := tt.filo(ExitOK, "", false, "triggers", "rename", "prius-sold", "car-sold")
	tt.contains("no terminal", r.stdout, "Rename prius-sold   to car-sold . 3 files",
		"Nothing changed: there is no terminal to ask in.")
	r = tt.filo(ExitOK, "y\n", true, "triggers", "rename", "prius-sold", "Car-Sold")
	tt.contains("rename", r.stdout, "Rename prius-sold to car-sold (3 files)?", "Done   renamed prius-sold to car-sold")
	tt.contains("renamed", tt.filo(ExitOK, "", false, "file", "get", tt.in("car/service.pdf"), "--trigger").stdout,
		"1y after car-sold")
	tt.contains("same", tt.filo(ExitError, "", false, "triggers", "rename", "car-sold", "CAR-SOLD").stderr,
		"car-sold and CAR-SOLD are the same trigger")

	// A typo merged into the fired trigger: its file takes the fire's date.
	tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2026-03-01", "-y")
	tt.filo(ExitOK, "", false, "file", "set", tt.in("notes.txt"), "--trigger", "car-sodl")
	r = tt.filo(ExitOK, "", false, "triggers", "rename", "car-sodl", "car-sold", "--dry-run")
	tt.contains("merge dry run", r.stdout, "Move car-sodl   to car-sold (fired on 2026-03-01) . 1 file",
		"[!] 1 file would be past its retention:", "car-sodl   after car-sodl   2026-03-01   notes.txt",
		"The question would be: Move 1 file from car-sodl to car-sold (fired on 2026-03-01), removing car-sodl?")
	r = tt.filo(ExitOK, "", false, "triggers", "rename", "car-sodl", "car-sold", "-y")
	tt.contains("merge", r.stdout, "Done   moved 1 file to car-sold . car-sodl removed",
		"Nothing has been deleted. Next: filo dispose")
	tt.contains("merged", tt.filo(ExitOK, "", false, "triggers", "info", "car-sold").stdout, "4 files")
	tt.filo(ExitError, "", false, "triggers", "info", "car-sodl")
}

// TestTriggersRemove: E2: a waiting and a fired trigger in use: the files fall back to their retention, listed and
// asked; one with no files goes without a question.
func TestTriggersRemove(t *testing.T) {
	tt := newTriggerTest(t)
	remove := []string{"triggers", "remove", "prius-sold"}
	r := tt.filo(ExitOK, "", false, remove...)
	tt.contains("waiting", r.stdout, "Remove prius-sold   waiting . 3 files . "+tt.root,
		"[!] 3 files would forget it, 1 needing a retention again:", "trigger               was                until",
		"prius-sold            2033-01-15         2033-01-15          car/insurance.pdf",
		"1y after prius-sold   after prius-sold   forever             car/service.pdf",
		"prius-sold            after prius-sold   needs a retention   car/v5c.pdf",
		"Nothing changed: there is no terminal to ask in.")
	tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--fired", "2026-03-01", "-y")
	r = tt.filo(ExitOK, "y\n", true, remove...)
	tt.contains("fired", r.stdout, "Remove prius-sold   fired on 2026-03-01 . 3 files",
		"prius-sold            2026-03-01   2033-01-15          car/insurance.pdf",
		"Remove prius-sold from 3 files, leaving 1 without a retention?",
		"Done   removed prius-sold . 3 files back to their retention")
	tt.contains("forgotten", tt.filo(ExitOK, "", false, "file", "get", tt.in("car/insurance.pdf"),
		"--keep-until").stdout, "2033-01-15")
	tt.filo(ExitError, "", false, "triggers", "info", "prius-sold")
	tt.contains("no files dry run", tt.filo(ExitOK, "", false, "triggers", "remove", "terms-v2", "--dry-run").stdout,
		"Remove terms-v2   waiting . 0 files", "Dry run: nothing changed.")
	tt.contains("no files", tt.filo(ExitOK, "", false, "triggers", "remove", "terms-v2").stdout,
		"Removed   terms-v2")
	tt.contains("none left", tt.filo(ExitOK, "", false, "triggers").stdout, "Triggers   none yet")
}

// TestTriggersUsage: wrong arguments and flags given to the wrong subcommand are usage errors.
func TestTriggersUsage(t *testing.T) {
	ct := newCLITest(t)
	for _, args := range [][]string{{"triggers", "x"}, {"triggers", "add"}, {"triggers", "add", "a", "b"},
		{"triggers", "info"}, {"triggers", "--next", "3m"}, {"triggers", "add", "a", "--fired"},
		{"triggers", "info", "a", "--due"}, {"triggers", "set", "a"}, {"triggers", "set", "a", "--fired", "today",
			"--next", "3m"}, {"triggers", "add", "a", "-y"}, {"triggers", "set", "a", "--due"}, {"triggers", "rename", "a"},
		{"triggers", "remove"}, {"triggers", "remove", "a", "--next", "3m"}} {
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
	run("y\n", true, "triggers", "set", "prius-sold", "--fired", "2026-03-01")
	run("", false, "triggers", "set", "terms-v2", "--description", "new terms and conditions published")
	run("", false, "triggers")
	run("", false, "file", "set", tt.in("notes.txt"), "--trigger", "prius-sodl")
	run("y\n", true, "triggers", "rename", "prius-sodl", "prius-sold")
	run("y\n", true, "triggers", "remove", "prius-sold")
	golden(t, "triggers.txt", tt.root, out)
}

// TestTriggersDueFlagged is scenario D1 outside filo triggers: filo report's triggers line and the end of filo
// dispose flag a trigger due for review, however dispose ends; "not yet" clears both.
func TestTriggersDueFlagged(t *testing.T) {
	tt := newTriggerTest(t)
	next := "Next: has prius-sold happened? filo triggers set prius-sold --fired DATE, or if not yet, " +
		"filo triggers set prius-sold --next 3m"
	tt.contains("report", tt.filo(ExitOK, "", false, "report").stdout, "  - 2 waiting for a trigger",
		"  [!] 2 triggers, 1 due for review (filo triggers)", "    "+next)
	tt.contains("nothing past", tt.filo(ExitOK, "", false, "dispose").stdout,
		"No files are past their retention.\n\n[!] prius-sold is due for review: has it happened?\n"+next)

	tt.filo(ExitOK, "", false, "file", "set", tt.in("notes.txt"), "--retention", "2020-01-01")
	tt.filo(ExitOK, "", false, "triggers", "add", "boiler-replaced", "--next", "2026-11-01")
	several := "[!] 2 triggers are due for review: boiler-replaced, prius-sold\nNext: filo triggers --due; for " +
		"each, filo triggers set NAME --fired DATE, or if not yet, filo triggers set NAME --next PERIOD"
	tt.contains("dry run", tt.filo(ExitOK, "", false, "dispose", "--dry-run").stdout,
		"Dry run: nothing deleted.\n\n"+several)
	tt.contains("no terminal", tt.filo(ExitOK, "", false, "dispose").stdout, "Nothing deleted: there is no "+
		"terminal to ask in", several)
	tt.contains("declined", tt.filo(ExitOK, "n\n", true, "dispose").stdout, "Nothing deleted.\n\n"+several)

	for _, n := range []string{"prius-sold", "boiler-replaced"} {
		tt.filo(ExitOK, "", false, "triggers", "set", n, "--next", "3m")
	}
	tt.contains("answered", tt.filo(ExitOK, "", false, "report").stdout, "  - 3 triggers (filo triggers)")
	out := tt.filo(ExitOK, "", false, "dispose", "-y").stdout
	tt.contains("answered", out, "Done   deleted 1 file")
	tt.lacks("answered", out, "due for review")
}

// TestDisposeRemovesSpentTriggers is scenario E3: a dispose run that deletes the last file of a fired trigger removes
// the trigger, with a line; a waiting trigger whose last file it deleted stays.
func TestDisposeRemovesSpentTriggers(t *testing.T) {
	tt := newTriggerTest(t)
	tt.filo(ExitOK, "", false, "file", "set", tt.in("notes.txt"), "--retention", "2020-01-01", "--trigger",
		"terms-v2")
	tt.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--fired", "2025-01-01", "-y")
	out := tt.filo(ExitOK, "", false, "dispose", "-y").stdout
	tt.contains("spent", out, "Done   deleted 4 files",
		"  [ok] prius-sold fired on 2025-01-01 and its last file is gone: removed")
	tt.lacks("spent", out, "terms-v2")
	out = tt.filo(ExitOK, "", false, "triggers").stdout
	tt.contains("left", out, "terms-v2   waiting")
	tt.lacks("left", out, "prius-sold")
}

// TestTriggersSharedThroughTheCommands is scenario H1 through the commands (docs/design/triggers.md, Sharing): a
// file's trigger set on one device reaches the other with its trigger; fired on one, it fires on the other, and
// the output says so; a description set apart on both is shown both ways by filo triggers info; two cells on one
// file are a conflict, marked trigger in the CSV.
func TestTriggersSharedThroughTheCommands(t *testing.T) {
	setNow(t, time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local))
	a, b := syncedPair(t, map[string]string{"car/v5c.pdf": "v5c", "x.pdf": "x"})
	a.filo(ExitOK, "", false, "file", "set", a.in("Sync/car/v5c.pdf"), "--trigger", "1y after prius-sold")
	a.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--description", "when the DVLA confirms")
	copyFilo(t, a, b, "Sync")
	out := b.filo(ExitOK, "", false, "triggers", "info", "prius-sold").stdout
	b.contains("b's info", out, "when the DVLA confirms", "1 file", "1y after prius-sold")

	out = a.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--fired", "2026-03-01", "-y").stdout
	a.contains("a's fire", out, "It fires on the devices sharing "+a.in("Sync")+" too")
	copyFilo(t, a, b, "Sync")
	out = b.filo(ExitOK, "", false, "file", "get", b.in("Sync/car/v5c.pdf"), "--trigger").stdout
	b.contains("b's cell", out, "1y after prius-sold")
	b.contains("b's list", b.filo(ExitOK, "", false, "triggers").stdout, "fired", "2026-03-01")

	// Each device writes its own description before seeing the other's.
	a.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--description", "on a")
	b.filo(ExitOK, "", false, "triggers", "set", "prius-sold", "--description", "on b")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	a.filo(ExitOK, "", false, "scan")
	out = a.filo(ExitOK, "", false, "triggers", "info", "prius-sold").stdout
	a.contains("a's info of the disagreement", out, "on a", `devices disagree on the description (desktop "on b", `+
		`laptop "on a")`, "filo triggers set prius-sold --description TEXT")

	// Two cells on one file.
	a.filo(ExitOK, "", false, "file", "set", a.in("Sync/x.pdf"), "--trigger", "prius-sold")
	b.filo(ExitOK, "", false, "file", "set", b.in("Sync/x.pdf"), "--trigger", "2y after prius-sold")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	a.filo(ExitOK, "", false, "scan")
	a.contains("a's x", a.filo(ExitOK, "", false, "file", "get", a.in("Sync/x.pdf"), "--trigger").stdout,
		"2y after prius-sold")
	csv := filepath.Join(a.work, "all.csv")
	a.filo(ExitOK, "", false, "export", "-o", csv)
	a.contains("a's export", string(mustRead(t, csv)), "2y after prius-sold,2028-03-01,,trigger\n")
	a.contains("a's report", a.filo(ExitOK, "", false, "report").stdout, "2 decisions in conflict")
}
