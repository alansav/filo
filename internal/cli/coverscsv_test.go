package cli

import (
	"path/filepath"
	"testing"
)

// TestFilesCSVCovers: the combined CSV's covers column through filo export and filo update (docs/design/covers.md,
// scenarios A2 and D1): a new cell sets the cover, one a spreadsheet rewrote refuses its row with the hint, the
// export shows the cover in its shortest spelling and in force for one with no end, a cell as exported is no
// decision, and a blank cell clears a cover once confirmed.
func TestFilesCSVCovers(t *testing.T) {
	ct := newTagTest(t)
	filo, work := ct.filo, ct.work
	const sep, oct = "2026-09-02 British Gas Bill.pdf", "2026-10-03 British Gas Bill.pdf"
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
	ct.contains("export", string(mustRead(t, again)), "/notes,ideas.txt,5,", ",2026-10,,,,", ",2026-12-06..,1y,,in force,")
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
