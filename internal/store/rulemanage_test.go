package store

import (
	"errors"
	"testing"
)

// TestManageFilingRules: an inbox's matches are unique in any case, on add and on set; set changes the fields named
// and checks the rule as a whole, keeps its inbox and ID, and given the fields it has writes nothing; remove drops
// the questions waiting with it and keeps the declines (docs/design/file-rules.md, "Managing rules").
func TestManageFilingRules(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("inbox/a.pdf", "h1"), f("inbox/b.pdf", "h2")}})
	k := e.known()
	r := e.addFilingRule(e.filingRule("inbox", "Acme {1}.pdf"))
	other := e.addFilingRule(FilingRule{RootID: e.root.ID, Inbox: "inbox", Matches: "Scan {1}.pdf"})
	if _, _, err := e.s.AddFilingRule(e.ctx, FilingRule{RootID: e.root.ID, Inbox: "inbox", Matches: "ACME {1}.PDF"},
		policyNow); !errors.Is(err, ErrFilingRuleExists) {
		t.Errorf("a second rule of the same matches, in another case: err = %v, want ErrFilingRuleExists", err)
	}
	if _, _, err := e.s.AddFilingRule(e.ctx, FilingRule{RootID: e.root.ID, Inbox: "other", Matches: "Acme {1}.pdf"},
		policyNow); err != nil {
		t.Errorf("the same matches in another inbox: %v", err)
	}

	// Set: the fields given replace the rule's; inbox and ID stay.
	ch := r
	ch.Inbox, ch.MoveTo, ch.Policy, ch.Tags = "elsewhere", "", "statements", []FilingTag{{"type", "statement"}}
	got, created, changed, err := e.s.SetFilingRule(e.ctx, ch, policyNow.Add(1))
	if err != nil || !created || !changed {
		t.Fatalf("SetFilingRule = %+v, %v, %v: want changed, its policy created", got, created, err)
	}
	if got.RID != r.RID || got.Inbox != "inbox" || got.MoveTo != "" || got.Policy != "statements" ||
		len(got.Tags) != 1 || got.Tags[0].String() != "type:statement" || got.ChangedUTC == r.ChangedUTC {
		t.Errorf("rule as set = %+v", got)
	}
	again, _, changed, err := e.s.SetFilingRule(e.ctx, got, policyNow.Add(2))
	if err != nil || changed || again.ChangedUTC != got.ChangedUTC {
		t.Errorf("the same fields again: %v, changed %s -> %s; want no write", err, got.ChangedUTC, again.ChangedUTC)
	}
	for _, tc := range []struct {
		name string
		edit func(*FilingRule)
		want error
	}{
		{"another rule's matches", func(x *FilingRule) { x.Matches = "scan {1}.pdf" }, ErrFilingRuleExists},
		{"the date used, but dropped", func(x *FilingRule) { x.FileDate = "" }, ErrFilingField},
	} {
		x := got
		tc.edit(&x)
		if _, _, _, err := e.s.SetFilingRule(e.ctx, x, policyNow); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if _, _, _, err := e.s.SetFilingRule(e.ctx, FilingRule{ID: 99, Matches: "x"}, policyNow); !errors.Is(err, ErrNoRuleID) {
		t.Errorf("no such rule: err = %v, want ErrNoRuleID", err)
	}

	// Remove: the questions waiting go with it, counted per file; another rule's stay, as do the declines.
	if err := e.s.AddFilingQuestions(e.ctx, k["inbox/a.pdf"].FileID, r.ID, []string{QuestionCovers, "tag:due"},
		policyNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.AddFilingQuestions(e.ctx, k["inbox/b.pdf"].FileID, other.ID, []string{QuestionCovers},
		policyNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeclineOffer(e.ctx, e.root.ID, "inbox", "x.pdf", policyNow); err != nil {
		t.Fatal(err)
	}
	gone, dropped, err := e.s.RemoveFilingRule(e.ctx, r.ID, policyNow)
	if err != nil || gone.RID != r.RID || dropped != 1 {
		t.Errorf("RemoveFilingRule = %s, %d, %v; want the rule, 1 file's questions dropped", gone.RID, dropped, err)
	}
	if v := rawQueryString(t, e.db, `SELECT count(*) || ' ' || (SELECT count(*) FROM filing_declines) || ' ' ||
		(SELECT count(*) FROM filing_rule_tags WHERE rule_id = `+itoa(r.ID)+`) FROM filing_questions`); v != "1 1 0" {
		t.Errorf("questions, declines, tags left = %s, want 1 1 0", v)
	}
	if _, err := e.s.FilingRule(e.ctx, r.ID); !errors.Is(err, ErrNoRuleID) {
		t.Errorf("the removed rule read back: %v", err)
	}
}

// TestDisableRules: one rule of either kind is disabled and enabled by its ref, one already so left with no write;
// --all at a directory changes the directory rules there and the filing rules of the inboxes there, every rule
// without one, and counts each kind and those already so.
func TestDisableRules(t *testing.T) {
	e := newReviewEnv(t)
	if _, _, _, err := e.s.AddRule(e.ctx, e.root.ID, "bank", "*", "bills", ruleToday, policyNow); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := e.s.AddRule(e.ctx, e.root.ID, "other", "*", "bills", ruleToday, policyNow); err != nil {
		t.Fatal(err)
	}
	fr := e.addFilingRule(FilingRule{RootID: e.root.ID, Inbox: "bank/inbox", Matches: "a.pdf"})
	e.addFilingRule(FilingRule{RootID: e.root.ID, Inbox: "inbox", Matches: "a.pdf"})
	ref, err := e.s.ResolveRule(e.ctx, fr.RID)
	if err != nil {
		t.Fatal(err)
	}
	state := func() string {
		return rawQueryString(t, e.db, `SELECT group_concat(d, ' ') FROM (SELECT dir || '=' || disabled AS d FROM rules
			UNION ALL SELECT inbox || '=' || disabled FROM filing_rules ORDER BY 1)`)
	}
	if changed, err := e.s.SetRuleDisabled(e.ctx, ref, true, policyNow); err != nil || !changed {
		t.Errorf("disable = %v, %v; want changed", changed, err)
	}
	if changed, err := e.s.SetRuleDisabled(e.ctx, ref, true, policyNow); err != nil || changed {
		t.Errorf("disable again = %v, %v; want not changed", changed, err)
	}
	if v := state(); v != "bank/inbox=1 bank=0 inbox=0 other=0" {
		t.Errorf("after disabling one: %s", v)
	}
	n, err := e.s.SetRulesDisabled(e.ctx, e.root.ID, "bank", true, policyNow)
	if err != nil || n != (RulesDisabled{Directory: 1, Filing: 0, Already: 1}) {
		t.Errorf("disable --all bank = %+v, %v", n, err)
	}
	if v := state(); v != "bank/inbox=1 bank=1 inbox=0 other=0" {
		t.Errorf("after disabling bank: %s", v)
	}
	n, err = e.s.SetRulesDisabled(e.ctx, 0, "", false, policyNow)
	if err != nil || n != (RulesDisabled{Directory: 1, Filing: 1, Already: 2}) {
		t.Errorf("enable --all = %+v, %v", n, err)
	}
	if v := state(); v != "bank/inbox=0 bank=0 inbox=0 other=0" {
		t.Errorf("after enabling all: %s", v)
	}
}
