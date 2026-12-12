package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/tags"
)

// TestFilingExamples: a file that appeared directly in a directory after its root's first scan and later had another
// path is an example, filed as its first path outside the directory or its last name in it, with its date, policy,
// own retention, cover and tags; a file there at the first scan, one never moved, and one renamed back are not; the
// scope keeps the examples whose inbox is at or under a directory.
func TestFilingExamples(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("inbox/old.pdf", "h0")}}) // the root's first scan
	e.apply(Changes{New: []NewFile{f("inbox/Bill 03.10.2026.pdf", "h1"), f("inbox/b.pdf", "h2"), f("inbox/c.pdf", "h3"),
		f("other/d.pdf", "h4"), f("inbox/e.pdf", "h5"), f("inbox/g.pdf", "h6"), f("inbox/back.pdf", "h7")}})
	move := func(from, to string) {
		t.Helper()
		k := e.known()[from]
		e.apply(Changes{Close: []int64{k.PathID}, Open: []OpenPath{{FileID: k.FileID, Path: to}}})
	}
	move("inbox/old.pdf", "received/old.pdf")
	move("inbox/Bill 03.10.2026.pdf", "received/2026/10/2026-10-03 Bill.pdf")
	move("inbox/b.pdf", "inbox/b2.pdf")
	move("inbox/b2.pdf", "inbox/b3.pdf")
	move("inbox/c.pdf", "inbox/c2.pdf")
	move("inbox/c2.pdf", "x/c2.pdf")
	move("x/c2.pdf", "y/c3.pdf")
	move("other/d.pdf", "inbox/d.pdf")
	move("inbox/back.pdf", "inbox/back2.pdf")
	move("inbox/back2.pdf", "inbox/back.pdf")
	move("inbox/g.pdf", "z/g.pdf")
	e.apply(Changes{Close: []int64{e.known()["z/g.pdf"].PathID}}) // gone since
	e.addRule("received", "*", "bills")
	e.onPolicy("received/2026/10/2026-10-03 Bill.pdf", "bills", "2026-10-03")
	e.setOwn("inbox/b3.pdf", "2026-01-02", "1y")
	e.onCover("inbox/b3.pdf", "2026")
	bill := e.known()["received/2026/10/2026-10-03 Bill.pdf"].FileID
	if _, err := e.s.TagFiles(e.ctx, []int64{bill}, []tags.Tag{{Key: "type", Value: "bill"}, {Value: "paid"}},
		policyNow); err != nil {
		t.Fatal(err)
	}
	show := func(x FilingExample) string {
		var ts []string
		for _, tg := range x.Tags {
			ts = append(ts, tg.String())
		}
		return fmt.Sprintf("%s|%s -> %s|%s now=%s date=%s pol=%s own=%t cov=%t tags=%s", x.Inbox, x.Name, x.FiledDir,
			x.FiledName, x.Current, x.FileDate, x.Policy, x.OwnRetention, x.Covered, strings.Join(ts, ","))
	}
	list := func(rootID int64, dir string) []string {
		t.Helper()
		xs, err := e.s.FilingExamples(e.ctx, rootID, dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range xs {
			if x.RootPath != e.root.Path || x.Seen == 0 {
				t.Errorf("example %s: root %q, seen %d", x.Name, x.RootPath, x.Seen)
			}
			out = append(out, show(x))
		}
		return out
	}
	all := []string{
		"inbox|Bill 03.10.2026.pdf -> received/2026/10|2026-10-03 Bill.pdf now=received/2026/10/2026-10-03 Bill.pdf " +
			"date=2026-10-03 pol=bills own=false cov=false tags=paid,type:bill",
		"inbox|b.pdf -> inbox|b3.pdf now=inbox/b3.pdf date=2026-01-02 pol= own=true cov=true tags=",
		"inbox|c.pdf -> x|c2.pdf now=y/c3.pdf date= pol= own=false cov=false tags=",
		"other|d.pdf -> inbox|d.pdf now=inbox/d.pdf date= pol= own=false cov=false tags=",
		"inbox|g.pdf -> z|g.pdf now= date= pol= own=false cov=false tags=",
	}
	if got := list(0, ""); !slices.Equal(got, all) {
		t.Errorf("FilingExamples:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(all, "\n"))
	}
	if got := list(e.root.ID, ""); !slices.Equal(got, all) {
		t.Errorf("FilingExamples in the root:\n%s", strings.Join(got, "\n"))
	}
	inbox := slices.DeleteFunc(slices.Clone(all), func(s string) bool { return strings.HasPrefix(s, "other|") })
	if got := list(e.root.ID, "inbox"); !slices.Equal(got, inbox) {
		t.Errorf("FilingExamples under inbox:\n%s", strings.Join(got, "\n"))
	}
	if got := list(e.root.ID, "in"); len(got) != 0 {
		t.Errorf("FilingExamples under in: %q, want none", got)
	}
}
