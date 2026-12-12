package share

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/store"
)

func (n *node) addFilingRule(r store.FilingRule) store.FilingRule {
	n.t.Helper()
	r.RootID = n.rootID()
	out, _, err := n.s.AddFilingRule(context.Background(), r, t0)
	if err != nil {
		n.t.Fatal(err)
	}
	return out
}

// filingRule is the filing rule with shared ID rid here, and whether there is one.
func (n *node) filingRule(rid string) (store.FilingRule, bool) {
	n.t.Helper()
	r, ok, err := n.s.FilingRuleByRID(context.Background(), rid)
	if err != nil {
		n.t.Fatal(err)
	}
	return r, ok
}

// sameRule reports whether two filing rules have the same ID, inbox, fields and disabled.
func sameRule(a, b store.FilingRule) bool {
	return a.RID == b.RID && a.Inbox == b.Inbox && a.Matches == b.Matches && a.RenameTo == b.RenameTo &&
		a.MoveTo == b.MoveTo && a.FileDate == b.FileDate && a.Covers == b.Covers && a.Policy == b.Policy &&
		a.Disabled == b.Disabled && reflect.DeepEqual(a.Tags, b.Tags)
}

func billRule() store.FilingRule {
	return store.FilingRule{Inbox: "Sync/in", Matches: "Acme {date:DD.MM.YYYY}.pdf", RenameTo: "{YYYY}-{MM} Acme.pdf",
		MoveTo: "Sync/Bills/{YYYY}", FileDate: store.FileDateFromName, Covers: store.Asked, Policy: "bills",
		Tags: []store.FilingTag{{Key: "", Value: "paper"}, {Key: "due", Value: store.Asked}, {Key: "type", Value: "Bill"}}}
}

// TestFilingRulesAreShared: a filing rule whose inbox is in the synced directory reaches the other device with its
// ID, every field, and its policy; it writes nothing back for it; a change, disabling it and its removal follow; an
// offer declined and a directory rule disabled are shared too; a rule whose inbox is outside the synced directory is
// not, even filing into it.
func TestFilingRulesAreShared(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	r := a.addFilingRule(billRule())
	local := a.addFilingRule(store.FilingRule{Inbox: "Downloads", Matches: "x.pdf", MoveTo: "Sync/x"})
	if _, _, _, err := a.s.AddRule(ctx, a.rootID(), "Sync/old", "*", "bills", "2026-11-28", t0); err != nil {
		t.Fatal(err)
	}
	old, _ := a.s.Rules(ctx, a.rootID(), "Sync/old")
	if _, err := a.s.SetRuleDisabled(ctx, store.RuleRef{Kind: store.DirectoryRule, ID: old[0].ID}, true, t0); err != nil {
		t.Fatal(err)
	}
	if err := a.s.DeclineOffer(ctx, a.rootID(), "Sync/in", "Scan {1}.pdf", t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0)
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(time.Minute)); len(dr.Problems) != 0 || dr.Waiting != 0 {
		t.Fatalf("b's import: %+v", dr)
	}
	got, ok := b.filingRule(r.RID)
	if !ok || !sameRule(got, r) {
		t.Fatalf("b's rule: %+v, %v, want %+v", got, ok, r)
	}
	if _, ok := b.policy("bills"); !ok {
		t.Error("b has no policy bills")
	}
	if _, ok := b.filingRule(local.RID); ok {
		t.Error("b has the rule whose inbox is outside the synced directory")
	}
	if ds, _ := b.s.FilingDeclines(ctx, b.rootID(), "Sync/in"); !slices.Equal(ds, []string{"Scan {1}.pdf"}) {
		t.Errorf("b's declines: %q", ds)
	}
	if rs, _ := b.s.Rules(ctx, b.rootID(), "Sync/old"); len(rs) != 1 || !rs[0].Disabled {
		t.Errorf("b's directory rule: %+v, want it disabled", rs)
	}
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(2 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Fatal("b wrote back the rules it took in")
	}

	// A change, then disabling it.
	r.MoveTo, r.Tags = "Sync/Post/{YYYY}", r.Tags[1:]
	if r, _, _, err := a.s.SetFilingRule(ctx, r, t0); err != nil {
		t.Fatal(err)
	} else if _, err := a.s.SetRuleDisabled(ctx, store.RuleRef{Kind: store.FilingRuleKind, ID: r.ID}, true, t0); err != nil {
		t.Fatal(err)
	}
	r.Disabled = true
	a.publish(t0.Add(3 * time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(4 * time.Minute)); len(dr.Problems) != 0 {
		t.Fatalf("b's import: %+v", dr.Problems)
	}
	if got, _ := b.filingRule(r.RID); !sameRule(got, r) {
		t.Fatalf("b's rule changed: %+v, want %+v", got, r)
	}

	// Its removal.
	if _, _, err := a.s.RemoveFilingRule(ctx, r.ID, t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(5 * time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(6 * time.Minute)); len(dr.Problems) != 0 {
		t.Fatalf("b's import: %+v", dr.Problems)
	}
	if got, ok := b.filingRule(r.RID); ok {
		t.Fatalf("b still has the rule removed on a: %+v", got)
	}
	if c, _ := b.s.FilingConflicts(ctx); len(c) != 0 {
		t.Errorf("conflicts after a removal: %v", c)
	}
	before = b.lines(b.dev().ID)
	b.publish(t0.Add(7 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Fatal("b wrote back the removal it took in")
	}
}

// TestFilingRuleConflict: two devices changing one field of a rule while out of contact are in conflict, each
// keeping its own value; writing the rule again as one holds it settles it on both. A removal against an edit is a
// conflict too: the device that edited keeps the rule, and writing it again brings it back to the other.
func TestFilingRuleConflict(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	r := a.addFilingRule(billRule())
	a.publish(t0)
	syncFilo(t, a, b)
	b.imp(t0.Add(time.Minute))
	onB, _ := b.filingRule(r.RID)

	setMove := func(n *node, rule store.FilingRule, moveTo string) store.FilingRule {
		rule.MoveTo = moveTo
		out, _, _, err := n.s.SetFilingRule(ctx, rule, t0)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	r = setMove(a, r, "Sync/A/{YYYY}")
	setMove(b, onB, "Sync/B/{YYYY}")
	a.publish(t0.Add(2 * time.Minute))
	b.publish(t0.Add(2 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	a.imp(t0.Add(3 * time.Minute))
	b.imp(t0.Add(3 * time.Minute))
	for _, n := range []*node{a, b} {
		if c, _ := n.s.FilingConflicts(ctx); !reflect.DeepEqual(c, map[string][]string{r.RID: {filMoveTo}}) {
			t.Fatalf("%s's conflicts: %v", n.name, c)
		}
	}
	if got, _ := a.filingRule(r.RID); got.MoveTo != "Sync/A/{YYYY}" {
		t.Errorf("a's move to in the conflict: %s, want its own", got.MoveTo)
	}
	if got, _ := b.filingRule(r.RID); got.MoveTo != "Sync/B/{YYYY}" {
		t.Errorf("b's move to in the conflict: %s, want its own", got.MoveTo)
	}
	// Nothing is written back while it stays in conflict.
	before := a.lines(a.dev().ID)
	a.publish(t0.Add(4 * time.Minute))
	if a.lines(a.dev().ID) != before {
		t.Fatal("a wrote its side of the conflict again")
	}
	// a writes the rule again as it holds it: settled on both, to a's.
	if err := a.s.ForgetSeenFilingRule(ctx, r.RID); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(5 * time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(6 * time.Minute))
	for _, n := range []*node{a, b} {
		if c, _ := n.s.FilingConflicts(ctx); len(c) != 0 {
			t.Errorf("%s's conflicts after a settled it: %v", n.name, c)
		}
	}
	if got, _ := b.filingRule(r.RID); got.MoveTo != "Sync/A/{YYYY}" {
		t.Errorf("b's move to once settled: %s, want a's", got.MoveTo)
	}

	// a removes it while b edits it.
	if _, _, err := a.s.RemoveFilingRule(ctx, r.ID, t0); err != nil {
		t.Fatal(err)
	}
	onB, _ = b.filingRule(r.RID)
	onB.RenameTo = "{YYYY} Acme.pdf"
	if _, _, _, err := b.s.SetFilingRule(ctx, onB, t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(7 * time.Minute))
	b.publish(t0.Add(7 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	a.imp(t0.Add(8 * time.Minute))
	b.imp(t0.Add(8 * time.Minute))
	if c, _ := b.s.FilingConflicts(ctx); !reflect.DeepEqual(c, map[string][]string{r.RID: {filRenameTo}}) {
		t.Fatalf("b's conflicts, a removal against its edit: %v", c)
	}
	if got, ok := b.filingRule(r.RID); !ok || got.RenameTo != "{YYYY} Acme.pdf" {
		t.Fatalf("b's rule removed on a while b edited it: %+v, %v, want it kept as b has it", got, ok)
	}
	if _, ok := a.filingRule(r.RID); ok {
		t.Fatal("a has the rule it removed back before b wrote it again")
	}
	if err := b.s.ForgetSeenFilingRule(ctx, r.RID); err != nil {
		t.Fatal(err)
	}
	b.publish(t0.Add(9 * time.Minute))
	syncFilo(t, b, a)
	if dr := a.imp(t0.Add(10 * time.Minute)); len(dr.Problems) != 0 {
		t.Fatalf("a's import: %+v", dr.Problems)
	}
	onB, _ = b.filingRule(r.RID)
	if got, ok := a.filingRule(r.RID); !ok || !sameRule(got, onB) {
		t.Fatalf("a's rule once b wrote it again: %+v, %v, want %+v", got, ok, onB)
	}
	for _, n := range []*node{a, b} {
		if c, _ := n.s.FilingConflicts(ctx); len(c) != 0 {
			t.Errorf("%s's conflicts once b wrote it again: %v", n.name, c)
		}
	}
}

// TestFilingRuleRefusedHere: a rule another device adds whose matches a rule of the same inbox here has already (both
// accepted one offer) is reported, and each device keeps its own, writing nothing back for the other's.
func TestFilingRuleRefusedHere(t *testing.T) {
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	ra := a.addFilingRule(store.FilingRule{Inbox: "Sync/in", Matches: "x.pdf"})
	rb := b.addFilingRule(store.FilingRule{Inbox: "Sync/in", Matches: "X.pdf"})
	a.publish(t0)
	syncFilo(t, a, b)
	dr := b.imp(t0.Add(time.Minute))
	if len(dr.Problems) != 1 {
		t.Fatalf("b's problems: %+v, want the rule not added", dr.Problems)
	}
	if _, ok := b.filingRule(ra.RID); ok {
		t.Fatal("b added a's rule over its own")
	}
	if _, ok := b.filingRule(rb.RID); !ok {
		t.Fatal("b lost its own rule")
	}
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(2 * time.Minute))
	// b writes its own rule (new to the journal), never a removal of a's.
	ls := mustLines(t, b, b.dev().ID)[before:]
	for _, l := range ls {
		pl, err := journal.Parse(l.Raw)
		if err != nil {
			t.Fatal(err)
		}
		var body SettingBody
		if pl.Kind == KindRuleSetting && pl.Body(&body) == nil && body.Value == "" {
			t.Errorf("b wrote %s blank", body.Key)
		}
	}
}

// TestRuleSettingLines: the rules' settings go in lines of their own kind, and one in a setting line is refused.
func TestRuleSettingLines(t *testing.T) {
	a, _ := pair(t, map[string]string{"x.pdf": "x"})
	r := a.addFilingRule(store.FilingRule{Inbox: "Sync/in", Matches: "x.pdf"})
	before := a.lines(a.dev().ID)
	a.publish(t0)
	kinds := map[string]bool{}
	for _, l := range mustLines(t, a, a.dev().ID)[before:] {
		pl, _ := journal.Parse(l.Raw)
		kinds[pl.Kind] = true
	}
	if !kinds[KindRuleSetting] {
		t.Fatalf("a's new lines are of kinds %v, want rule-setting", kinds)
	}
	// A line of kind setting naming a rule's setting, as a build mixing them up would write.
	var ch store.SyncedChange
	line := writtenLine(t, a, KindSetting, SettingBody{Key: store.FilingSettingKey(r.RID, filInbox), Value: "in"})
	problems, err := settingDecisions(context.Background(), a.s, []journal.Line{line}, func(d string) string { return d },
		&ch, t0, true)
	if err != nil || len(problems) != 1 || len(ch.Decisions) != 0 {
		t.Errorf("a rule's setting in a setting line: %v, %v, %d decisions", problems, err, len(ch.Decisions))
	}
}

// writtenLine is a line of kind with body, as n's journal writer makes it.
func writtenLine(t *testing.T, n *node, kind string, body any) journal.Line {
	t.Helper()
	kept := mustLines(t, n, n.dev().ID)
	last, err := journal.Parse(kept[len(kept)-1].Raw)
	if err != nil {
		t.Fatal(err)
	}
	w, err := journal.Resume(n.dev().Key, last)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add(kind, body, t0); err != nil {
		t.Fatal(err)
	}
	return w.Last()
}

// TestRuleSettingKeys: a filing rule's inbox and move to are written relative to the synced directory's top (its
// top itself as "."), and given back with the device's own start; the keys of the rules' settings are checked.
func TestRuleSettingKeys(t *testing.T) {
	sub := store.SyncedDir{RootID: 1, Dir: "Sync"}
	whole := store.SyncedDir{RootID: 1, Dir: ""}
	for _, tc := range []struct {
		sd            store.SyncedDir
		moveTo, onTop string
	}{
		{sub, "Sync/Bills/{YYYY}", "Bills/{YYYY}"}, {sub, "Sync", "."}, {sub, "Sync/{YYYY}", "{YYYY}"},
		{sub, "", ""}, {sub, store.Asked, store.Asked}, {whole, "{YYYY}/x", "{YYYY}/x"}, {whole, "Bills", "Bills"},
	} {
		got, ok := moveToTop(tc.sd, tc.moveTo)
		if !ok || got != tc.onTop {
			t.Errorf("%q in %q: %q, %v, want %q", tc.moveTo, tc.sd.Dir, got, ok, tc.onTop)
		}
		if back := moveFromTop(tc.sd, got); back != tc.moveTo {
			t.Errorf("%q in %q given back: %q", got, tc.sd.Dir, back)
		}
	}
	if _, ok := moveToTop(sub, "Synced/x"); ok {
		t.Error("a move to outside the synced directory read as inside it")
	}
	if got := moveFromTop(store.SyncedDir{Dir: "a{b"}, "{YYYY}"); got != "a{{b/{YYYY}" {
		t.Errorf("a start with a brace: %q", got)
	}
	if in, _ := toTop(sub, "Sync"); in != topDir || fromTop(sub, in) != "Sync" {
		t.Errorf("an inbox at the top: %q", in)
	}
	if in, _ := toTop(whole, "in"); in != "in" || fromTop(sub, in) != "Sync/in" {
		t.Errorf("an inbox in a synced root: %q", in)
	}
	rid := "0123456789abcdef0123456789abcdef"
	for k, want := range map[string]bool{
		store.FilingSettingKey(rid, filMoveTo):       true,
		store.FilingSettingKey(rid, "tag:type:BILL"): true,
		store.FilingSettingKey(rid, "tag:due:?"):     true,
		store.FilingSettingKey(rid, "tag:PAPER"):     true,
		store.FilingSettingKey(rid, "tag:type:bill"): false,
		store.FilingSettingKey(rid, "colour"):        false,
		"filing:xyz//inbox":                          false,
		"ruledisabled:old//*":                        true,
		"ruledisabled:old//":                         false,
		"ruledisabled:../x//*":                       false,
		"decline:in//Scan {1}.pdf":                   true,
		"decline://x.pdf":                            true,
		"decline:in//Scan {":                         false,
		"decline:in":                                 false,
	} {
		if got := validSettingKey(k); got != want {
			t.Errorf("valid %q: %v, want %v", k, got, want)
		}
	}
}

// TestSettleFilingRule: a rule in conflict is settled as this device holds it; one not in conflict changes nothing.
func TestSettleFilingRule(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	r := a.addFilingRule(billRule())
	a.publish(t0)
	syncFilo(t, a, b)
	b.imp(t0.Add(time.Minute))
	if fields, err := SettleFilingRule(ctx, a.s, r.RID); err != nil || len(fields) != 0 {
		t.Fatalf("not in conflict: %v, %v", fields, err)
	}
	onB, _ := b.filingRule(r.RID)
	r.FileDate, onB.FileDate = store.Asked, ""
	if _, _, _, err := a.s.SetFilingRule(ctx, r, t0); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := b.s.SetFilingRule(ctx, onB, t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(2 * time.Minute))
	b.publish(t0.Add(2 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	a.imp(t0.Add(3 * time.Minute))
	b.imp(t0.Add(3 * time.Minute))
	fields, err := SettleFilingRule(ctx, b.s, r.RID)
	if err != nil || !slices.Equal(fields, []string{filFileDate}) {
		t.Fatalf("settled: %v, %v, want file_date", fields, err)
	}
	b.publish(t0.Add(4 * time.Minute))
	syncFilo(t, b, a)
	a.imp(t0.Add(5 * time.Minute))
	if got, _ := a.filingRule(r.RID); got.FileDate != "" {
		t.Errorf("a's file_date once b settled it: %q, want b's", got.FileDate)
	}
	if c, _ := a.s.FilingConflicts(ctx); len(c) != 0 {
		t.Errorf("a's conflicts once settled: %v", c)
	}
}
