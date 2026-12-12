package store

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/alansav/filo/internal/ruleid"
)

const testRID = "0123456789abcdef0123456789abcdef"

// TestJournalFilingRule: a rule given by its shared ID is added with that ID, then changed in its inbox, fields and
// disabled; given again as it is, nothing is written; one whose matches another rule of its inbox has is refused,
// and so is an ID that is not one.
func TestJournalFilingRule(t *testing.T) {
	e := newReviewEnv(t)
	if !ruleid.Valid(testRID) {
		t.Fatal("the test's rule ID is not one")
	}
	r := e.filingRule("inbox", "Acme {date:DD.MM.YYYY}.pdf")
	r.RID = testRID
	got, changed, err := e.s.JournalFilingRule(e.ctx, r, policyNow)
	if err != nil || !changed || got.RID != testRID || got.MoveTo != r.MoveTo || len(got.Tags) != 4 {
		t.Fatalf("added: %+v, changed %v, %v", got, changed, err)
	}
	if _, found, err := e.s.FilingRuleByRID(e.ctx, testRID); err != nil || !found {
		t.Fatalf("by its ID: found %v, %v", found, err)
	}
	if _, changed, err := e.s.JournalFilingRule(e.ctx, r, policyNow); err != nil || changed {
		t.Errorf("given again: changed %v, %v, want nothing", changed, err)
	}
	r.Inbox, r.MoveTo, r.Disabled, r.Tags = "post", "", true, nil
	got, changed, err = e.s.JournalFilingRule(e.ctx, r, policyNow)
	if err != nil || !changed || got.ID == 0 || got.Inbox != "post" || got.MoveTo != "" || !got.Disabled ||
		len(got.Tags) != 0 {
		t.Errorf("changed: %+v, changed %v, %v", got, changed, err)
	}
	if rs, _ := e.s.FilingRules(e.ctx, 0, ""); len(rs) != 1 {
		t.Errorf("%d rules, want the one changed", len(rs))
	}
	other := e.addFilingRule(e.filingRule("mail", "Bill {date:DD.MM.YYYY}.pdf"))
	clash := e.filingRule("mail", "bill {date:DD.MM.YYYY}.PDF")
	clash.RID = "fedcba9876543210fedcba9876543210"
	if _, _, err := e.s.JournalFilingRule(e.ctx, clash, policyNow); !errors.Is(err, ErrFilingRuleExists) {
		t.Errorf("matches of %s's: %v, want ErrFilingRuleExists", other.RID, err)
	}
	clash.RID = "not-one"
	if _, _, err := e.s.JournalFilingRule(e.ctx, clash, policyNow); err == nil {
		t.Error("an ID that is not one: no error")
	}
	if _, found, err := e.s.FilingRuleByRID(e.ctx, "fedcba9876543210fedcba9876543210"); err != nil || found {
		t.Errorf("an ID no rule has: found %v, %v", found, err)
	}
}

// TestAllFilingDeclines: every inbox's declined offers, by root, inbox and shape.
func TestAllFilingDeclines(t *testing.T) {
	e := newReviewEnv(t)
	for _, d := range [][2]string{{"post", "b {date:DD.MM.YYYY}.pdf"}, {"inbox", "z.pdf"}, {"inbox", "a.pdf"}} {
		if err := e.s.DeclineOffer(e.ctx, e.root.ID, d[0], d[1], policyNow); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.s.AllFilingDeclines(e.ctx)
	want := []FilingDecline{{e.root.ID, "inbox", "a.pdf"}, {e.root.ID, "inbox", "z.pdf"},
		{e.root.ID, "post", "b {date:DD.MM.YYYY}.pdf"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("declines: %v, %v, want %v", got, err, want)
	}
}

// TestFilingConflicts: a filing rule's field whose current decisions differ in a joined synced directory is in
// conflict; the same value twice, a decision no longer current, a key that is not a filing rule's and a synced
// directory not joined are not.
func TestFilingConflicts(t *testing.T) {
	e := newReviewEnv(t)
	root := strconv.FormatInt(e.root.ID, 10)
	rawExec(t, e.db, `INSERT INTO synced_dirs (id, sync_id, root_id, dir, state, added_utc)
		VALUES (1, 'S1', `+root+`, 'Sync', 'joined', 'x'), (2, 'S2', `+root+`, 'Other', 'ignored', 'x')`)
	other := "fedcba9876543210fedcba9876543210"
	add := func(synced int, dev string, seq int, key, value string, current int) {
		rawExec(t, e.db, `INSERT INTO decisions (synced_id, dev, seq, fid, key, value, current) VALUES (`+
			strconv.Itoa(synced)+`, '`+dev+`', `+strconv.Itoa(seq)+`, '-', '`+key+`', '`+value+`', `+
			strconv.Itoa(current)+`)`)
	}
	add(1, "a", 1, FilingSettingKey(testRID, "move_to"), "Bills", 1)
	add(1, "b", 1, FilingSettingKey(testRID, "move_to"), "Post", 1)
	add(1, "a", 2, FilingSettingKey(testRID, "matches"), "x.pdf", 1)
	add(1, "b", 2, FilingSettingKey(testRID, "matches"), "x.pdf", 1)
	add(1, "a", 3, FilingSettingKey(testRID, "inbox"), "in", 1)
	add(1, "b", 3, FilingSettingKey(testRID, "inbox"), "", 0)
	add(1, "a", 4, "rule://*", "a *", 1)
	add(1, "b", 4, "rule://*", "b *", 1)
	add(2, "a", 5, FilingSettingKey(other, "covers"), "?", 1)
	add(2, "b", 5, FilingSettingKey(other, "covers"), "", 1)
	got, err := e.s.FilingConflicts(e.ctx)
	if want := map[string][]string{testRID: {"move_to"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("conflicts: %v, %v, want %v", got, err, want)
	}
}

// TestForgetSeenFilingRule: what was last seen of a filing rule's fields is forgotten, in every synced directory,
// and nothing else; with nothing seen, nothing is written.
func TestForgetSeenFilingRule(t *testing.T) {
	e := newReviewEnv(t)
	root := strconv.FormatInt(e.root.ID, 10)
	rawExec(t, e.db, `INSERT INTO synced_dirs (id, sync_id, root_id, dir, state, added_utc)
		VALUES (1, 'S1', `+root+`, 'Sync', 'joined', 'x'), (2, 'S2', `+root+`, 'Other', 'joined', 'x')`)
	other := "fedcba9876543210fedcba9876543210"
	for _, kv := range []struct {
		id  int64
		key string
	}{{1, FilingSettingKey(testRID, "inbox")}, {2, FilingSettingKey(testRID, "move_to")},
		{1, FilingSettingKey(other, "inbox")}, {0, "policy:bills"}} {
		if err := e.s.SetSeen(e.ctx, kv.id, kv.key, "v"); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.ForgetSeenFilingRule(e.ctx, testRID); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]map[string]string{1: {FilingSettingKey(other, "inbox"): "v"}, 2: {},
		0: {"policy:bills": "v"}} {
		if got, err := e.s.Seen(e.ctx, id); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("seen in %d: %v, %v, want %v", id, got, err, want)
		}
	}
	e.s.changed = false
	if err := e.s.ForgetSeenFilingRule(e.ctx, testRID); err != nil || e.s.Changed() {
		t.Errorf("nothing seen: changed %v, %v, want no write", e.s.Changed(), err)
	}
}

// TestParseFilingSettingKey: a filing rule's setting key reads back as its ID and field; others do not read.
func TestParseFilingSettingKey(t *testing.T) {
	if rid, field, ok := ParseFilingSettingKey(FilingSettingKey(testRID, "tag:type:bill")); !ok || rid != testRID ||
		field != "tag:type:bill" {
		t.Errorf("read %q %q %v", rid, field, ok)
	}
	for _, k := range []string{"rule://*", "filing:" + testRID, "filing:" + testRID + "//", "filing:xyz//inbox"} {
		if _, _, ok := ParseFilingSettingKey(k); ok {
			t.Errorf("%q read as a filing rule's key", k)
		}
	}
}
