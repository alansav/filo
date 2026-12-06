package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/find"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
	"github.com/alansav/filo/internal/view"
)

func TestRenderFind(t *testing.T) {
	day := func(d int) int64 { return time.Date(2026, 10, d, 12, 0, 0, 0, time.Local).UnixNano() }
	docs, archive := "/home/u/Documents", "/mnt/archive"
	file := func(root, rel string, size int64, d int) find.File {
		return find.File{FoundFile: store.FoundFile{Root: root, Rel: rel, Size: size, MtimeNS: day(d)}}
	}
	bill := file(docs, "received/2026/10/gas bill.pdf", 188416, 3)
	locked := file(docs, "house/gas safety.pdf", 2048, 4)
	locked.Unreadable, locked.Links = true, 1
	old := file(archive, "tax/2018 return.pdf", 500, 5)
	tagged := bill
	tagged.Tags = []tags.Tag{{Key: "sender", Value: "Acme Energy"}, {Key: "type", Value: "bill"}}
	lockedTagged := locked // a bare tag that reads like a note
	lockedTagged.Tags = []tags.Tag{{Value: "could not be read"}}
	coveredTagged := tagged
	coveredTagged.Covers = []covers.Cover{{From: "2026-10-01", To: "2026-10-31"}}
	coveredLocked := locked // its links' two covers
	coveredLocked.Covers = []covers.Cover{{From: "2026-10-01", To: "2026-10-31"}, {From: "2026-12-14", To: covers.OpenEnd}}
	for _, tc := range []struct {
		name    string
		files   []find.File
		pattern string
		tagged  string
		where   view.Where
		before  string
		want    string
	}{
		{"one root", []find.File{locked, bill}, "*gas*", "", view.Where{Roots: []string{docs}}, "", "" +
			"Found   2 files . 186 KiB . named *gas* . ~/Documents\n" +
			"\n" +
			"    modified        size\n" +
			"    2026-10-04   2.0 KiB   house/gas safety.pdf   could not be read; and 1 hard link, the same file\n" +
			"    2026-10-03   184 KiB   received/2026/10/gas bill.pdf\n"},
		{"under a directory, no name", []find.File{bill}, "", "", view.Where{Roots: []string{docs}, Under: "received"}, "", "" +
			"Found   1 file . 184 KiB . ~/Documents, under received/\n" +
			"\n" +
			"    modified        size\n" +
			"    2026-10-03   184 KiB   received/2026/10/gas bill.pdf\n"},
		{"several roots", []find.File{bill, old}, "*.pdf", "", view.Where{Roots: []string{docs, archive}}, "", "" +
			"Found   2 files . 184 KiB . named *.pdf . 2 roots\n" +
			"\n" +
			"    modified        size\n" +
			"  ~/Documents\n" +
			"    2026-10-03   184 KiB   received/2026/10/gas bill.pdf\n" +
			"  /mnt/archive\n" +
			"    2026-10-05     500 B   tax/2018 return.pdf\n"},
		{"nothing found", nil, "*gaz*", "", view.Where{Roots: []string{docs}}, "", "" +
			"Found   no files . named *gaz* . ~/Documents\n" +
			"\n" +
			"Next: check the name: * matches any run of characters, and case is ignored\n"},
		{"nothing at all", nil, "", "", view.Where{Roots: []string{docs}}, "", "" +
			"Found   no files . ~/Documents\n" +
			"\n"},
		{"not scanned first", []find.File{bill}, "", "", view.Where{Roots: []string{docs}},
			"not scanned first: as of the last scan, 2026-11-21 09:00", "" +
				"Found   1 file . 184 KiB . ~/Documents\n" +
				"  - not scanned first: as of the last scan, 2026-11-21 09:00\n" +
				"\n" +
				"    modified        size\n" +
				"    2026-10-03   184 KiB   received/2026/10/gas bill.pdf\n"},
		{"by tag, with tags after the path", []find.File{tagged, locked}, "", "sender:*gas*", view.Where{Roots: []string{docs}},
			"", "" +
				"Found   2 files . 186 KiB . tagged sender:*gas* . ~/Documents\n" +
				"\n" +
				"    modified        size\n" +
				"    2026-10-03   184 KiB   received/2026/10/gas bill.pdf   sender:Acme Energy; type:bill\n" +
				"    2026-10-04   2.0 KiB   house/gas safety.pdf   could not be read; and 1 hard link, the same file\n"},
		{"tags and filo's notes", []find.File{lockedTagged}, "", "", view.Where{Roots: []string{docs}}, "", "" +
			"Found   1 file . 2.0 KiB . ~/Documents\n" +
			"\n" +
			"    modified        size\n" +
			"    2026-10-04   2.0 KiB   house/gas safety.pdf   could not be read   (could not be read; and 1 hard link, " +
			"the same file)\n"},
		{"covers: first among filo's notes, after the tags", []find.File{coveredTagged, coveredLocked}, "", "",
			view.Where{Roots: []string{docs}}, "", "" +
				"Found   2 files . 186 KiB . ~/Documents\n" +
				"\n" +
				"    modified        size\n" +
				"    2026-10-03   184 KiB   received/2026/10/gas bill.pdf   sender:Acme Energy; type:bill   " +
				"(covers 2026-10)\n" +
				"    2026-10-04   2.0 KiB   house/gas safety.pdf   covers 2026-10, 2026-12-14..; could not be read; " +
				"and 1 hard link, the same file\n"},
		{"nothing found by tag", nil, "", "type:invoice", view.Where{Roots: []string{docs}}, "", "" +
			"Found   no files . tagged type:invoice . ~/Documents\n" +
			"\n" +
			"Next: check the tags: filo tags lists them; key: finds any value, and * any run of characters\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			q := find.Query{Name: tc.pattern}
			if tc.tagged != "" {
				ts, err := tags.ParseSearch(tc.tagged)
				if err != nil {
					t.Fatal(err)
				}
				q.Tagged = []tags.Search{ts}
			}
			renderFind(view.New(view.Options{Out: &b, Home: "/home/u"}), tc.files, q, tc.where, tc.before)
			if b.String() != tc.want {
				t.Errorf("got\n%s\nwant\n%s", b.String(), tc.want)
			}
		})
	}
}
