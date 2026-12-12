package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestFilingQuestions: questions are recorded per file and field (one waiting already stays as it was), listed with
// where the file is now, moved or gone, and removed when answered; a field no question can wait on is refused.
func TestFilingQuestions(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("inbox/a.pdf", "h1"), f("inbox/b.pdf", "h2")}})
	k := e.known()
	a, b := k["inbox/a.pdf"], k["inbox/b.pdf"]
	r := e.addFilingRule(e.filingRule("inbox", "{1}.pdf"))
	if err := e.s.AddFilingQuestions(e.ctx, a.FileID, r.ID, []string{QuestionCovers, "tag:due"}, policyNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.AddFilingQuestions(e.ctx, b.FileID, r.ID, []string{QuestionRetention}, policyNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.AddFilingQuestions(e.ctx, a.FileID, r.ID, []string{QuestionCovers}, policyNow.Add(1)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"name", "tag:", "tag:Due", "tag:a b", ""} {
		if err := e.s.AddFilingQuestions(e.ctx, a.FileID, r.ID, []string{bad}, policyNow); !errors.Is(err, ErrQuestionField) {
			t.Errorf("question on %q: err = %v, want ErrQuestionField", bad, err)
		}
	}
	// a.pdf moved since it was filed; b.pdf gone.
	e.apply(Changes{Close: []int64{a.PathID, b.PathID}, Open: []OpenPath{{FileID: a.FileID, Path: "received/a.pdf"}}})
	list := func() []string {
		qs, err := e.s.FilingQuestions(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, q := range qs {
			if q.RuleRID != r.RID || q.AskedUTC != utc(policyNow) {
				t.Errorf("question %+v: want rule %s, asked at %s", q, r.RID, utc(policyNow))
			}
			out = append(out, q.Path+" "+q.Field)
		}
		return out
	}
	if got, want := list(), []string{"received/a.pdf covers", "received/a.pdf tag:due", " retention"}; !slices.Equal(got, want) {
		t.Errorf("FilingQuestions = %q, want %q", got, want)
	}
	if n, err := e.s.RemoveFilingQuestions(e.ctx, a.FileID, []string{QuestionCovers, QuestionMoveTo}, policyNow); err != nil || n != 1 {
		t.Errorf("RemoveFilingQuestions = %d, %v: want 1", n, err)
	}
	if got, want := strings.Join(list(), ", "), "received/a.pdf tag:due,  retention"; got != want {
		t.Errorf("after an answer: %s, want %s", got, want)
	}
}

// TestDeclineOffer: a declined offer is recorded once per inbox and shape, and listed for its inbox only; an inbox
// not in the register's form, a shape that is empty or not a template, and a root that is not registered are refused.
func TestDeclineOffer(t *testing.T) {
	e := newReviewEnv(t)
	for _, m := range []string{"Scan {1}.pdf", "Acme {date:DD.MM.YYYY}.pdf", "Scan {1}.pdf"} {
		if err := e.s.DeclineOffer(e.ctx, e.root.ID, "inbox", m, policyNow); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.DeclineOffer(e.ctx, e.root.ID, "", "Other.pdf", policyNow); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.FilingDeclines(e.ctx, e.root.ID, "inbox")
	if want := []string{"Acme {date:DD.MM.YYYY}.pdf", "Scan {1}.pdf"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("FilingDeclines(inbox) = %q, %v: want %q", got, err, want)
	}
	for _, tc := range []struct {
		name           string
		root           int64
		inbox, matches string
		want           error
	}{
		{"inbox not in the register's form", e.root.ID, "inbox/", "a", ErrRuleDir},
		{"no shape", e.root.ID, "inbox", "", ErrFilingField},
		{"a shape that is not a template", e.root.ID, "inbox", "a {date}", ErrFilingField},
		{"no such root", 99, "inbox", "a", ErrRuleRoot},
	} {
		if err := e.s.DeclineOffer(e.ctx, tc.root, tc.inbox, tc.matches, policyNow); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

// TestQuestionHistory: each question that begins or stops waiting is in the history, with its rule's shared ID or
// blank, from adding, filing's record, answering and removing the rule; one waiting already, or not waiting, adds
// nothing. Another device's question applied here waits for its rule, is recorded as the journal's, so it is not
// listed to publish, and keeps a question waiting already as it was.
func TestQuestionHistory(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("inbox/a.pdf", "h1"), f("inbox/b.pdf", "h2")}})
	k := e.known()
	a, b := k["inbox/a.pdf"], k["inbox/b.pdf"]
	r := e.addFilingRule(e.filingRule("inbox", "{1}.pdf"))
	r2 := e.addFilingRule(e.filingRule("inbox", "{1}.txt"))
	history := func(after int64) []string {
		evs, err := e.s.QuestionChangesSince(e.ctx, after)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, ev := range evs {
			who := "a"
			if ev.FileID == b.FileID {
				who = "b"
			}
			out = append(out, who+" "+ev.Field+" "+ev.RID)
		}
		return out
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.s.AddFilingQuestions(e.ctx, a.FileID, r.ID, []string{QuestionCovers, QuestionRetention}, policyNow))
	must(e.s.AddFilingQuestions(e.ctx, a.FileID, r.ID, []string{QuestionCovers}, policyNow))
	if _, err := e.s.RemoveFilingQuestions(e.ctx, a.FileID, []string{QuestionCovers, QuestionMoveTo}, policyNow); err != nil {
		t.Fatal(err)
	}
	want := []string{"a covers " + r.RID, "a retention " + r.RID, "a covers "}
	if got := history(0); !slices.Equal(got, want) {
		t.Fatalf("history = %q, want %q", got, want)
	}
	cur, err := e.s.Latest(e.ctx)
	must(err)
	if cur.Questions != 3 {
		t.Errorf("Latest's question changes = %d, want 3", cur.Questions)
	}

	// Another device's: its rule not here waits; then waiting, then kept as it was, then cleared.
	if ok, err := e.s.JournalFilingQuestion(e.ctx, b.FileID, QuestionFileDate, "nosuchrule", policyNow); err != nil || ok {
		t.Errorf("a question of a rule not here: %v, %v; want it to wait", ok, err)
	}
	for _, step := range []struct {
		file  int64
		field string
		rid   string
	}{{b.FileID, QuestionFileDate, r.RID}, {a.FileID, QuestionRetention, r2.RID}, {a.FileID, QuestionCovers, ""}} {
		if ok, err := e.s.JournalFilingQuestion(e.ctx, step.file, step.field, step.rid, policyNow); err != nil || !ok {
			t.Errorf("JournalFilingQuestion(%s %s) = %v, %v", step.field, step.rid, ok, err)
		}
	}
	if got := history(0); !slices.Equal(got, want) {
		t.Errorf("the journal's changes are listed to publish: %q", got)
	}
	qs, err := e.s.FilingQuestions(e.ctx)
	must(err)
	var waiting []string
	for _, q := range qs {
		waiting = append(waiting, q.Field+" "+q.RuleRID)
	}
	if w := []string{"retention " + r.RID, "file_date " + r.RID}; !slices.Equal(waiting, w) {
		t.Errorf("waiting = %q, want %q", waiting, w)
	}
	if ok, err := e.s.JournalFilingQuestion(e.ctx, b.FileID, QuestionFileDate, "", policyNow); err != nil || !ok {
		t.Errorf("clearing it: %v, %v", ok, err)
	}

	// Removing the rule drops its questions, each written as answered.
	must(e.s.AddFilingQuestions(e.ctx, b.FileID, r.ID, []string{"tag:due"}, policyNow))
	if _, n, err := e.s.RemoveFilingRule(e.ctx, r.ID, policyNow); err != nil || n != 2 {
		t.Fatalf("RemoveFilingRule = %d, %v: want 2 files' questions dropped", n, err)
	}
	if got, w := history(cur.Questions), []string{"b tag:due " + r.RID, "a retention ", "b tag:due "}; !slices.Equal(got, w) {
		t.Errorf("history after removing the rule = %q, want %q", got, w)
	}
}
