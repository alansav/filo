package share

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/store"
)

// questions is the questions waiting here, each as its file's path under the synced directory, field and rule ID.
func (n *node) questions() []string {
	n.t.Helper()
	qs, err := n.s.FilingQuestions(context.Background())
	if err != nil {
		n.t.Fatal(err)
	}
	var out []string
	for _, q := range qs {
		out = append(out, q.Path+" "+q.Field+" "+q.RuleRID)
	}
	return out
}

// TestQuestionsAreShared: a question waiting about a file a shared rule filed reaches the other device in the same
// import as the rule, and is not written back; answered there, it is cleared here; one of a rule that is not shared
// is not written; removing the rule clears what still waits.
func TestQuestionsAreShared(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"Bills/2026/a.pdf": "a", "Bills/2026/b.pdf": "b"})
	r := a.addFilingRule(billRule())
	local := a.addFilingRule(store.FilingRule{Inbox: "Downloads", Matches: "x.pdf", MoveTo: "Sync/x"})
	ask := func(n *node, rel string, rule store.FilingRule, fields ...string) {
		t.Helper()
		if err := n.s.AddFilingQuestions(ctx, n.file(rel), rule.ID, fields, t0); err != nil {
			t.Fatal(err)
		}
	}
	ask(a, "Bills/2026/a.pdf", r, store.QuestionCovers, "tag:due")
	ask(a, "Bills/2026/b.pdf", local, store.QuestionCovers)
	a.publish(t0)
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(time.Minute)); len(dr.Problems) != 0 || dr.Waiting != 0 {
		t.Fatalf("b's import: %+v", dr)
	}
	want := []string{"Sync/Bills/2026/a.pdf covers " + r.RID, "Sync/Bills/2026/a.pdf tag:due " + r.RID}
	if got := b.questions(); !slices.Equal(got, want) {
		t.Fatalf("b's questions = %q, want %q", got, want)
	}
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(2 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Fatal("b wrote back the questions it took in")
	}

	// Answered on b: cleared on a.
	if _, err := b.s.RemoveFilingQuestions(ctx, b.file("Bills/2026/a.pdf"), []string{store.QuestionCovers},
		t0); err != nil {
		t.Fatal(err)
	}
	b.publish(t0.Add(3 * time.Minute))
	syncFilo(t, b, a)
	if dr := a.imp(t0.Add(4 * time.Minute)); len(dr.Problems) != 0 || dr.Waiting != 0 {
		t.Fatalf("a's import: %+v", dr)
	}
	want = []string{"Sync/Bills/2026/a.pdf tag:due " + r.RID, "Sync/Bills/2026/b.pdf covers " + local.RID}
	if got := a.questions(); !slices.Equal(got, want) {
		t.Fatalf("a's questions after b's answer = %q, want %q", got, want)
	}

	// The rule removed on a: what still waits is written answered, and b has nothing left waiting.
	if _, _, err := a.s.RemoveFilingRule(ctx, r.ID, t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(5 * time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(6 * time.Minute)); len(dr.Problems) != 0 || dr.Waiting != 0 {
		t.Fatalf("b's import: %+v", dr)
	}
	if got := b.questions(); len(got) != 0 {
		t.Errorf("b's questions after the rule's removal = %q", got)
	}
	cleared := 0
	for _, l := range mustLines(t, a, a.dev().ID) {
		var body FileBody
		if pl, err := journal.Parse(l.Raw); err == nil && pl.Kind == KindQuestion && pl.Body(&body) == nil &&
			body.Value == "" {
			cleared++
		}
	}
	if cleared != 1 {
		t.Errorf("a wrote %d questions answered, want 1 (tag:due; b answered covers)", cleared)
	}
}

// TestQuestionConflict: answered on one device while another still has it waiting from a new line of its own, the
// answer wins on both.
func TestQuestionConflict(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"Bills/a.pdf": "a"})
	r := a.addFilingRule(billRule())
	a.publish(t0)
	syncFilo(t, a, b)
	b.imp(t0)
	br, _ := b.filingRule(r.RID)
	// Each asks it on its own, then a answers it before either has read the other.
	if err := a.s.AddFilingQuestions(ctx, a.file("Bills/a.pdf"), r.ID, []string{store.QuestionCovers}, t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(time.Minute))
	if _, err := a.s.RemoveFilingQuestions(ctx, a.file("Bills/a.pdf"), []string{store.QuestionCovers}, t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(2 * time.Minute))
	if err := b.s.AddFilingQuestions(ctx, b.file("Bills/a.pdf"), br.ID, []string{store.QuestionCovers}, t0); err != nil {
		t.Fatal(err)
	}
	b.publish(t0.Add(2 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	a.imp(t0.Add(3 * time.Minute))
	b.imp(t0.Add(3 * time.Minute))
	if qa, qb := a.questions(), b.questions(); len(qa) != 0 || len(qb) != 0 {
		t.Errorf("questions after the conflict: a %q, b %q; want the answer to win", qa, qb)
	}
}

// TestSeedingWritesQuestions: marking a directory writes the questions waiting about its files, of the rules
// shared there.
func TestSeedingWritesQuestions(t *testing.T) {
	ctx := context.Background()
	a := newNode(t, "laptop")
	a.write("Bills/a.pdf", "a")
	a.scan()
	r := a.addFilingRule(billRule())
	if err := a.s.AddFilingQuestions(ctx, a.file("Bills/a.pdf"), r.ID, []string{store.QuestionCovers}, t0); err != nil {
		t.Fatal(err)
	}
	a.mark()
	var got []string
	for _, l := range mustLines(t, a, a.dev().ID) {
		var body FileBody
		if pl, err := journal.Parse(l.Raw); err == nil && pl.Kind == KindQuestion && pl.Body(&body) == nil {
			got = append(got, body.Path+" "+body.Field+" "+body.Value)
		}
	}
	if want := []string{"Bills/a.pdf covers " + r.RID}; !slices.Equal(got, want) {
		t.Errorf("question lines seeded = %q, want %q", got, want)
	}
}

// TestReadQuestionLine: a question line names a field a question waits on and a rule's shared ID, or blank.
func TestReadQuestionLine(t *testing.T) {
	me := newNode(t, "laptop").dev()
	rid := strings.Repeat("c", ruleid.Len)
	tests := []struct {
		name, field, value string
		ok                 bool
	}{
		{"waiting", store.QuestionCovers, rid, true},
		{"a tag's", "tag:due", rid, true},
		{"answered", store.QuestionMoveTo, "", true},
		{"no field", "", rid, false},
		{"not a field", "name", rid, false},
		{"a tag key not as the register spells it", "tag:Due", rid, false},
		{"not a rule's ID", store.QuestionCovers, "bills", false},
	}
	for _, tt := range tests {
		raw, err := journal.Encode(me.Key, journal.Header{V: 1, Dev: me.ID, Seq: 9, Prev: strings.Repeat("a", 64),
			Time: "2026-11-28T12:00:00Z", Kind: KindQuestion}, FileBody{File: me.ID, Hash: strings.Repeat("b", 64),
			Path: "x.pdf", Value: tt.value, Field: tt.field})
		if err != nil {
			t.Fatal(err)
		}
		d, _, err := readDecision(1, mustParse(t, raw))
		if (err == nil) != tt.ok || (tt.ok && (d.Key != keyQuestionPrefix+tt.field || d.Value != tt.value)) {
			t.Errorf("%s: %+v, %v; want ok %v", tt.name, d, err, tt.ok)
		}
	}
}
