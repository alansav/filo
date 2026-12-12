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
	if n, err := e.s.RemoveFilingQuestions(e.ctx, a.FileID, []string{QuestionCovers, QuestionMoveTo}); err != nil || n != 1 {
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
