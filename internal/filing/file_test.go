package filing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

const today = "2026-12-12"

var now = func() time.Time { return time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC) }

// filingEnv is a register with one root, scanned once with inbox/ empty, so the files written after arrive there.
type filingEnv struct {
	t    *testing.T
	ctx  context.Context
	s    *store.Store
	root string
	id   int64
}

func newFilingEnv(t *testing.T) *filingEnv {
	t.Helper()
	ctx := context.Background()
	dbDir := t.TempDir()
	if err := os.Chmod(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, store.Options{DBPath: filepath.Join(dbDir, "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &filingEnv{t: t, ctx: ctx, s: s, root: root}
	e.write("inbox/sub/old.pdf")
	r, err := s.AddRoot(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	e.id = r.ID
	e.scan()
	return e
}

func (e *filingEnv) write(rel string) {
	e.t.Helper()
	p := filepath.Join(e.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(rel), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *filingEnv) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(e.root, filepath.FromSlash(rel)))
	return err == nil
}

func (e *filingEnv) scan() {
	e.t.Helper()
	if _, err := reconcile.Scan(e.ctx, e.s, reconcile.Options{Target: e.root}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *filingEnv) rule(r store.FilingRule) store.FilingRule {
	e.t.Helper()
	r.RootID = e.id
	if r.Inbox == "" {
		r.Inbox = "inbox"
	}
	out, _, err := e.s.AddFilingRule(e.ctx, r, now())
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *filingEnv) plan() Plan {
	e.t.Helper()
	p, err := PlanFiling(e.ctx, e.s, 0, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

// file files each file of the plan unattended, and returns the outcomes.
func (e *filingEnv) file(fs []*File) []Outcome {
	e.t.Helper()
	fl := NewFiler(e.s, now, today)
	var out []Outcome
	for _, f := range fs {
		o, err := fl.File(e.ctx, f)
		if err != nil {
			e.t.Fatal(err)
		}
		out = append(out, o)
	}
	if err := fl.Finish(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	return out
}

// shown is a file as the register has it: its path, date, retention and tags.
func (e *filingEnv) shown(rel string) string {
	e.t.Helper()
	fs, err := e.s.InboxFiles(e.ctx, e.id, relDir(rel))
	if err != nil {
		e.t.Fatal(err)
	}
	for _, f := range fs {
		if f.Path == rel {
			var ts []string
			for _, t := range f.Tags {
				ts = append(ts, t.String())
			}
			return strings.Join([]string{f.FileDate, f.Policy, strings.Join(ts, ",")}, " | ")
		}
	}
	return "not there"
}

var bill = store.FilingRule{Matches: "Acme Energy Bill {date:D.M.YYYY}.pdf",
	RenameTo: "{YYYY}-{MM}-{DD} Acme Energy Bill.pdf", MoveTo: "received/{YYYY}/{MM}", FileDate: store.FileDateFromName,
	Policy: "bills", Tags: []store.FilingTag{{Key: "sender", Value: "Acme Energy"}, {Key: "type", Value: "bill"}}}

// TestPlanFiling: the files waiting in an inbox, filed only when one enabled rule matches and the name reads; the
// others reported, and each counted in the inbox's line; an inbox with only a disabled rule files nothing, and has
// a line only for its questions waiting.
func TestPlanFiling(t *testing.T) {
	e := newFilingEnv(t)
	for _, rel := range []string{"inbox/Acme Energy Bill 3.10.2026.pdf", "inbox/Acme Energy Bill 31.2.2026.pdf",
		"inbox/Scan 1 2.pdf", "inbox/other.pdf", "inbox/sub/new.pdf", "paused/a.pdf"} {
		e.write(rel)
	}
	e.scan()
	e.rule(bill)
	e.rule(store.FilingRule{Matches: "Scan {1...}.pdf", MoveTo: "scans"})
	e.rule(store.FilingRule{Matches: "Scan {1} {2}.pdf", MoveTo: "split"})
	paused := e.rule(store.FilingRule{Inbox: "paused", Matches: "a.pdf", MoveTo: "elsewhere", Disabled: true})
	p := e.plan()
	var files []string
	for _, f := range p.Files {
		files = append(files, f.In.Path)
	}
	if want := []string{"inbox/Acme Energy Bill 3.10.2026.pdf"}; !slices.Equal(files, want) {
		t.Errorf("files = %q, want %q", files, want)
	}
	var why []string
	for _, n := range p.NotFiled {
		why = append(why, n.In.Name()+": "+n.Reason.Text)
	}
	want := []string{"Acme Energy Bill 31.2.2026.pdf: the date in the name is not a date",
		"Scan 1 2.pdf: more than one rule matches it, so which files it would be a guess"}
	if !slices.Equal(why, want) {
		t.Errorf("not filed = %q, want %q", why, want)
	}
	if len(p.Inboxes) != 1 {
		t.Fatalf("inboxes = %+v, want inbox/ alone", p.Inboxes)
	}
	if c := p.Inboxes[0]; c.Inbox != "inbox" || c.ToFile != 1 || c.Stuck != 2 || c.NoRule != 1 || c.Questions != 0 ||
		c.OldestUTC == "" {
		t.Errorf("inbox count = %+v", c)
	}

	// A question waiting under the disabled rule is not asked, but its inbox's line counts it.
	fs, err := e.s.InboxFiles(e.ctx, e.id, "paused")
	if err != nil || len(fs) != 1 {
		t.Fatalf("paused/: %+v, %v", fs, err)
	}
	if err := e.s.AddFilingQuestions(e.ctx, fs[0].FileID, paused.ID, []string{store.QuestionCovers}, now()); err != nil {
		t.Fatal(err)
	}
	p = e.plan()
	if len(p.Inboxes) != 2 || len(p.Waiting) != 0 {
		t.Fatalf("inboxes = %+v, waiting %d; want paused/ counted, nothing asked", p.Inboxes, len(p.Waiting))
	}
	if c := p.Inboxes[1]; c.Inbox != "paused" || c.Questions != 1 || c.ToFile+c.Stuck+c.NoRule != 0 {
		t.Errorf("paused/ count = %+v, want its question alone", c)
	}
}

// TestFile: a file filed unattended is moved where its rule says, given its date, retention and tags, and recorded
// as filed, so it is not filed again; one whose new path is taken on disk is left as it was, not recorded.
func TestFile(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Acme Energy Bill 3.10.2026.pdf")
	e.write("inbox/acme energy bill 5.11.2026.pdf")
	e.scan()
	e.write("received/2026/11/2026-11-05 Acme Energy Bill.pdf") // after the scan: the register does not know it
	e.rule(bill)
	p := e.plan()
	if len(p.Files) != 2 {
		t.Fatalf("files = %d, want 2", len(p.Files))
	}
	os := e.file(p.Files)
	done := "received/2026/10/2026-10-03 Acme Energy Bill.pdf"
	if o := os[0]; !o.Moved() || o.To != done || !o.Set || len(o.Tagged) != 2 || len(o.Waiting) != 0 ||
		len(o.Policies) != 0 {
		t.Errorf("filed: %+v", o)
	}
	if !e.exists(done) || e.exists("inbox/Acme Energy Bill 3.10.2026.pdf") {
		t.Error("the file was not moved on disk")
	}
	if got, want := e.shown(done), "2026-10-03 | bills | sender:Acme Energy,type:bill"; got != want {
		t.Errorf("filed file = %q, want %q", got, want)
	}
	if o := os[1]; o.Moved() || o.NotFiled.Text == "" {
		t.Errorf("a taken name: %+v, want not filed", o)
	}
	if got := e.shown("inbox/acme energy bill 5.11.2026.pdf"); got != " |  | " {
		t.Errorf("the file not filed = %q, want it as it was", got)
	}
	p = e.plan()
	if len(p.Files) != 1 || p.Files[0].In.Name() != "acme energy bill 5.11.2026.pdf" {
		t.Errorf("after filing: files %+v, want the one not filed alone", p.Files)
	}
}

// TestFileTagValues: a tag's value is filled from the name's parts and its date; one that cannot be a tag once
// filled is not given, and is reported.
func TestFileTagValues(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/British-Gas-Invoice_2026-12-15.pdf")
	e.write("inbox/A*B-Invoice_2026-12-16.pdf")
	e.scan()
	e.rule(store.FilingRule{Matches: "{issuer...}-Invoice_{date:YYYY-MM-DD}.pdf", FileDate: store.FileDateFromName,
		Tags: []store.FilingTag{{Key: "sender", Value: "{issuer}"}, {Key: "year", Value: "{YYYY}"},
			{Key: "type", Value: "{{bill}"}}})
	os := e.file(e.plan().Files)
	if len(os) != 2 {
		t.Fatalf("outcomes = %d, want 2", len(os))
	}
	got := e.shown("inbox/British-Gas-Invoice_2026-12-15.pdf")
	if want := "2026-12-15 |  | sender:British-Gas,type:{bill},year:2026"; got != want {
		t.Errorf("filed file = %q, want %q", got, want)
	}
	o := os[0]
	if !strings.HasPrefix(o.From, "inbox/A*B") {
		o = os[1]
	}
	if len(o.Misfits) != 1 || len(o.Tagged) != 2 {
		t.Errorf("a value that is no tag: tagged %v, misfits %+v; want 2 and 1", o.Tagged, o.Misfits)
	}
}

// TestFileNeverReplaces: a file that has a date and a retention keeps them; its own date fills the templates.
func TestFileNeverReplaces(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Acme Energy Bill 3.10.2026.pdf")
	e.scan()
	fs, err := e.s.InboxFiles(e.ctx, e.id, "inbox")
	if err != nil || len(fs) != 1 {
		t.Fatal(fs, err)
	}
	if _, err := e.s.SetFiles(e.ctx, []int64{fs[0].FileID}, store.SetValues{FileDate: "2026-09-30",
		SetFileDate: true, Retention: "1y", SetRetention: true}, now(), today, store.SetOptions{}); err != nil {
		t.Fatal(err)
	}
	e.rule(bill)
	os := e.file(e.plan().Files)
	done := "received/2026/09/2026-09-30 Acme Energy Bill.pdf"
	if len(os) != 1 || os[0].To != done {
		t.Fatalf("filed: %+v, want it at %s", os, done)
	}
	if got, want := e.shown(done), "2026-09-30 |  | sender:Acme Energy,type:bill"; got != want {
		t.Errorf("filed file = %q, want %q", got, want)
	}
}

// TestFileAsked: the fields a rule asks are asked in order, the date first; a new directory waiting on the date is
// not asked but settled by it. Filed unattended, they wait as questions and the file stays; the next run asks them
// wherever the file is, and an answered date moves it.
func TestFileAsked(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Scan 0042.pdf")
	e.write("inbox/Scan 0043.pdf")
	e.scan()
	e.rule(store.FilingRule{Matches: "Scan {1}.pdf", MoveTo: "scans/{YYYY}", FileDate: store.Asked,
		Covers: store.Asked, Policy: "receipts", Tags: []store.FilingTag{{Key: "shop", Value: store.Asked}, {Key: "type", Value: "receipt"}}})
	if _, err := e.s.SetPolicy(e.ctx, "receipts", "2y", now()); err != nil {
		t.Fatal(err)
	}
	p := e.plan()
	if len(p.Files) != 2 {
		t.Fatalf("files = %d, want 2", len(p.Files))
	}
	f := p.Files[0]
	if got, want := f.Pending(), []string{"file_date", "covers", "retention", "tag:shop", "move_to"}; !slices.Equal(got, want) {
		t.Errorf("pending = %q, want %q", got, want)
	}
	if got, want := f.Asks(), []string{"file_date", "covers", "tag:shop"}; !slices.Equal(got, want) {
		t.Errorf("asks = %q, want %q", got, want)
	}
	if err := f.Answer(e.ctx, e.s, "file_date", "2026-03-04"); err != nil {
		t.Fatal(err)
	}
	f.Skip("covers")
	if got, want := f.Asks(), []string{"tag:shop"}; !slices.Equal(got, want) {
		t.Errorf("asks after the date = %q, want %q", got, want)
	}
	if dir, name, known := f.Place(); !known || dir != "scans/2026" || name != "Scan 0042.pdf" {
		t.Errorf("place = %s %s %v", dir, name, known)
	}
	if err := f.Answer(e.ctx, e.s, "tag:shop", "Corner Shop"); err != nil {
		t.Fatal(err)
	}
	os := e.file(p.Files)
	if o := os[0]; o.To != "scans/2026/Scan 0042.pdf" || !slices.Equal(o.Waiting, []string{"covers"}) {
		t.Errorf("answered: %+v", o)
	}
	if got, want := e.shown("scans/2026/Scan 0042.pdf"), "2026-03-04 | receipts | shop:Corner Shop,type:receipt"; got != want {
		t.Errorf("answered file = %q, want %q", got, want)
	}
	if o := os[1]; o.Moved() || !slices.Equal(o.Waiting, []string{"file_date", "covers", "retention", "tag:shop",
		"move_to"}) {
		t.Errorf("unattended: %+v", o)
	}
	if got, want := e.shown("inbox/Scan 0043.pdf"), " |  | type:receipt"; got != want {
		t.Errorf("unattended file = %q, want %q", got, want)
	}

	p = e.plan()
	if len(p.Files) != 0 || len(p.Waiting) != 2 || p.Inboxes[0].Questions != 2 {
		t.Fatalf("next run: files %d, waiting %d, %+v", len(p.Files), len(p.Waiting), p.Inboxes)
	}
	w := p.Waiting[1]
	if w.In.Path != "inbox/Scan 0043.pdf" || !slices.Equal(w.Asks(), []string{"file_date", "covers", "tag:shop"}) {
		t.Fatalf("waiting: %s asks %q", w.In.Path, w.Asks())
	}
	if err := w.Answer(e.ctx, e.s, "file_date", "2025-01-02"); err != nil {
		t.Fatal(err)
	}
	os = e.file([]*File{w})
	if o := os[0]; o.To != "scans/2025/Scan 0043.pdf" || !slices.Equal(o.Settled, []string{"file_date", "retention",
		"move_to"}) || !slices.Equal(o.Waiting, []string{"covers", "tag:shop"}) {
		t.Errorf("settled: %+v", o)
	}
	if got, want := e.shown("scans/2025/Scan 0043.pdf"), "2025-01-02 | receipts | type:receipt"; got != want {
		t.Errorf("settled file = %q, want %q", got, want)
	}
}

// TestWaitingMovedByHand: a file moved by hand while its new directory waited for the date keeps its place once
// the date is answered: the move is dropped. A file gone has its questions listed to drop.
func TestWaitingMovedByHand(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Scan 1.pdf")
	e.write("inbox/Scan 2.pdf")
	e.scan()
	e.rule(store.FilingRule{Matches: "Scan {1}.pdf", MoveTo: "scans/{YYYY}", FileDate: store.Asked})
	e.file(e.plan().Files)
	if err := os.Rename(filepath.Join(e.root, "inbox", "Scan 1.pdf"), filepath.Join(e.root, "mine.pdf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.root, "inbox", "Scan 2.pdf")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	p := e.plan()
	if len(p.Waiting) != 1 || len(p.Gone) != 1 {
		t.Fatalf("waiting %d, gone %d: want 1 each", len(p.Waiting), len(p.Gone))
	}
	w := p.Waiting[0]
	if !w.MovedByHand() || w.In.Path != "mine.pdf" {
		t.Fatalf("waiting: %s, moved by hand %v", w.In.Path, w.MovedByHand())
	}
	if err := w.Answer(e.ctx, e.s, "file_date", "2026-01-01"); err != nil {
		t.Fatal(err)
	}
	fl := NewFiler(e.s, now, today)
	o, err := fl.File(e.ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if err := fl.DropGone(e.ctx, p.Gone[0]); err != nil {
		t.Fatal(err)
	}
	if err := fl.Finish(e.ctx); err != nil {
		t.Fatal(err)
	}
	if o.Moved() || !o.Dropped || len(o.Waiting) != 0 {
		t.Errorf("moved by hand: %+v", o)
	}
	if p := e.plan(); len(p.Waiting)+len(p.Gone) != 0 {
		t.Errorf("questions left: %d waiting, %d gone", len(p.Waiting), len(p.Gone))
	}
}

// TestAnswer: each field's answer is checked; one that is not a value of the field is refused with what it takes.
func TestAnswer(t *testing.T) {
	e := newFilingEnv(t)
	if err := e.s.AddPolicy(e.ctx, "bills", "7y", now()); err != nil {
		t.Fatal(err)
	}
	f := &File{In: store.InboxFile{Path: "inbox/a.pdf"}, Rule: store.FilingRule{FileDate: store.Asked,
		Covers: store.Asked}}
	for _, c := range []struct {
		field, text string
		ok          bool
	}{
		{"file_date", "2026-02-30", false},
		{"file_date", "3.10.2026", false},
		{"covers", "2026-10", true},
		{"covers", "Oct 2026", false},
		{"retention", "7y", true}, // the cover answered above counts
		{"retention", "bills", true},
		{"retention", "new-policy", true},
		{"retention", "seven years", false},
		{"tag:shop", "Corner  Shop", true},
		{"tag:shop", "", false},
		{"rename_to", "b.pdf", true},
		{"rename_to", "a/b.pdf", false},
		{"rename_to", "..", false},
		{"move_to", "received/2026/", true},
		{"move_to", ".", true},
		{"move_to", "a/../b", false},
		{"move_to", "a//b", false},
		{"name", "x", false},
	} {
		err := f.Answer(e.ctx, e.s, c.field, c.text)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrAnswer)) {
			t.Errorf("%s %q: err %v, want ok %v", c.field, c.text, err, c.ok)
		}
	}
	if f.answers["move_to"] != "" || f.answers["tag:shop"] != "Corner Shop" {
		t.Errorf("answers kept = %q", f.answers)
	}
	g := &File{In: store.InboxFile{Path: "inbox/a.pdf"}, Rule: store.FilingRule{FileDate: store.Asked}}
	if err := g.Answer(e.ctx, e.s, "retention", "bills"); !errors.Is(err, ErrAnswer) {
		t.Errorf("a period with no date or cover: err %v, want refused", err)
	}
}

// TestFileMisfit: a tag its key's definition will not take (a second value of a once key) is not given, and said;
// the rest of the filing is done.
func TestFileMisfit(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Acme Energy Bill 3.10.2026.pdf")
	e.scan()
	fs, err := e.s.InboxFiles(e.ctx, e.id, "inbox")
	if err != nil || len(fs) != 1 {
		t.Fatal(fs, err)
	}
	other, err := tags.Parse("sender:Someone Else")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.TagFiles(e.ctx, []int64{fs[0].FileID}, []tags.Tag{other}, now()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetKeySeveral(e.ctx, "sender", false, now()); err != nil {
		t.Fatal(err)
	}
	e.rule(bill)
	os := e.file(e.plan().Files)
	if o := os[0]; !o.Moved() || len(o.Misfits) != 1 || len(o.Tagged) != 1 || o.Tagged[0].String() != "type:bill" {
		t.Errorf("filed: %+v, want type:bill given and sender refused", o)
	}
}

// TestOldestDays: whole days since the oldest file waiting was first seen; none, or a time to come, is 0.
func TestOldestDays(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		oldest string
		want   int
	}{
		{"2026-11-01T11:00:00Z", 41},
		{"2026-12-12T01:00:00.5Z", 0},
		{"2026-12-13T00:00:00Z", 0},
		{"", 0},
	} {
		if got := (InboxCount{OldestUTC: c.oldest}).OldestDays(at); got != c.want {
			t.Errorf("OldestDays(%q) = %d, want %d", c.oldest, got, c.want)
		}
	}
}

// TestNameAndDirWaitTogether: a file moves only once its new name and directory are both known, so a rule that asks
// the name and knows the directory leaves both waiting; the name answered later moves it to the directory too.
func TestNameAndDirWaitTogether(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/statement.pdf")
	e.scan()
	e.rule(store.FilingRule{Matches: "statement.pdf", RenameTo: store.Asked, MoveTo: "statements"})
	os := e.file(e.plan().Files)
	if o := os[0]; o.Moved() || !slices.Equal(o.Waiting, []string{"rename_to", "move_to"}) {
		t.Fatalf("unattended: %+v", o)
	}
	w := e.plan().Waiting[0]
	if !slices.Equal(w.Asks(), []string{"rename_to"}) {
		t.Fatalf("asks %q, want the name alone", w.Asks())
	}
	if err := w.Answer(e.ctx, e.s, "rename_to", "st-3.pdf"); err != nil {
		t.Fatal(err)
	}
	os = e.file([]*File{w})
	if o := os[0]; o.To != "statements/st-3.pdf" || !slices.Equal(o.Settled, []string{"rename_to", "move_to"}) {
		t.Errorf("answered: %+v", o)
	}
}

// TestSettledMoveIsFiled: a file moved by an answer to a question waiting is recorded filed where it went, so the
// next run does not take it for one moved by hand: its questions left still fill its rule, and its rule's files are
// where they were filed.
func TestSettledMoveIsFiled(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/scan.pdf")
	e.scan()
	r := e.rule(store.FilingRule{Matches: "scan.pdf", FileDate: store.Asked, MoveTo: "Bills/{YYYY}",
		Tags: []store.FilingTag{{Key: "who", Value: store.Asked}}})
	e.file(e.plan().Files)
	w := e.plan().Waiting[0]
	if err := w.Answer(e.ctx, e.s, store.QuestionFileDate, "2026-03-04"); err != nil {
		t.Fatal(err)
	}
	if o := e.file([]*File{w})[0]; o.To != "Bills/2026/scan.pdf" {
		t.Fatalf("answered: %+v, want it moved to Bills/2026/", o)
	}
	p := e.plan()
	if len(p.Waiting) != 1 || p.Waiting[0].moved {
		t.Errorf("next run: %d waiting, moved by hand %v; want its tag waiting, not moved by hand", len(p.Waiting),
			len(p.Waiting) == 1 && p.Waiting[0].moved)
	}
	fp, err := e.s.FiledPlaces(e.ctx, e.id, r.RID)
	if err != nil || len(fp) != 1 || fp[0].Filed != "Bills/2026/scan.pdf" || fp[0].Now != fp[0].Filed {
		t.Errorf("FiledPlaces = %+v, %v; want filed to Bills/2026/scan.pdf and still there", fp, err)
	}
}

// synced marks dir of the env's root as a synced directory this device has joined.
func (e *filingEnv) synced(dir string) {
	e.t.Helper()
	if _, err := e.s.ApplySynced(e.ctx, store.SyncedChange{Add: &store.SyncedDir{SyncID: "sync", RootID: e.id, Dir: dir,
		State: store.SyncedJoined, Mark: []byte("{}"), AddedUTC: "2026-12-12T00:00:00Z"}}); err != nil {
		e.t.Fatal(err)
	}
}

// TestFilingStaysInside: a rule made before its inbox's directory was marked, filing outside it, files nothing and
// is reported; an answer to move to asked outside the inbox's synced directory is refused, one inside taken.
func TestFilingStaysInside(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Acme Energy Bill 3.10.2026.pdf")
	e.scan()
	e.rule(bill)
	asked := e.rule(store.FilingRule{Matches: "scan.pdf", MoveTo: store.Asked})
	e.synced("inbox")
	p := e.plan()
	if len(p.Files) != 0 || len(p.NotFiled) != 1 || !strings.Contains(p.NotFiled[0].Reason.Text, "files nothing") {
		t.Fatalf("plan = %d files, not filed %+v; want the bill not filed, its rule leaving", len(p.Files), p.NotFiled)
	}
	if c := p.Inboxes[0]; c.Stuck != 1 || c.ToFile != 0 {
		t.Errorf("inbox count = %+v, want the bill stuck", c)
	}
	f := &File{In: store.InboxFile{Path: "inbox/scan.pdf"}, Rule: asked}
	for text, ok := range map[string]bool{"received": false, ".": false, "inbox/2026": true, "inbox": true} {
		if err := f.Answer(e.ctx, e.s, store.QuestionMoveTo, text); (err == nil) != ok {
			t.Errorf("move to %q: err %v, want ok %v", text, err, ok)
		}
	}
}

// TestWaitingStaysInside: a file filed with its date waiting, whose rule's move to leaves its inbox's synced directory
// once that is marked, is not settled: it is reported as not filed, its questions still waiting, and nothing moves.
func TestWaitingStaysInside(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/scan.pdf")
	e.scan()
	e.rule(store.FilingRule{Matches: "scan.pdf", FileDate: store.Asked, MoveTo: "Archive/{YYYY}"})
	if o := e.file(e.plan().Files)[0]; o.Moved() || !slices.Contains(o.Waiting, store.QuestionFileDate) {
		t.Fatalf("unattended: %+v, want it left in the inbox, its date waiting", o)
	}
	e.synced("inbox")
	p := e.plan()
	if len(p.Waiting) != 0 || len(p.NotFiled) != 1 || !strings.Contains(p.NotFiled[0].Reason.Text, "files nothing") {
		t.Fatalf("plan = %d waiting, not filed %+v; want the scan not filed, its rule leaving", len(p.Waiting),
			p.NotFiled)
	}
	if c := p.Inboxes[0]; c.Questions != 1 {
		t.Errorf("inbox count = %+v, want its questions still counted", c)
	}
}

// TestFilingConflict: a rule whose devices decided a field differently files nothing, and is reported with the
// field; once its decisions agree it files again.
func TestFilingConflict(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Acme Energy Bill 3.10.2026.pdf")
	e.scan()
	inside := bill
	inside.MoveTo = "inbox/{YYYY}"
	r := e.rule(inside)
	e.synced("inbox")
	dirs, err := e.s.SyncedDirs(e.ctx)
	if err != nil || len(dirs) != 1 {
		t.Fatal(err)
	}
	key := store.FilingSettingKey(r.RID, "move_to")
	decide := func(dev string, seq int64, value string, replaces ...store.LineRef) {
		if _, err := e.s.ApplySynced(e.ctx, store.SyncedChange{SyncedID: dirs[0].ID,
			Decisions: []store.Decision{{Dev: dev, Seq: seq, FID: store.SettingsFID, Key: key, Value: value,
				Current: true, Applied: true}},
			Replaces: [][]store.LineRef{replaces}}); err != nil {
			t.Fatal(err)
		}
	}
	decide("aaaa", 1, "{YYYY}")
	decide("bbbb", 1, "Bills/{YYYY}")
	p := e.plan()
	if len(p.Files) != 0 || len(p.NotFiled) != 1 ||
		!strings.Contains(p.NotFiled[0].Reason.Text, "disagree on its move to") {
		t.Fatalf("plan = %d files, not filed %+v; want the bill not filed, its rule in conflict", len(p.Files),
			p.NotFiled)
	}
	decide("aaaa", 2, "{YYYY}", store.LineRef{Dev: "aaaa", Seq: 1}, store.LineRef{Dev: "bbbb", Seq: 1})
	if p := e.plan(); len(p.Files) != 1 {
		t.Errorf("plan once settled = %d files, not filed %+v; want the bill filed", len(p.Files), p.NotFiled)
	}
}

// TestConflictFields: the fields in conflict as the person knows them.
func TestConflictFields(t *testing.T) {
	got := ConflictFields([]string{"move_to", "rename_to", "inbox", "tag:type:BILL", "tag:type:PAPER", "tag:PAPER"})
	if want := "move to, rename to, removal, tag type, tags"; got != want {
		t.Errorf("fields = %q, want %q", got, want)
	}
}
