package store

import (
	"errors"
	"strconv"
	"testing"
)

// TestFilingRuleReach: a rule is shared when its inbox and destination (move to's fixed start; the inbox when move
// to is not set or asked) are inside one joined synced directory, leaves it when only its inbox is, is this
// device's when only its destination is, and local when neither is; an ignored synced directory does not count, and
// a synced root holds every destination.
func TestFilingRuleReach(t *testing.T) {
	sync := SyncedDir{RootID: 1, Dir: "Sync", State: SyncedJoined}
	ignored := SyncedDir{RootID: 1, Dir: "Other", State: SyncedIgnored}
	whole := SyncedDir{RootID: 2, Dir: "", State: SyncedJoined}
	dirs := []SyncedDir{sync, ignored, whole}
	tests := []struct {
		root          int64
		inbox, moveTo string
		want          Reach
	}{
		{1, "Sync/in", "", ReachShared},
		{1, "Sync/in", Asked, ReachShared},
		{1, "Sync/in", "Sync/Bills/{YYYY}", ReachShared},
		{1, "Sync", "Sync", ReachShared},
		{1, "Sync/in", "Docs", ReachLeaves},
		{1, "Sync/in", "Synced/x", ReachLeaves},
		{1, "Sync/in", "{YYYY}/Sync", ReachLeaves},
		{1, "Downloads", "Sync/Bills", ReachThisDevice},
		{1, "Downloads", "Docs/{YYYY}", ReachLocal},
		{1, "Downloads", "{YYYY}", ReachLocal},
		{1, "Downloads", "", ReachLocal},
		{1, "Other/in", "Docs", ReachLocal},
		{2, "in", "{YYYY}/x", ReachShared},
	}
	for _, tc := range tests {
		r := FilingRule{RootID: tc.root, Inbox: tc.inbox, Matches: "bill {date:DD.MM.YYYY}.pdf", MoveTo: tc.moveTo}
		if got, _ := r.Reach(dirs); got != tc.want {
			t.Errorf("%s -> %q: reach %d, want %d", tc.inbox, tc.moveTo, got, tc.want)
		}
	}
	asked := FilingRule{RootID: 1, Inbox: "Sync/in", Matches: "x", MoveTo: Asked}
	for dest, want := range map[string]Reach{"Sync/a": ReachShared, "Sync": ReachShared, "": ReachLeaves,
		"Docs": ReachLeaves} {
		if got, _ := asked.ReachTo(dirs, dest); got != want {
			t.Errorf("answer %q: reach %d, want %d", dest, got, want)
		}
	}
}

// TestFilingRuleStaysInside: adding or setting a rule whose inbox is in a synced directory joined here is refused
// when it would file outside it, and allowed inside; a rule outside may file anywhere.
func TestFilingRuleStaysInside(t *testing.T) {
	e := newReviewEnv(t)
	rawExec(t, e.db, `INSERT INTO synced_dirs (sync_id, root_id, dir, state, added_utc)
		VALUES ('S1', `+strconv.FormatInt(e.root.ID, 10)+`, 'Sync', 'joined', 'x')`)
	r := e.filingRule("Sync/in", "Acme {date:DD.MM.YYYY}.pdf")
	r.FileDate, r.MoveTo = FileDateFromName, "received/{YYYY}"
	if _, _, err := e.s.AddFilingRule(e.ctx, r, policyNow); !errors.Is(err, ErrLeavesSynced) {
		t.Fatalf("add leaving the synced directory: %v, want ErrLeavesSynced", err)
	}
	if _, err := e.s.CheckFilingRuleHere(e.ctx, r); !errors.Is(err, ErrLeavesSynced) {
		t.Errorf("check leaving the synced directory: %v, want ErrLeavesSynced", err)
	}
	r.MoveTo = "Sync/received/{YYYY}"
	added := e.addFilingRule(r)
	added.MoveTo = "Docs"
	if _, _, _, err := e.s.SetFilingRule(e.ctx, added, policyNow); !errors.Is(err, ErrLeavesSynced) {
		t.Errorf("set leaving the synced directory: %v, want ErrLeavesSynced", err)
	}
	out := e.filingRule("Downloads", "Acme {date:DD.MM.YYYY}.pdf")
	out.FileDate, out.MoveTo = FileDateFromName, "received/{YYYY}"
	e.addFilingRule(out)
}
