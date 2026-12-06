package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// scanDay matches the dates the tour's scans write, which are the real day: only there, so a fixed date in the tour
// that happens to be today is left as it is.
var scanDay = regexp.MustCompile(`(unchanged since the last scan \(|first seen  )\d{4}-\d\d-\d\d`)

// TestReadmeTour: the tour in README.md, run in order on an invented home directory, at a terminal (paths show as
// ~/…), with FILO_DB naming the register's default place (~/.local/share/filo/filo.db), so no --db is shown (the
// default itself is found from the process's environment, which a test does not change; TestDefaultDBPath covers
// it). Its output is testdata/readme-tour.txt, and the README's output blocks are excerpts of it
// (TestDesignExamplesAreGoldenOutput reads README.md too). The times of the scans, which are the real time, are shown
// as 09:30 on the tour's day, their durations as under 0.1 s, and the home directory, where Filo prints it in full,
// as /home/you.
func TestReadmeTour(t *testing.T) {
	ct := newCLITest(t)
	day := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	setNow(t, day)
	ct.env["HOME"] = ct.root
	data := ct.in(".local/share/filo")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	ct.env["FILO_DB"] = filepath.Join(data, "filo.db")

	modified := time.Date(2026, 12, 1, 18, 45, 0, 0, time.Local)
	for rel, content := range map[string]string{
		"Documents/bills/2024-01-15 Acme Energy.pdf": "Acme Energy, January 2024",
		"Documents/bills/2024-02-15 Acme Energy.pdf": "Acme Energy, February 2024",
		"Documents/bills/Riverside Water.pdf":        "Riverside Water, 2024",
		"Documents/car/insurance.pdf":                "car insurance",
		"Documents/car/service history.pdf":          "the car's service history",
		"Downloads/setup.exe":                        "an installer, long since run",
		"Downloads/printer-driver.zip":               "a printer driver, installed",
		"Downloads/ticket.pdf":                       "a train ticket",
		"Pictures/2024/beach.jpg":                    "a day at the beach",
	} {
		ct.write(rel, content)
		if err := os.Chtimes(ct.in(rel), modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	bill1, bill2 := ct.in("Documents/bills/2024-01-15 Acme Energy.pdf"), ct.in("Documents/bills/2024-02-15 Acme Energy.pdf")
	csvPath := ct.in("downloads.csv")

	var out string
	step := func(title, stdin string, code int, args ...string) {
		t.Helper()
		out += "$ filo " + title + "\n" + ct.filo(code, stdin, true, args...).stdout + "\n"
	}

	// 1. Register everything.
	step("roots add ~", "", ExitOK, "roots", "add", ct.root)
	step("report", "", ExitOK, "report")
	// 2. A file's date.
	step(`info "Documents/bills/2024-01-15 Acme Energy.pdf"`, "", ExitOK, "info", bill1)
	step(`file set "Documents/bills/2024-01-15 Acme Energy.pdf" --file-date 2024-01-15`, "", ExitOK,
		"file", "set", bill1, "--file-date", "2024-01-15")
	// 3. Its retention, then both in one call.
	step(`file set "Documents/bills/2024-01-15 Acme Energy.pdf" --retention 7y`, "", ExitOK,
		"file", "set", bill1, "--retention", "7y")
	step(`file set "Documents/bills/2024-02-15 Acme Energy.pdf" --file-date 2024-02-15 --retention 7y`, "", ExitOK,
		"file", "set", bill2, "--file-date", "2024-02-15", "--retention", "7y")
	// 4. Tags, and finding by them.
	step(`tag Documents/bills/*Acme* type:bill "sender:Acme Energy" year:2024`, "", ExitOK,
		"tag", bill1, bill2, "type:bill", "sender:Acme Energy", "year:2024")
	step("tag Documents/car/insurance.pdf urgent", "", ExitOK, "tag", ct.in("Documents/car/insurance.pdf"), "urgent")
	step("find --tag type:bill", "", ExitOK, "find", "--tag", "type:bill")
	// 5. Retention policies.
	step("retention add bills 7y", "", ExitOK, "retention", "add", "bills", "7y")
	step("file set Documents/bills/*Acme* --retention bills", "y\n", ExitOK, "file", "set", bill1, bill2, "--retention", "bills")
	step("retention set bills 10y", "y\n", ExitOK, "retention", "set", "bills", "10y")
	// 6. Triggers.
	step(`triggers add car-sold --description "when the sale of the car is confirmed"`, "", ExitOK,
		"triggers", "add", "car-sold", "--description", "when the sale of the car is confirmed")
	step(`file set Documents/car/*.pdf --trigger "1y after car-sold"`, "", ExitOK, "file", "set",
		ct.in("Documents/car/insurance.pdf"), ct.in("Documents/car/service history.pdf"), "--trigger", "1y after car-sold")
	step("triggers set car-sold --fired 2026-12-01", "y\n", ExitOK, "triggers", "set", "car-sold", "--fired", "2026-12-01")
	// 7. Many files at once: export, a spreadsheet, update.
	step("export ~/Downloads -o ~/downloads.csv", "", ExitOK, "export", ct.in("Downloads"), "-o", csvPath)
	editCSV(t, csvPath, func(row map[string]string) {
		switch row["name"] {
		case "setup.exe", "printer-driver.zip":
			row["retention"] = "2026-11-30"
		case "ticket.pdf":
			row["retention"] = "1y"
			row["file_date"] = "2026-10-03"
			row["tags"] = "type:ticket; trip:Lisbon"
		}
	})
	step("update ~/downloads.csv", "y\n", ExitOK, "update", csvPath)
	// 8. Dispose.
	step("dispose", "a\n", ExitOK, "dispose")
	// 9. A tag index.
	step("indexes add ~/Documents", "", ExitOK, "indexes", "add", ct.in("Documents"))

	day0 := day.Format("2006-01-02")
	out = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllStringFunc(out, func(s string) string {
		if s == modified.Format("2006-01-02 15:04") {
			return s
		}
		return day0 + " 09:30"
	})
	out = scanDay.ReplaceAllString(out, "${1}"+day0)
	out = took.ReplaceAllString(out, "under 0.1 s")
	golden(t, "readme-tour.txt", ct.root, strings.ReplaceAll(out, ct.root, "/home/you"))
}
