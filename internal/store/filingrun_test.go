package store

import (
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/tags"
)

// TestInboxFiles: the present regular files directly in an inbox, not those in its subdirectories or in a directory
// whose name only starts the same, each with its tags, and marked once filed or with a question waiting; one file
// read by its ID, and the path it arrived and was filed as kept with its questions.
func TestInboxFiles(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("inbox/a.pdf", "h1"), f("inbox/b.pdf", "h2"), f("inbox/sub/c.pdf", "h3"),
		f("inbox0/d.pdf", "h4"), f("inbox-x/e.pdf", "h5"), f("top.pdf", "h6"),
		{Path: "inbox/link", Kind: "symlink", LinkTarget: "/elsewhere"}}})
	k := e.known()
	a, b := k["inbox/a.pdf"], k["inbox/b.pdf"]
	if _, err := e.s.TagFiles(e.ctx, []int64{a.FileID}, []tags.Tag{mustTag(t, "type:bill")}, tagNow); err != nil {
		t.Fatal(err)
	}
	r := e.addFilingRule(e.filingRule("inbox", "{1}.pdf"))
	run := e.s.BeginRenameRun(time.Now())
	if err := run.Filed(e.ctx, b.FileID, e.root.ID, "inbox/B.PDF", "inbox/b.pdf", r, []string{QuestionFileDate},
		policyNow); err != nil {
		t.Fatal(err)
	}
	list := func(inbox string) string {
		fs, err := e.s.InboxFiles(e.ctx, e.root.ID, inbox)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range fs {
			s := f.Path
			if f.Filed {
				s += " filed"
			}
			if f.Waiting {
				s += " waiting"
			}
			for _, tg := range f.Tags {
				s += " " + tg.String()
			}
			if f.SinceUTC == "" {
				t.Errorf("%s: no time it was first seen", f.Path)
			}
			out = append(out, s)
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct{ inbox, want string }{
		{"inbox", "inbox/a.pdf type:bill, inbox/b.pdf filed waiting"},
		{"", "top.pdf"},
		{"inbox/sub", "inbox/sub/c.pdf"},
		{"nothing", ""},
	} {
		if got := list(c.inbox); got != c.want {
			t.Errorf("InboxFiles(%q) = %q, want %q", c.inbox, got, c.want)
		}
	}
	qs, err := e.s.FilingQuestions(e.ctx)
	if err != nil || len(qs) != 1 || qs[0].FiledAs != "inbox/b.pdf" || qs[0].Arrived != "inbox/B.PDF" ||
		qs[0].Field != QuestionFileDate {
		t.Errorf("FilingQuestions = %+v, %v: want b.pdf's file_date, arrived as inbox/B.PDF, filed as inbox/b.pdf", qs,
			err)
	}
	if x, ok, err := e.s.FilingFile(e.ctx, a.FileID); err != nil || !ok || x.Path != "inbox/a.pdf" ||
		len(x.Tags) != 1 || x.Filed {
		t.Errorf("FilingFile(a) = %+v, %v, %v", x, ok, err)
	}
	if _, ok, err := e.s.FilingFile(e.ctx, k["inbox/link"].FileID); ok || err != nil {
		t.Errorf("FilingFile(a symlink) = %v, %v: want not found", ok, err)
	}
	if err := run.Filed(e.ctx, a.FileID, e.root.ID, "inbox/a.pdf", "inbox/a.pdf", r, []string{"name"}, policyNow); err == nil {
		t.Error("filed with a question on no field")
	}
	if root, rel, err := e.s.LastFiled(e.ctx, r.RID); err != nil || root != e.root.Path || rel != "inbox/b.pdf" {
		t.Errorf("LastFiled = %q, %q, %v; want inbox/b.pdf", root, rel, err)
	}
	if root, rel, err := e.s.LastFiled(e.ctx, "none"); err != nil || root != "" || rel != "" {
		t.Errorf("LastFiled(no such rule) = %q, %q, %v; want none", root, rel, err)
	}
	if fp, err := e.s.FiledPlaces(e.ctx, e.root.ID, r.RID); err != nil || len(fp) != 1 ||
		fp[0] != (FiledPlace{Filed: "inbox/b.pdf", Now: "inbox/b.pdf", SameRoot: true}) {
		t.Errorf("FiledPlaces = %+v, %v; want b.pdf, filed there and still there", fp, err)
	}
	if fp, err := e.s.FiledPlaces(e.ctx, e.root.ID+1, r.RID); err != nil || len(fp) != 1 || fp[0].SameRoot {
		t.Errorf("FiledPlaces(another root) = %+v, %v; want b.pdf, in another root", fp, err)
	}
	// Filed again (a question settled later moved it): its last filed event is where it was filed.
	if err := run.Filed(e.ctx, b.FileID, e.root.ID, "inbox/B.PDF", "received/b.pdf", r, nil, policyNow); err != nil {
		t.Fatal(err)
	}
	if fp, err := e.s.FiledPlaces(e.ctx, e.root.ID, r.RID); err != nil || len(fp) != 1 || fp[0].Filed != "received/b.pdf" {
		t.Errorf("FiledPlaces once filed again = %+v, %v; want b.pdf once, filed to received/b.pdf", fp, err)
	}
	if qs, err := e.s.FilingQuestions(e.ctx); err != nil || len(qs) != 1 || qs[0].FiledAs != "received/b.pdf" {
		t.Errorf("FilingQuestions once filed again = %+v, %v: want filed as received/b.pdf", qs, err)
	}
}

// TestFilingMove: a rename or move filing asks for is checked as filo update's is: the new path's rules, another
// file's path; the file's own path needs nothing; a file no longer present is refused. Made, it is
// recorded as filing's.
func TestFilingMove(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("inbox/a.pdf", "h1"), f("received/b.pdf", "h2"), f("inbox/gone.pdf", "h3")}})
	k := e.known()
	a := k["inbox/a.pdf"]
	e.apply(Changes{Close: []int64{k["inbox/gone.pdf"].PathID}})
	refuseHidden := func(oldRel, newRel string, includeHidden bool, ignore []string) string {
		if strings.Contains(newRel, "/.") {
			return "hidden"
		}
		return ""
	}
	for _, c := range []struct {
		dir, name, why string
		file           int64
	}{
		{"received", "b.pdf", "b.pdf is another file's name in received/", a.FileID},
		{"received", ".a.pdf", "hidden", a.FileID},
		{"inbox", "a.pdf", "", a.FileID},
		{"received", "a.pdf", "no longer present", k["inbox/gone.pdf"].FileID},
	} {
		rn, why, err := e.s.FilingMove(e.ctx, c.file, c.dir, c.name, refuseHidden)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(why.Text, c.why) || (c.why == "") != (why.Text == "") {
			t.Errorf("%s/%s: why %q, want %q", c.dir, c.name, why.Text, c.why)
		}
		if rn != nil && (c.why != "" || c.dir == "inbox") {
			t.Errorf("%s/%s: a rename %+v", c.dir, c.name, rn)
		}
	}
	rn, why, err := e.s.FilingMove(e.ctx, a.FileID, "received/2026", "2026-10-03 a.pdf", refuseHidden)
	if err != nil || rn == nil || why.Text != "" || rn.NewPath() != "received/2026/2026-10-03 a.pdf" {
		t.Fatalf("FilingMove = %+v, %q, %v", rn, why.Text, err)
	}
	started := time.Now()
	run := e.s.BeginRenameRun(started)
	if err := run.Filing().Renamed(e.ctx, rn.Candidate, rn.NewPath(), started); err != nil {
		t.Fatal(err)
	}
	if err := run.Finish(e.ctx, started.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if v := rawQueryString(t, e.db, `SELECT e.path || '|' || e.detail FROM events e WHERE e.kind = 'moved' AND
		e.file_id = `+itoa(a.FileID)); v != "received/2026/2026-10-03 a.pdf|moved by filo rules apply" {
		t.Errorf("event = %q", v)
	}
}
