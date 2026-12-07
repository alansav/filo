package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// TestFilesCSVTrigger: the combined CSV's trigger column through filo export and filo update (docs/design/
// triggers.md, "Setting a file's trigger"): a new trigger is asked about (scenario A1), a cell that does not parse
// refuses its row (A2), a waiting file shows after NAME (B1), and a blank cell removes a trigger once confirmed (F1).
func TestFilesCSVTrigger(t *testing.T) {
	ct := newTagTest(t)
	filo, work := ct.filo, ct.work
	const sep, oct = "2026-09-02 Acme Energy Bill.pdf", "2026-10-03 Acme Energy Bill.pdf"
	csvPath := filepath.Join(work, "all.csv")
	filo(ExitOK, "", false, "export", "-o", csvPath, "--no-scan")
	editCSV(t, csvPath, accepting(setCells("trigger", map[string]string{"ideas.txt": "Car-Sold",
		sep: "1y after car-sold", oct: "7y"})))

	// No terminal: nothing recorded. -y: the trigger is created; the refused row is refused either way.
	r := filo(ExitError, "", false, "update", csvPath)
	ct.contains("no terminal", r.stdout, "nothing recorded: there is no terminal to ask in",
		`trigger "7y" is a period, not a trigger: write PERIOD after NAME, such as 7y after car-sold`)
	r = filo(ExitError, "", false, "update", csvPath, "--dry-run")
	ct.contains("dry run", r.stdout, "New triggers   1 . car-sold", "car-sold   2 rows",
		"they are created waiting, reviewed every 3m, with no description yet", "1 trigger would be created",
		"2 files would be given a trigger")
	r = filo(ExitError, "", false, "update", csvPath, "-y")
	ct.contains("-y", r.stdout, "[ok] 1 trigger created: car-sold",
		"[!] it has no description yet (filo triggers set NAME --description TEXT)", "[ok] 2 files given a trigger",
		"1 row refused")
	ct.lacks("-y", r.stdout, "Apply the update?")

	// The export shows the cells, and after NAME for the waiting file with no retention.
	again := filepath.Join(work, "again.csv")
	filo(ExitOK, "", false, "export", "-o", again, "--no-scan")
	ct.contains("export", string(mustRead(t, again)), ",,ideas.txt,,,,car-sold,", ",5,after car-sold,",
		",2026-09-02,2026-09-02 Acme Energy Bill.pdf,,", ",,1y after car-sold,")

	// The same CSV again changes nothing; a blank cell is asked about, then removes the trigger.
	ct.contains("again", filo(ExitOK, "", false, "update", again).stdout, "3 rows unchanged")
	editCSV(t, again, setCells("trigger", map[string]string{"ideas.txt": ""}))
	r = filo(ExitOK, "y\n", true, "update", again)
	ct.contains("removed", r.stdout, "[!] 1 file loses its trigger by a blank cell:", "trigger    until",
		"car-sold", "Apply the update? Nothing is recorded otherwise.", "[ok] 1 file had its trigger removed")
	third := filepath.Join(work, "third.csv")
	filo(ExitOK, "", false, "export", "-o", third, "--no-scan")
	ct.contains("export after the removal", string(mustRead(t, third)), linkTail("/notes/ideas.txt")+",ideas.txt,", "/notes,")
	ct.lacks("export after the removal", string(mustRead(t, third)), ",,ideas.txt,,,,car-sold,")
}

// TestNowPastTrigger: the files an update or filo file set left past their date show a trigger column only when one
// of them has a trigger, which a fired one may have ended (docs/design/triggers.md).
func TestNowPastTrigger(t *testing.T) {
	for _, tc := range []struct {
		name string
		past []store.Past
		want []string
		lack string
	}{
		{"no trigger", []store.Past{{Path: "/r/a.pdf", Retention: "7d", KeepUntil: "2026-01-08"}},
			[]string{"retention   until", "7d          2026-01-08   /r/a.pdf"}, "trigger"},
		{"a trigger", []store.Past{{Path: "/r/a.pdf", Retention: "7y", Trigger: "1m after terms",
			KeepUntil: "2026-04-01"}, {Path: "/r/b.pdf", Retention: "7d", KeepUntil: "2026-01-08"}},
			[]string{"retention   trigger          until", "7y          1m after terms   2026-04-01   /r/a.pdf",
				"7d                           2026-01-08   /r/b.pdf"}, ""},
	} {
		var b strings.Builder
		nowPast(view.New(view.Options{Out: &b}), []string{"/r"}, tc.past, false, 0)
		for _, w := range tc.want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%s: lacks %q:\n%s", tc.name, w, b.String())
			}
		}
		if tc.lack != "" && strings.Contains(b.String(), tc.lack) {
			t.Errorf("%s: has %q:\n%s", tc.name, tc.lack, b.String())
		}
	}
}

// TestFileSetTrigger is scenario F2: filo file set --trigger sets a file's trigger, creating one not there yet
// without asking; --no-trigger removes it, asked; filo file get --trigger prints the cell.
func TestFileSetTrigger(t *testing.T) {
	ct := newSetTest(t)
	in, filo, contains := ct.in, ct.filo, ct.contains
	taxi, coffee := in("receipts/taxi.pdf"), in("receipts/coffee.pdf")

	filo(ExitUsage, "", false, "file", "set", taxi, "--trigger", "x", "--no-trigger")
	contains("a period", filo(ExitUsage, "", false, "file", "set", taxi, "--trigger", "7y").stderr,
		`"7y" is a period, not a trigger`)
	contains("blank", filo(ExitUsage, "", false, "file", "set", taxi, "--trigger", " ").stderr,
		"--no-trigger removes it")

	r := filo(ExitOK, "", false, "file", "set", taxi, coffee, "--trigger", "1Y after Car-Sold")
	contains("set", r.stdout, "trigger 1y after car-sold", "2 files changed",
		"trigger car-sold was created, waiting, with no description")
	contains("get one", filo(ExitOK, "", false, "file", "get", taxi, "--trigger").stdout, "1y after car-sold\n")
	contains("get status", filo(ExitOK, "", false, "file", "get", taxi, "--status").stdout, "waiting\n")

	// Another trigger replaces one: asked. Removing it is asked too; with no terminal nothing changes.
	contains("replace, no terminal", filo(ExitOK, "", false, "file", "set", taxi, "--trigger", "car-sold").stdout,
		"Nothing changed: there is no terminal to ask in")
	r = filo(ExitOK, "y\n", true, "file", "set", taxi, "--no-trigger")
	contains("removed", r.stdout, "trigger removed", "1y after car-sold   none", "Replace the values of 1 file?")
	contains("get after removal", filo(ExitOK, "", false, "file", "get", taxi, "--trigger", "--status").stdout,
		"trigger\t\n", "status\tundated\n")
	contains("the other kept", filo(ExitOK, "", false, "file", "get", coffee, "--trigger").stdout, "1y after car-sold\n")
}
