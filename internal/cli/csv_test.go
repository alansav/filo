package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// csvLink is the link cell of the file at abs (sheet.Link) as the CSV writes it, quoted.
func csvLink(abs string) string { return `"` + strings.ReplaceAll(sheet.Link(abs), `"`, `""`) + `"` }

// linkTail is how the link cell of a file whose path ends in tail ends in the CSV, then the separator.
func linkTail(tail string) string { return tail + `"",""open"")",` }

// setNow fixes the keep_until clock for a test.
func setNow(t *testing.T, at time.Time) {
	t.Helper()
	old := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = old })
}

// editCSV rewrites an exported CSV: edit gets each row by column name.
func editCSV(t *testing.T, path string, edit func(row map[string]string)) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	head := recs[0]
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write(head)
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, h := range head {
			row[h] = rec[i]
		}
		edit(row)
		if row[dropRow] != "" {
			continue
		}
		out := make([]string, len(head))
		for i, h := range head {
			out[i] = row[h]
		}
		w.Write(out)
	}
	w.Flush()
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// dropRow, set to anything by an edit, leaves the row out of the CSV.
const dropRow = "\x00drop"

// setRetention returns a CSV edit that sets retention on the rows whose name is a key.
func setRetention(values map[string]string) func(map[string]string) {
	return setCells("retention", values)
}

// accepting returns edit after accepting every file_date the export read from a file name (removing its !), as a
// person who checked them does.
func accepting(edit func(map[string]string)) func(map[string]string) {
	return func(row map[string]string) {
		row["file_date"] = strings.TrimPrefix(row["file_date"], "!")
		edit(row)
	}
}

// setCells returns a CSV edit that sets column col on the rows whose name is a key.
func setCells(col string, values map[string]string) func(map[string]string) {
	return func(row map[string]string) {
		if v, ok := values[row["name"]]; ok {
			row[col] = v
		}
	}
}

// terminalInput is standard input that claims to be a terminal, with the answers typed into it.
type terminalInput struct{ *strings.Reader }

func (terminalInput) IsTerminal() bool { return true }

func TestRetentionRoundTrip(t *testing.T) {
	ct := newCLITest(t)
	day := func(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.Local) }
	setNow(t, day(11))
	ctx, db, work, root := ct.ctx, ct.db, ct.work, ct.root
	in, write, filo, contains := ct.in, ct.write, ct.filo, ct.contains
	write("a.txt", "a")
	write("docs/2023-03 invoice.pdf", "b")
	write("docs/c.txt", "c")
	write("📷 Pictures/🏖️ beach.jpg", "sand")
	dates := func() map[string]string {
		t.Helper()
		s, err := store.Open(ctx, store.Options{DBPath: db})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		items, err := s.Files(ctx, today(), store.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, it := range items {
			out[it.Path] = it.KeepUntil + " " + string(it.Status)
		}
		return out
	}
	wantDates := func(when string, want map[string]string) {
		t.Helper()
		got := dates()
		for p, w := range want {
			if got[p] != w {
				t.Errorf("%s: %s is %q, want %q", when, p, got[p], w)
			}
		}
	}

	filo(ExitOK, "", false, "roots", "add", root)
	contains("report", filo(ExitOK, "", false, "report").stdout,
		"[!] 4 need a retention (no retention 4)", "   docs\n", "Next: filo export [DIR] -o FILE")

	// Export: -o is required, and an existing file is not replaced without a terminal to ask in (TestExportReplace).
	r1 := filepath.Join(work, "r1.csv")
	filo(ExitUsage, "", false, "export")
	filo(ExitUsage, "", false, "export", "docs", "notes", "-o", r1) // at most one DIR
	contains("export", filo(ExitOK, "", false, "export", "-o", r1).stdout,
		"Export #1   4 files", "  - 4 without a retention, 0 with one\n",
		"  [!] 1 file_date read from the file name, marked !: remove the ! to accept it\n",
		"then filo update "+r1+"\n")
	contains("export again", filo(ExitError, "", false, "export", "-o", r1).stderr, "already exists")
	contains("CSV", string(mustRead(t, r1)), "conflict,link,file_date,name,retention,tags,covers,trigger,directory,modified,size,keep_until,export,id\n",
		","+csvLink(root+"/docs/2023-03 invoice.pdf")+",!2023-03-31,2023-03 invoice.pdf,,,,,"+root+"/docs,", // file_date read from the name, marked
		","+csvLink(root+"/📷 Pictures/🏖️ beach.jpg")+",,🏖️ beach.jpg,,,,,"+root+"/📷 Pictures,")

	// Set retentions: a period from the file_date read from the name and accepted (already past), forever, a fixed
	// date. An impossible date and a period without a file_date are refused with their lines; the other rows still
	// apply.
	editCSV(t, r1, accepting(setRetention(map[string]string{"a.txt": "2027-01-01", "2023-03 invoice.pdf": "3y",
		"c.txt": "2027-02-29", "🏖️ beach.jpg": "Forever"})))
	r := filo(ExitError, "", false, "update", r1, "--dry-run")
	contains("dry run", r.stdout, "Update (dry run)   r1.csv . export #1 . 4 rows . "+root,
		"Dry run: nothing was written.", "3 files would be given a retention", "1 file would be past its retention")
	wantDates("after a dry run", map[string]string{"a.txt": " undated"})
	r = filo(ExitError, "", false, "update", r1)
	contains("update", r.stdout, "[ok] 3 files given a retention",
		"[!] 1 file is now past its retention. Check for a typo, such as 7d for 7y:",
		"    retention   until", "    3y          2026-03-31   docs/2023-03 invoice.pdf", "[refused] 1 row refused",
		"Refused: fix these rows in the CSV and run filo update again",
		`[refused] line 4    retention "2027-02-29" is not a retention`, "Nothing has been deleted. Next: filo dispose")
	if r.stderr != "" {
		t.Errorf("update wrote to stderr: %q", r.stderr)
	}
	wantDates("after update", map[string]string{"a.txt": "2027-01-01 kept",
		"docs/2023-03 invoice.pdf": "2026-03-31 expired", "docs/c.txt": " undated",
		"📷 Pictures/🏖️ beach.jpg": "forever forever"})

	// The same CSV again changes nothing. Editing it again replaces what it set; a period on a file without a
	// file_date is refused; typing in keep_until is refused; a blank retention clears one only once confirmed, so
	// with no terminal nothing is recorded.
	contains("update again", filo(ExitError, "", false, "update", r1).stdout, "3 rows unchanged")
	editCSV(t, r1, setRetention(map[string]string{"2023-03 invoice.pdf": "", "c.txt": "7y"}))
	editCSV(t, r1, setCells("file_date", map[string]string{"2023-03 invoice.pdf": ""}))
	editCSV(t, r1, setCells("keep_until", map[string]string{"a.txt": "2030-01-01"}))
	r = filo(ExitError, "", false, "update", r1)
	contains("re-edited", r.stdout, "docs/c.txt: retention 7y needs a file_date",
		`a.txt: keep_until was changed to "2030-01-01", but filo works it out; change retention instead`)
	contains("re-edited, no terminal", r.stdout, "[!] nothing recorded: there is no terminal to ask in")
	wantDates("re-edited, no terminal", map[string]string{"docs/2023-03 invoice.pdf": "2026-03-31 expired"})
	editCSV(t, r1, setCells("keep_until", map[string]string{"a.txt": ""}))
	editCSV(t, r1, setCells("file_date", map[string]string{"c.txt": "2026-01-15"}))
	r = filo(ExitOK, "y\n", true, "update", r1)
	contains("re-edited, confirmed", r.stdout, "[!] 1 retention is cleared by a blank cell:",
		"    3y          2026-03-31   docs/2023-03 invoice.pdf",
		"Apply the update? Nothing is recorded otherwise. [y/N/l]", "[ok] 1 file given a retention",
		"[ok] 1 retention cleared")
	wantDates("re-edited", map[string]string{"docs/c.txt": "2033-01-15 kept", "docs/2023-03 invoice.pdf": " undated"})

	// A day later, the re-export shows what was set, with keep_until worked out.
	setNow(t, day(12))
	r2 := filepath.Join(work, "r2.csv")
	filo(ExitOK, "", false, "export", "-o", r2)
	contains("re-export", string(mustRead(t, r2)), ",2026-01-15,c.txt,7y,,,,", ",1,2033-01-15,",
		",,🏖️ beach.jpg,forever,,,,", ",4,forever,", ",,a.txt,2027-01-01,,,,", ",1,2027-01-01,",
		",!2023-03-31,2023-03 invoice.pdf,,,,,") // its file_date was cleared: read from the name again

	// A file past its retention is listed by delete and the report.
	editCSV(t, r2, setRetention(map[string]string{"2023-03 invoice.pdf": "2026-11-10", "a.txt": "2027-02-01"}))
	filo(ExitOK, "", false, "update", r2)
	r = filo(ExitOK, "", false, "dispose")
	contains("delete", r.stdout, "Past their retention   1 file", "2026-11-10", "   docs/2023-03 invoice.pdf",
		"Nothing deleted: there is no terminal to ask in")
	contains("report", filo(ExitOK, "", false, "report").stdout, "[!] 1 past its retention: see filo dispose",
		"- 2 kept until a later date", "- 1 kept forever")

	// An older export cannot overwrite a retention changed from a later one.
	editCSV(t, r1, setRetention(map[string]string{"a.txt": "2029-01-01"}))
	contains("stale", filo(ExitError, "", false, "update", r1).stdout,
		"a.txt: its retention was changed after export #1; export again")

	// A file changed since the export is refused; once past its retention, a changed file needs a new one.
	r3 := filepath.Join(work, "r3.csv")
	filo(ExitOK, "", false, "export", in("docs"), "-o", r3)
	write("docs/c.txt", "changed")
	write("docs/2023-03 invoice.pdf", "changed too")
	filo(ExitOK, "", false, "scan")
	editCSV(t, r3, setRetention(map[string]string{"c.txt": "2027-06-30"}))
	contains("changed", filo(ExitError, "", false, "update", r3).stdout,
		"docs/c.txt: changed since export #3; export again")
	wantDates("changed", map[string]string{"docs/2023-03 invoice.pdf": "2026-11-10 changed"})
	contains("delete after a change", filo(ExitOK, "", false, "dispose").stdout, "No files are past their retention.")

	// A row added in the spreadsheet is refused.
	cells := strings.Split(strings.Split(string(mustRead(t, r3)), "\n")[1], ",")
	ex := cells[len(cells)-2] // the export ID its rows name
	if err := os.WriteFile(r3, append(mustRead(t, r3), []byte(",,,y,2027-01-01,,,,/x,m,1,,"+ex+",9999\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	contains("added row", filo(ExitError, "", false, "update", r3).stdout,
		"file 9999 is not in export #3 (rows cannot be added)")
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestUpdateNotAFilesCSV: a CSV without the combined CSV's columns is refused whole: one from the retention or tags
// exports (removed, roadmap 40; the register is read first, to tell it from a combined CSV that lost a column), from
// an older filo, or anything else.
func TestUpdateNotAFilesCSV(t *testing.T) {
	for _, tc := range []struct{ name, header string }{
		{"retention CSV", "id,export,directory,name,size,modified,file_date,retention,keep_until\n1,1,/x,a,1,m,,7y,\n"},
		{"tags CSV", "id,export,directory,name,size,modified,tags\n1,1,/x,a,1,m,urgent\n"},
		{"older filo", "id,export,directory,name,size,modified,keep_until\n"},
		{"anything", "a,b\n1,2\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			db := filepath.Join(dir, "filo.db")
			env := map[string]string{"FILO_DB": db}
			path := filepath.Join(dir, "x.csv")
			if err := os.WriteFile(path, []byte(tc.header), 0o600); err != nil {
				t.Fatal(err)
			}
			r := run(t, context.Background(), env, "update", path)
			if r.code != ExitError || !strings.Contains(r.stderr, "not a filo CSV: the header needs id, export, "+
				"retention, trigger, tags and covers columns") {
				t.Errorf("code %d\n%s", r.code, r.stderr)
			}
		})
	}
}

// TestUpdateGolden: filo update's whole plain output for the designed scenarios (docs/design/terminal-output.md):
// an update of retentions with refusals and the typo warning, a dry run, and a clear confirmed after listing with l.
func TestUpdateGolden(t *testing.T) {
	ct := newCLITest(t)
	setNow(t, time.Date(2026, 11, 14, 12, 0, 0, 0, time.Local))
	work, root, filo := ct.work, ct.root, ct.filo
	ct.write("receipts/2023-01-01 coffee.pdf", "coffee")
	ct.write("invoices/2019-03.pdf", "invoice")
	ct.write("notes/old draft.txt", "draft")
	ct.write("tax/2020 return.pdf", "tax")
	filo(ExitOK, "", false, "roots", "add", root)
	rcsv := filepath.Join(work, "r.csv")
	filo(ExitOK, "", false, "export", "-o", rcsv)
	editCSV(t, rcsv, accepting(setRetention(map[string]string{"2023-01-01 coffee.pdf": "7d", "2019-03.pdf": "2027-02-29",
		"old draft.txt": "7y", "2020 return.pdf": "forever"})))
	golden(t, "update-dry.txt", root, "$ filo update --dry-run r.csv\n"+filo(ExitError, "", false, "update", "--dry-run", rcsv).stdout)
	golden(t, "update.txt", root, "$ filo update r.csv\n"+filo(ExitError, "", false, "update", rcsv).stdout)
	// A new export shows the stored retentions; blanking two clears them: listed, l lists them again in full, then
	// yes.
	r2 := filepath.Join(work, "r2.csv")
	filo(ExitOK, "", false, "export", "-o", r2)
	editCSV(t, r2, setRetention(map[string]string{"2020 return.pdf": "", "2023-01-01 coffee.pdf": ""}))
	golden(t, "update-clear.txt", root, "$ filo update r2.csv\n"+filo(ExitOK, "l\ny\n", true, "update", r2).stdout)
}

// TestCSVTooLarge: filo update and filo duplicates apply refuse a CSV over sheet.MaxSize in one line, without
// reading it (the file is sparse: it takes no disk space).
func TestCSVTooLarge(t *testing.T) {
	for _, cmd := range [][]string{{"update"}, {"duplicates", "apply"}} {
		t.Run(strings.Join(cmd, " "), func(t *testing.T) {
			dir := t.TempDir()
			env := map[string]string{"FILO_DB": filepath.Join(dir, "filo.db")}
			big := filepath.Join(dir, "big.csv")
			if err := os.WriteFile(big, []byte("id,export,retention\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(big, sheet.MaxSize+1); err != nil {
				t.Fatal(err)
			}
			r := run(t, context.Background(), env, append(cmd, big)...)
			if r.code != ExitError || !strings.Contains(r.stderr, sheet.ErrTooLarge.Error()) {
				t.Errorf("code %d\n%s", r.code, r.stderr)
			}
		})
	}
}

// TestRefusalProblemsExportPrefix: in a CSV that mixes exports, a refusal says its export whether or not its file has
// a path (one with none said only "file N").
func TestRefusalProblemsExportPrefix(t *testing.T) {
	refusals := []store.Refusal{
		{Line: 2, FileID: 9, Reason: next.Text("gone"), Group: 1, Export: 1},
		{Line: 3, FileID: 7, Path: "/r/a", Reason: next.Text("changed"), Group: 2, Export: 2},
	}
	got := refusalProblems([]string{"/r"}, nil, refusals)
	want := []view.Problem{
		{Line: 2, Group: 1, Reason: view.Says("export #1: file 9: gone")},
		{Line: 3, Group: 2, Root: "/r", Rel: "a", Reason: view.Says("export #2: changed")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
