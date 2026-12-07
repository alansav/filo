package cli

import (
	"path/filepath"
	"testing"
	"time"
)

// TestFilesCSVCovers: the combined CSV's covers column through filo export and filo update (docs/design/covers.md,
// scenarios A2 and D1): a new cell sets the cover, one a spreadsheet rewrote refuses its row with the hint, the
// export shows the cover in its shortest spelling and in force for one with no end, a cell as exported is no
// decision, and a blank cell clears a cover once confirmed.
func TestFilesCSVCovers(t *testing.T) {
	ct := newTagTest(t)
	filo, work := ct.filo, ct.work
	const sep, oct = "2026-09-02 Acme Energy Bill.pdf", "2026-10-03 Acme Energy Bill.pdf"
	csvPath := filepath.Join(work, "all.csv")
	filo(ExitOK, "", false, "export", "-o", csvPath, "--no-scan")
	editCSV(t, csvPath, accepting(setCells("covers", map[string]string{"ideas.txt": "2026-10-01..2026-10-31",
		sep: "Oct-26", oct: "2026-12-06.."})))
	editCSV(t, csvPath, setRetention(map[string]string{oct: "1y"}))

	r := filo(ExitError, "", false, "update", csvPath, "--dry-run")
	ct.contains("dry run", r.stdout, "2 files would be given a cover",
		`covers "Oct-26" is not a cover`, "(a spreadsheet may have rewritten it; format the column as text)")
	r = filo(ExitError, "", false, "update", csvPath)
	ct.contains("update", r.stdout, "[ok] 2 files given a cover", "1 row refused")

	again := filepath.Join(work, "again.csv")
	filo(ExitOK, "", false, "export", "-o", again, "--no-scan")
	ct.contains("export", string(mustRead(t, again)), linkTail("/notes/ideas.txt")+",ideas.txt,,,2026-10,,", "/notes,",
		oct+",1y,,2026-12-06..,,", ",12,in force,")
	ct.contains("again", filo(ExitOK, "", false, "update", again).stdout, "3 rows unchanged")

	// A blank cell is asked about, then clears the cover.
	editCSV(t, again, setCells("covers", map[string]string{"ideas.txt": ""}))
	ct.contains("no terminal", filo(ExitError, "", false, "update", again).stdout,
		"nothing recorded: there is no terminal to ask in")
	r = filo(ExitOK, "y\n", true, "update", again)
	ct.contains("cleared", r.stdout, "[!] 1 cover is cleared by a blank cell:", "covers    until", "2026-10",
		"Apply the update? Nothing is recorded otherwise.", "[ok] 1 cover cleared")
	if got := filo(ExitOK, "", false, "file", "get", ct.in("notes/ideas.txt"), "--covers").stdout; got != "\n" {
		t.Errorf("after clearing: %q", got)
	}
}

// TestCoversSharedThroughTheCommands is scenario E1 through the commands (docs/design/covers.md, Sharing): a cover set
// on one device reaches the other; two covers on one file take the later end, are marked covers in the CSV's
// conflict column, counted by filo report, and shown both ways by filo info.
func TestCoversSharedThroughTheCommands(t *testing.T) {
	setNow(t, time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local))
	a, b := syncedPair(t, map[string]string{"bills/oct.pdf": "oct", "policy.pdf": "p"})
	a.filo(ExitOK, "", false, "file", "set", a.in("Sync/bills/oct.pdf"), "--covers", "2026-10")
	copyFilo(t, a, b, "Sync")
	b.filo(ExitOK, "", false, "scan")
	b.contains("b's cover", b.filo(ExitOK, "", false, "file", "get", b.in("Sync/bills/oct.pdf"), "--covers").stdout,
		"2026-10")

	a.filo(ExitOK, "", false, "file", "set", a.in("Sync/policy.pdf"), "--covers", "2026-12-14..2027-12-13")
	b.filo(ExitOK, "", false, "file", "set", b.in("Sync/policy.pdf"), "--covers", "2026-12-14..")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	a.filo(ExitOK, "", false, "scan")
	a.contains("a's cover", a.filo(ExitOK, "", false, "file", "get", a.in("Sync/policy.pdf"), "--covers").stdout,
		"2026-12-14..")
	csv := filepath.Join(a.work, "all.csv")
	a.filo(ExitOK, "", false, "export", "-o", csv)
	a.contains("a's export", string(mustRead(t, csv)), ",policy.pdf,", "\ncovers,\"=HYPERLINK(")
	a.contains("a's report", a.filo(ExitOK, "", false, "report").stdout, "1 decision in conflict")
	a.contains("a's info", a.filo(ExitOK, "", false, "info", a.in("Sync/policy.pdf")).stdout,
		"devices disagree", "2026-12-14..2027-12-13", "2026-12-14..", "in conflict")
}
