package tagindex

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

func tag(t *testing.T, s string) tags.Tag {
	t.Helper()
	tg, err := tags.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return tg
}

func file(t *testing.T, rel, date string, mtime time.Time, ts ...string) store.IndexFile {
	f := store.IndexFile{Rel: rel, FileDate: date, MtimeNS: mtime.UnixNano()}
	for _, s := range ts {
		f.Tags = append(f.Tags, tag(t, s))
	}
	return f
}

var bills = store.TagIndex{RootPath: "/home/u/Documents", Dir: "bills", Name: "index"}

// sample is a small index: two senders, a bare tag, a file with no sender and one with no tag; one file covers
// October, one has a cover with no end.
func sample(t *testing.T) []store.IndexFile {
	may := time.Date(2026, 5, 1, 23, 30, 0, 0, time.UTC)
	fs := []store.IndexFile{
		file(t, "bills/2026/09/gas.pdf", "2026-09-02", may, "urgent", "sender:Acme Energy", "type:bill"),
		file(t, "bills/2026/10/gas.pdf", "2026-10-03", may, "sender:Acme Energy", "type:bill"),
		file(t, "bills/water.pdf", "", may, "sender:Riverside Water"),
		file(t, "bills/note.txt", "", may, "type:note"),
		file(t, "bills/scan.pdf", "2026-05-01", may),
	}
	fs[1].Cover = covers.Cover{From: "2026-10-01", To: "2026-10-31"}
	fs[2].Cover = covers.Cover{From: "2026-04-06", To: covers.OpenEnd}
	return fs
}

// describe writes the data as lines, for comparing.
func describe(d Data) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", d.Name, d.Title)
	for i, f := range d.Files {
		fmt.Fprintf(&b, "file %d %s %s %d tags", i, f.Date, f.Rel, len(f.Tags))
		if !f.Cover.IsZero() {
			fmt.Fprintf(&b, " covers %s", f.Cover)
		}
		b.WriteString("\n")
	}
	for _, k := range append(d.Keys, d.Bare) {
		fmt.Fprintf(&b, "key %q %s %q files %d none %v\n", k.Key, k.Dir, k.Type, k.Files, k.None)
		for _, v := range k.Values {
			fmt.Fprintf(&b, "  %s %s %v\n", v.Tag, v.Page, v.Files)
		}
	}
	fmt.Fprintf(&b, "untagged %v\n", d.Untagged)
	return b.String()
}

// sampleDefs are the sample's keys' definitions: sender a string, type a list; a key no file here has is left out.
var sampleDefs = []store.TagKey{
	{Key: "invoice", Definition: tags.Definition{Type: tags.TypeString}},
	{Key: "sender", Definition: tags.Definition{Type: tags.TypeString}},
	{Key: "type", Definition: tags.Definition{Type: tags.TypeList}},
}

func TestBuild(t *testing.T) {
	d, err := Build(bills, sample(t), sampleDefs)
	if err != nil {
		t.Fatal(err)
	}
	want := `index bills
file 0 2026-10-03 2026/10/gas.pdf 2 tags covers 2026-10
file 1 2026-09-02 2026/09/gas.pdf 3 tags
file 2 2026-05-01 note.txt 1 tags
file 3 2026-05-01 scan.pdf 0 tags
file 4 2026-05-01 water.pdf 1 tags covers 2026-04-06..
key "sender" sender "string" files 3 none [2 3]
  sender:Acme Energy sender/acme-energy-` + PageName(tag(t, "sender:Acme Energy"))[12:20] + `.html [0 1]
  sender:Riverside Water sender/riverside-water-` + PageName(tag(t, "sender:Riverside Water"))[16:24] + `.html [4]
key "type" type "list" files 3 none [3 4]
  type:bill type/bill-` + PageName(tag(t, "type:bill"))[5:13] + `.html [0 1]
  type:note type/note-` + PageName(tag(t, "type:note"))[5:13] + `.html [2]
key "" _ "" files 1 none []
  urgent _/urgent-` + PageName(tag(t, "urgent"))[7:15] + `.html [1]
untagged [3]
`
	if got := describe(d); got != want {
		t.Errorf("Build =\n%s\nwant\n%s", got, want)
	}

	// The root itself: the files keep their paths, and the title is the root's name.
	root := store.TagIndex{RootPath: "/home/u/Documents", Name: "tags"}
	d, err = Build(root, sample(t)[:1], nil)
	if err != nil || d.Title != "Documents" || d.Name != "tags" || d.Files[0].Rel != "bills/2026/09/gas.pdf" {
		t.Errorf("Build of the root = %+v, %v", d, err)
	}

	// No files: an index with nothing in it, and the bare tags' directory still named.
	d, err = Build(bills, nil, nil)
	if err != nil || len(d.Files) != 0 || len(d.Keys) != 0 || d.Bare.Dir != BareDir {
		t.Errorf("Build of nothing = %+v, %v", d, err)
	}
}

func TestHash(t *testing.T) {
	d1, _ := Build(bills, sample(t), nil)
	d2, _ := Build(bills, sample(t), nil)
	if d1.Hash() != d2.Hash() {
		t.Error("the same data hashes differently")
	}
	changed := sample(t)
	changed[2].Tags = nil
	d3, _ := Build(bills, changed, nil)
	renamed := bills
	renamed.Name = "tags"
	d4, _ := Build(renamed, sample(t), nil)
	d5, _ := Build(bills, sample(t), sampleDefs) // a key's type changed
	closed := sample(t)
	closed[2].Cover.To = "2026-12-06" // a cover's end typed
	d6, _ := Build(bills, closed, nil)
	for _, d := range []Data{d3, d4, d5, d6} {
		if d.Hash() == d1.Hash() {
			t.Errorf("a change keeps the hash: %s", describe(d))
		}
	}
}

func TestPageName(t *testing.T) {
	for _, c := range []struct{ tag, slug string }{
		{"sender:Acme Energy", "acme-energy-"},
		{"sender:Acme-Energy", "acme-energy-"},
		{"sender:  Acme -- Energy!", "acme-energy-"},
		{"sender:Café", "caf-"},
		{"sender:東京ガス", ""},
		{"sender:" + strings.Repeat("ab ", 30), strings.Repeat("ab-", 13) + "a-"},
		{"_x", "x-"},
		{"index", "index-"},
	} {
		got := PageName(tag(t, c.tag))
		if !strings.HasPrefix(got, c.slug) || len(got) != len(c.slug)+8+len(".html") || strings.HasPrefix(got, "_") ||
			got == "index.html" {
			t.Errorf("PageName(%s) = %s, want %s + 8 hex digits", c.tag, got, c.slug)
		}
	}
	a, b := PageName(tag(t, "sender:Acme Energy")), PageName(tag(t, "sender:Acme-Energy"))
	if a == b {
		t.Errorf("two tags with one slug share a page: %s", a)
	}
	if c := PageName(tag(t, "sender:ACME ENERGY")); c != a {
		t.Errorf("a tag's page changes with its case: %s, %s", a, c)
	}
	if k := PageName(tag(t, "from:Acme Energy")); k == a {
		t.Errorf("one value under two keys has one page name: %s", k)
	}
}

func TestKeyDir(t *testing.T) {
	for _, c := range []struct{ key, want string }{
		{"", BareDir}, {"sender", "sender"}, {"project_2", "project_2"}, {"x-y", "x-y"},
	} {
		if got := keyDir(c.key); got != c.want {
			t.Errorf("keyDir(%q) = %q, want %q", c.key, got, c.want)
		}
	}
	nfc, nfd := keyDir("caf\u00e9"), keyDir("cafe\u0301")
	if nfc == nfd || !strings.HasPrefix(nfc, "caf.") || !strings.HasPrefix(nfd, "cafe.") || len(nfc) != len("caf.")+8 {
		t.Errorf("keyDir of café in two forms = %q, %q", nfc, nfd)
	}
	if d := keyDir("東京"); !strings.HasPrefix(d, "k.") || strings.ContainsFunc(d, func(r rune) bool { return r > 127 }) {
		t.Errorf("keyDir(東京) = %q", d)
	}
	d, err := Build(bills, []store.IndexFile{file(t, "bills/a.pdf", "", time.Now(), "café:x")}, nil)
	if err != nil || len(d.Keys) != 1 || !strings.HasPrefix(d.Keys[0].Values[0].Page, d.Keys[0].Dir+"/") ||
		!strings.HasPrefix(d.Keys[0].Dir, "caf.") {
		t.Errorf("Build with a non-ASCII key = %+v, %v", d.Keys, err)
	}
}
