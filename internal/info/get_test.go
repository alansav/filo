package info

import (
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
)

func TestValue(t *testing.T) {
	mtime := time.Date(2022, 2, 3, 9, 14, 0, 0, time.Local)
	f := File{Shown: store.Shown{FileItem: store.FileItem{RootPath: "/r", Path: "a.pdf", Kind: "file", Size: 188416,
		MtimeNS: mtime.UnixNano(), Hash: "3f9a", FileDate: "2022-01-31", Retention: "bills", Policy: "bills",
		PolicyValue: "7y", KeepUntil: "2029-01-31", Status: store.StatusKept}, Present: true,
		FirstSeenUTC: time.Date(2026, 11, 12, 12, 0, 0, 0, time.Local).UTC().Format(time.RFC3339)}}
	f.CoversFrom, f.CoversTo = "2022-01-01", "2022-01-31"
	want := map[string]string{"file-date": "2022-01-31", "covers": "2022-01", "retention": "bills", "keep-until": "2029-01-31",
		"status": "kept", "duplicates": "counted", "size": "188416", "modified": mtime.Format(time.RFC3339),
		"sha256": "3f9a", "root": "/r", "first-seen": "2026-11-12"}
	for _, fl := range Fields {
		if got := f.Value(fl.Flag); got != want[fl.Flag] {
			t.Errorf("%s = %q, want %q", fl.Flag, got, want[fl.Flag])
		}
	}
	f.Always = true
	if f.Value("duplicates") != "always" {
		t.Errorf("always: %q", f.Value("duplicates"))
	}
	f.Always, f.RecordSet = false, 3
	if f.Value("duplicates") != "records" {
		t.Errorf("records: %q", f.Value("duplicates"))
	}
	// Another copy a record, this one not: the content's decision is records.
	f.RecordSet = 0
	f.Copies = []store.DupCopy{{RecordSet: 4}}
	if f.Value("duplicates") != "records" {
		t.Errorf("records through another copy: %q", f.Value("duplicates"))
	}
	f.Copies = nil
	for _, tt := range []struct {
		name string
		mod  func(*File)
	}{{"never read", func(g *File) { g.Hash = "" }}, {"empty", func(g *File) { g.Size = 0 }}} {
		g := f
		tt.mod(&g)
		if g.Value("duplicates") != "" {
			t.Errorf("%s: duplicates %q, want none", tt.name, g.Value("duplicates"))
		}
	}
	g := f
	g.MtimeNS = 0
	if g.Value("modified") != "" {
		t.Errorf("no mtime: %q", g.Value("modified"))
	}
	f.Present = false
	if f.Value("status") != "missing" {
		t.Errorf("missing: %q", f.Value("status"))
	}
	f.DeletedUTC = "2026-11-16T10:00:00Z"
	if f.Value("status") != "deleted" {
		t.Errorf("deleted: %q", f.Value("status"))
	}
	f.FileDate, f.Kind = "", "symlink"
	if f.Value("file-date") != "" || f.Value("duplicates") != "" {
		t.Errorf("empty values: %q %q", f.Value("file-date"), f.Value("duplicates"))
	}
}

// TestCoverPeriod: a keep_until counted from the cover's end says so; one counted from a later file_date, from no
// period, from an open cover, or ended sooner by a fired trigger does not.
func TestCoverPeriod(t *testing.T) {
	for _, tc := range []struct {
		name                                        string
		fileDate, from, to, retention, policy, keep string
		want                                        string
	}{
		{"from the cover's end", "2026-12-06", "2026-12-14", "2027-12-13", "1y", "", "2028-12-13", "1y"},
		{"no file_date", "", "2025-04-06", "2026-04-05", "6y", "", "2032-04-05", "6y"},
		{"a policy's period", "", "2026-10-01", "2026-10-31", "bills", "7y", "2033-10-31", "7y"},
		{"the file_date is later", "2026-11-02", "2026-10-01", "2026-10-31", "7y", "", "2033-11-02", ""},
		{"a fixed date", "", "2026-10-01", "2026-10-31", "2030-01-01", "", "2030-01-01", ""},
		{"no end", "2026-12-06", "2026-12-06", "9999-12-31", "1y", "", "", ""},
		{"no cover", "2026-12-06", "", "", "1y", "", "2027-12-06", ""},
		{"a fired trigger sooner", "", "2026-10-01", "2026-10-31", "7y", "", "2027-03-01", ""},
	} {
		it := store.FileItem{FileDate: tc.fileDate, CoversFrom: tc.from, CoversTo: tc.to, Retention: tc.retention,
			KeepUntil: tc.keep}
		if tc.policy != "" {
			it.Policy, it.PolicyValue = tc.retention, tc.policy
		}
		if got := (File{Shown: store.Shown{FileItem: it}}).CoverPeriod(); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
