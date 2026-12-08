package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// filo triggers (docs/design/triggers.md): list, add and info, then set, rename and remove with their questions.
// Files are given their trigger with filo file set, as a person would.

// triggerTest is a tree of car papers on the trigger car-sold (one with no retention, one kept 7y, one a year after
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
	ct.filo(ExitOK, "", false, "triggers", "add", "car-sold", "--description",
		"when the sale of the car is confirmed", "--next-review", "2026-12-01")
	ct.filo(ExitOK, "", false, "file", "set", ct.in("car/v5c.pdf"), "--trigger", "car-sold")
	ct.filo(ExitOK, "", false, "file", "set", ct.in("car/insurance.pdf"), "--file-date", "2026-01-15",
		"--retention", "7y", "--trigger", "car-sold")
	ct.filo(ExitOK, "", false, "file", "set", ct.in("car/service.pdf"), "--retention", "forever", "--trigger",
		"1y after car-sold")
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
	out := tt.filo(ExitOK, "", false, "triggers", "add", "lease-ends", "--frequency", "1Y", "--next-review", "6w",
		"--description", "the flat's lease").stdout
	tt.contains("given", out, "Added   lease-ends . waiting . review every 1y . next on 2027-01-17")
	tt.lacks("given", out, "Next:")
	tt.contains("exists", tt.filo(ExitError, "", false, "triggers", "add", "CAR-SOLD").stderr,
		"car-sold: a trigger of that name exists already (filo triggers set car-sold changes it)")
	tt.contains("a period", tt.filo(ExitError, "", false, "triggers", "add", "7y").stderr, "starting with a letter")
	tt.contains("a bad review", tt.filo(ExitError, "", false, "triggers", "add", "x", "--frequency", "soon").stderr,
		`"soon" is not a period`)
	tt.contains("a bad next", tt.filo(ExitError, "", false, "triggers", "add", "x", "--next-review", "soon").stderr,
		`"soon" is not a date or a period`)
}

// TestTriggersList: D1's flag in the list, the flag for no description, and D2's filters.
func TestTriggersList(t *testing.T) {
	tt := newTriggerTest(t)
	out := tt.filo(ExitOK, "", false, "triggers").stdout
	tt.contains("list", out, "Triggers   2 . 2 need attention",
		"car-sold   waiting   review on 2026-12-01   3 files   [!] due: has it happened?",
		"terms-v2   waiting   review on 2027-03-06   0 files   [!] no description",
		"Next: has car-sold happened? filo triggers set car-sold --fired DATE, or if not yet, "+
			"filo triggers set car-sold --next-review 3m")
	tt.contains("due", tt.filo(ExitOK, "", false, "triggers", "--due").stdout, "Triggers   1 due . 2 in all",
		"car-sold")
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
	out := tt.filo(ExitOK, "", false, "triggers", "info", "Car-Sold").stdout
	tt.contains("info", out, "Trigger car-sold   waiting . 3 files . "+tt.root,
		"description  when the sale of the car is confirmed",
		"next review  2026-12-01   every 3m   [!] due: has it happened?",
		"trigger             retention   until",
		"car-sold            7y          2033-01-15       car/insurance.pdf",
		"1y after car-sold   forever     after car-sold   car/service.pdf",
		"car-sold                        after car-sold   car/v5c.pdf")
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
	fire := []string{"triggers", "set", "car-sold", "--fired", "2026-03-01"}
	r := tt.filo(ExitOK, "", false, fire...)
	tt.contains("no terminal", r.stdout, "Fire car-sold   on 2026-03-01 . 3 files . "+tt.root,
		"[!] 2 files would be past their retention:", "trigger             was              until",
		"car-sold   2033-01-15       2026-03-01   car/insurance.pdf",
		"car-sold   after car-sold   2026-03-01   car/v5c.pdf",
		"- 1 file would end sooner:", "1y after car-sold   after car-sold   2027-03-01   car/service.pdf",
		"Nothing changed: there is no terminal to ask in.")
	tt.contains("dry run", tt.filo(ExitOK, "", false, append(fire, "--dry-run")...).stdout,
		"Dry run: nothing changed. The question would be: Fire car-sold on 2026-03-01, for 3 files, putting 2 "+
			"past their retention?")
	tt.contains("still waiting", tt.filo(ExitOK, "", false, "triggers", "--waiting").stdout, "car-sold")
	r = tt.filo(ExitOK, "y\n", true, fire...)
	tt.contains("yes", r.stdout, "Done   car-sold fired on 2026-03-01 . 3 files with a new date . 2 past their "+
		"retention", "Nothing has been deleted. Next: filo dispose")
	tt.contains("get", tt.filo(ExitOK, "", false, "file", "get", tt.in("car/service.pdf"), "--keep-until").stdout,
		"2027-03-01")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, fire...).stdout,
		"Unchanged   car-sold fired on 2026-03-01 already")
	tt.contains("fired list", tt.filo(ExitOK, "", false, "triggers", "--fired").stdout,
		"Triggers   1 fired . 2 in all", "car-sold   fired   on 2026-03-01   3 files")

	// C3: a later fired date puts their ends back, asked; -y answers.
	r = tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2026-11-01", "-y")
	tt.contains("later date", r.stdout, "Change car-sold   fired on 2026-03-01 -> 2026-11-01 . 3 files",
		"- 3 files would end later, or not by this trigger:", "Done   car-sold fired on 2026-11-01 . 3 files "+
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
	r := tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--next-review", "3m")
	tt.contains("not yet", r.stdout, "Done   car-sold\n\n    next review  2026-12-01 -> 2027-03-06")
	tt.lacks("not yet", tt.filo(ExitOK, "", false, "triggers").stdout, "due: has it happened?")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--next-review",
		"2027-03-06").stdout, "Unchanged   car-sold . next review 2027-03-06")
	tt.contains("dry run", tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--next-review", "1y",
		"--dry-run").stdout, "Change car-sold\n\n    next review  2027-03-06 -> 2027-12-06", "Dry run: nothing changed.")

	tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2026-03-01", "-y")
	take := []string{"triggers", "set", "car-sold", "--next-review", "2027-01-31"}
	r = tt.filo(ExitOK, "", false, take...)
	tt.contains("take back", r.stdout, "Take back car-sold   fired on 2026-03-01 -> waiting . 3 files",
		"- 3 files would end later, or not by this trigger:",
		"car-sold            2026-03-01   2033-01-15       car/insurance.pdf",
		"car-sold            2026-03-01   after car-sold   car/v5c.pdf",
		"Nothing changed: there is no terminal to ask in.")
	r = tt.filo(ExitOK, "y\n", true, take...)
	tt.contains("taken back", r.stdout, "Take back car-sold's fire on 2026-03-01, for 3 files, and review it on "+
		"2027-01-31?", "Done   car-sold is waiting again . next review 2027-01-31 . 3 files with a new date")
	tt.contains("waiting", tt.filo(ExitOK, "", false, "triggers", "--waiting").stdout, "car-sold   waiting")
}

// TestTriggersSetFields: a description and a frequency change without a question, with old -> new.
func TestTriggersSetFields(t *testing.T) {
	tt := newTriggerTest(t)
	tt.contains("description", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--description",
		" new terms published ").stdout, "Done   terms-v2\n\n    description  none -> new terms published")
	tt.lacks("described", tt.filo(ExitOK, "", false, "triggers").stdout, "no description")
	tt.contains("frequency", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--frequency", "6W").stdout,
		"Done   terms-v2\n\n    frequency  3m -> 6w")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, "triggers", "set", "terms-v2", "--frequency", "6w").stdout,
		"Unchanged   terms-v2 . frequency 6w")
	tt.contains("bad frequency", tt.filo(ExitError, "", false, "triggers", "set", "terms-v2", "--frequency",
		"2027-01-01").stderr, `"2027-01-01" is not a period`)
	tt.contains("none", tt.filo(ExitError, "", false, "triggers", "set", "nope", "--frequency", "1m").stderr,
		"nope: no such trigger (filo triggers lists them)")
}

// TestTriggersSetTogether is scenario D3: --description, --frequency and --next-review together change each, one
// line each and no question, only those that change shown; on a fired trigger the take-back is asked, the other
// changes in its question, and nothing changes unless it is answered; --fired with any of them is refused.
func TestTriggersSetTogether(t *testing.T) {
	tt := newTriggerTest(t)
	all := []string{"triggers", "set", "car-sold", "--description", "the V5C is sent", "--frequency", "1m",
		"--next-review", "2027-01-31"}
	tt.contains("dry run", tt.filo(ExitOK, "", false, append(all, "--dry-run")...).stdout, "Change car-sold\n\n"+
		"    description  when the sale of the car is confirmed -> the V5C is sent\n"+
		"    frequency    3m -> 1m\n"+
		"    next review  2026-12-01 -> 2027-01-31\n", "Dry run: nothing changed.")
	tt.contains("together", tt.filo(ExitOK, "", false, all...).stdout, "Done   car-sold\n\n"+
		"    description  when the sale of the car is confirmed -> the V5C is sent\n"+
		"    frequency    3m -> 1m\n"+
		"    next review  2026-12-01 -> 2027-01-31\n")
	r := tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--description", "the V5C is sent",
		"--frequency", "2m")
	tt.contains("only what changes", r.stdout, "Done   car-sold\n\n    frequency  1m -> 2m\n")
	tt.lacks("only what changes", r.stdout, "description")
	tt.contains("unchanged", tt.filo(ExitOK, "", false, append(all[:6:6], "2m")...).stdout,
		"Unchanged   car-sold . description the V5C is sent . frequency 2m")

	tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2026-03-01", "-y")
	take := []string{"triggers", "set", "car-sold", "--next-review", "2027-01-31", "--description", "agreed"}
	r = tt.filo(ExitOK, "n\n", true, take...)
	tt.contains("asked", r.stdout, "Take back car-sold   fired on 2026-03-01 -> waiting . 3 files",
		"    description  the V5C is sent -> agreed", "Take back car-sold's fire on 2026-03-01, for 3 files, and "+
			"review it on 2027-01-31, changing its description?")
	tt.contains("not answered", tt.filo(ExitOK, "", false, "triggers", "info", "car-sold").stdout,
		"description  the V5C is sent", "fired        2026-03-01")
	tt.contains("taken back", tt.filo(ExitOK, "", false, append(take, "-y")...).stdout,
		"Done   car-sold is waiting again . next review 2027-01-31 . 3 files with a new date")
	tt.contains("answered", tt.filo(ExitOK, "", false, "triggers", "info", "car-sold").stdout,
		"description  agreed", "next review  2027-01-31")

	tt.contains("refused", tt.filo(ExitUsage, "", false, "triggers", "set", "car-sold", "--fired", "today",
		"--description", "x").stderr, "--fired cannot be given with --description, --frequency or --next-review")
}

// TestTriggersRename: E1: into a new name a rename, asked; into an existing trigger a merge, its files taking that
// trigger's state, listed and asked, and OLD removed.
func TestTriggersRename(t *testing.T) {
	tt := newTriggerTest(t)
	r := tt.filo(ExitOK, "", false, "triggers", "rename", "car-sold", "car-sale")
	tt.contains("no terminal", r.stdout, "Rename car-sold   to car-sale . 3 files",
		"Nothing changed: there is no terminal to ask in.")
	r = tt.filo(ExitOK, "y\n", true, "triggers", "rename", "car-sold", "Car-Sale")
	tt.contains("rename", r.stdout, "Rename car-sold to car-sale (3 files)?", "Done   renamed car-sold to car-sale")
	tt.contains("renamed", tt.filo(ExitOK, "", false, "file", "get", tt.in("car/service.pdf"), "--trigger").stdout,
		"1y after car-sale")
	tt.contains("same", tt.filo(ExitError, "", false, "triggers", "rename", "car-sale", "CAR-SALE").stderr,
		"car-sale and CAR-SALE are the same trigger")

	// A typo merged into the fired trigger: its file takes the fire's date.
	tt.filo(ExitOK, "", false, "triggers", "set", "car-sale", "--fired", "2026-03-01", "-y")
	tt.filo(ExitOK, "", false, "file", "set", tt.in("notes.txt"), "--trigger", "car-sael")
	r = tt.filo(ExitOK, "", false, "triggers", "rename", "car-sael", "car-sale", "--dry-run")
	tt.contains("merge dry run", r.stdout, "Move car-sael   to car-sale (fired on 2026-03-01) . 1 file",
		"[!] 1 file would be past its retention:", "car-sael   after car-sael   2026-03-01   notes.txt",
		"The question would be: Move 1 file from car-sael to car-sale (fired on 2026-03-01), removing car-sael?")
	r = tt.filo(ExitOK, "", false, "triggers", "rename", "car-sael", "car-sale", "-y")
	tt.contains("merge", r.stdout, "Done   moved 1 file to car-sale . car-sael removed",
		"Nothing has been deleted. Next: filo dispose")
	tt.contains("merged", tt.filo(ExitOK, "", false, "triggers", "info", "car-sale").stdout, "4 files")
	tt.filo(ExitError, "", false, "triggers", "info", "car-sael")
}

// TestTriggersRemove: E2: a waiting and a fired trigger in use: the files fall back to their retention, listed and
// asked; one with no files goes without a question.
func TestTriggersRemove(t *testing.T) {
	tt := newTriggerTest(t)
	remove := []string{"triggers", "remove", "car-sold"}
	r := tt.filo(ExitOK, "", false, remove...)
	tt.contains("waiting", r.stdout, "Remove car-sold   waiting . 3 files . "+tt.root,
		"[!] 3 files would forget it, 1 needing a retention again:", "trigger             was              until",
		"car-sold            2033-01-15       2033-01-15          car/insurance.pdf",
		"1y after car-sold   after car-sold   forever             car/service.pdf",
		"car-sold            after car-sold   needs a retention   car/v5c.pdf",
		"Nothing changed: there is no terminal to ask in.")
	tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2026-03-01", "-y")
	r = tt.filo(ExitOK, "y\n", true, remove...)
	tt.contains("fired", r.stdout, "Remove car-sold   fired on 2026-03-01 . 3 files",
		"car-sold            2026-03-01   2033-01-15          car/insurance.pdf",
		"Remove car-sold from 3 files, leaving 1 without a retention?",
		"Done   removed car-sold . 3 files back to their retention")
	tt.contains("forgotten", tt.filo(ExitOK, "", false, "file", "get", tt.in("car/insurance.pdf"),
		"--keep-until").stdout, "2033-01-15")
	tt.filo(ExitError, "", false, "triggers", "info", "car-sold")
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
		{"triggers", "info"}, {"triggers", "--next-review", "3m"}, {"triggers", "add", "a", "--fired"},
		{"triggers", "info", "a", "--due"}, {"triggers", "set", "a"}, {"triggers", "set", "a", "--fired", "today",
			"--next-review", "3m"}, {"triggers", "add", "a", "-y"}, {"triggers", "set", "a", "--due"}, {"triggers", "rename", "a"},
		{"triggers", "remove"}, {"triggers", "remove", "a", "--next-review", "3m"}} {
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
	run("", false, "triggers", "add", "lease-ends", "--frequency", "1y")
	run("", false, "triggers")
	run("", false, "triggers", "info", "car-sold")
	run("y\n", true, "triggers", "set", "car-sold", "--fired", "2026-03-01")
	run("", false, "triggers", "set", "terms-v2", "--description", "new terms and conditions published")
	run("", false, "triggers")
	run("", false, "file", "set", tt.in("notes.txt"), "--trigger", "car-sodl")
	run("y\n", true, "triggers", "rename", "car-sodl", "car-sold")
	run("y\n", true, "triggers", "remove", "car-sold")
	golden(t, "triggers.txt", tt.root, out)
}

// TestTriggersDueFlagged is scenario D1 outside filo triggers: filo report's triggers line and the end of filo
// dispose flag a trigger due for review, however dispose ends; "not yet" clears both.
func TestTriggersDueFlagged(t *testing.T) {
	tt := newTriggerTest(t)
	next := "Next: has car-sold happened? filo triggers set car-sold --fired DATE, or if not yet, " +
		"filo triggers set car-sold --next-review 3m"
	tt.contains("report", tt.filo(ExitOK, "", false, "report").stdout, "  - 2 waiting for a trigger",
		"  [!] 2 triggers, 1 due for review (filo triggers)", "    "+next)
	tt.contains("nothing past", tt.filo(ExitOK, "", false, "dispose").stdout,
		"No files are past their retention.\n\n[!] car-sold is due for review: has it happened?\n"+next)

	tt.filo(ExitOK, "", false, "file", "set", tt.in("notes.txt"), "--retention", "2020-01-01")
	tt.filo(ExitOK, "", false, "triggers", "add", "boiler-replaced", "--next-review", "2026-11-01")
	several := "[!] 2 triggers are due for review: boiler-replaced, car-sold\nNext: filo triggers --due; for " +
		"each, filo triggers set NAME --fired DATE, or if not yet, filo triggers set NAME --next-review PERIOD"
	tt.contains("dry run", tt.filo(ExitOK, "", false, "dispose", "--dry-run").stdout,
		"Dry run: nothing deleted.\n\n"+several)
	tt.contains("no terminal", tt.filo(ExitOK, "", false, "dispose").stdout, "Nothing deleted: there is no "+
		"terminal to ask in", several)
	tt.contains("declined", tt.filo(ExitOK, "n\n", true, "dispose").stdout, "Nothing deleted.\n\n"+several)

	for _, n := range []string{"car-sold", "boiler-replaced"} {
		tt.filo(ExitOK, "", false, "triggers", "set", n, "--next-review", "3m")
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
	tt.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2025-01-01", "-y")
	out := tt.filo(ExitOK, "", false, "dispose", "-y").stdout
	tt.contains("spent", out, "Done   deleted 4 files",
		"  [ok] car-sold fired on 2025-01-01 and its last file is gone: removed")
	tt.lacks("spent", out, "terms-v2")
	out = tt.filo(ExitOK, "", false, "triggers").stdout
	tt.contains("left", out, "terms-v2   waiting")
	tt.lacks("left", out, "car-sold")
}

// TestTriggersSharedThroughTheCommands is scenario H1 through the commands (docs/design/triggers.md, Sharing): a
// file's trigger set on one device reaches the other with its trigger; fired on one, it fires on the other, and
// the output says so; a description set apart on both is shown both ways by filo triggers info; two cells on one
// file are a conflict, marked trigger in the CSV.
func TestTriggersSharedThroughTheCommands(t *testing.T) {
	setNow(t, time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local))
	a, b := syncedPair(t, map[string]string{"car/v5c.pdf": "v5c", "x.pdf": "x"})
	a.filo(ExitOK, "", false, "file", "set", a.in("Sync/car/v5c.pdf"), "--trigger", "1y after car-sold")
	a.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--description", "when the sale of the car is confirmed")
	copyFilo(t, a, b, "Sync")
	out := b.filo(ExitOK, "", false, "triggers", "info", "car-sold").stdout
	b.contains("b's info", out, "when the sale of the car is confirmed", "1 file", "1y after car-sold")

	out = a.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--fired", "2026-03-01", "-y").stdout
	a.contains("a's fire", out, "It fires on the devices sharing "+a.in("Sync")+" too")
	copyFilo(t, a, b, "Sync")
	out = b.filo(ExitOK, "", false, "file", "get", b.in("Sync/car/v5c.pdf"), "--trigger").stdout
	b.contains("b's cell", out, "1y after car-sold")
	b.contains("b's list", b.filo(ExitOK, "", false, "triggers").stdout, "fired", "2026-03-01")

	// Each device writes its own description before seeing the other's.
	a.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--description", "on a")
	b.filo(ExitOK, "", false, "triggers", "set", "car-sold", "--description", "on b")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	a.filo(ExitOK, "", false, "scan")
	out = a.filo(ExitOK, "", false, "triggers", "info", "car-sold").stdout
	a.contains("a's info of the disagreement", out, "on a", `devices disagree on the description (desktop "on b", `+
		`laptop "on a")`, "filo triggers set car-sold --description TEXT")

	// Two cells on one file.
	a.filo(ExitOK, "", false, "file", "set", a.in("Sync/x.pdf"), "--trigger", "car-sold")
	b.filo(ExitOK, "", false, "file", "set", b.in("Sync/x.pdf"), "--trigger", "2y after car-sold")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	a.filo(ExitOK, "", false, "scan")
	a.contains("a's x", a.filo(ExitOK, "", false, "file", "get", a.in("Sync/x.pdf"), "--trigger").stdout,
		"2y after car-sold")
	csv := filepath.Join(a.work, "all.csv")
	a.filo(ExitOK, "", false, "export", "-o", csv)
	a.contains("a's export", string(mustRead(t, csv)), "\ntrigger,\"=HYPERLINK(", ",2y after car-sold,", ",2028-03-01,")
	a.contains("a's report", a.filo(ExitOK, "", false, "report").stdout, "2 decisions in conflict")
}
