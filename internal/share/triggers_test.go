package share

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
)

// Sharing triggers (docs/design/triggers.md, Sharing; scenario H1).

// setTrigger gives the file at rel the trigger cell (blank: none), as filo file set does, and publishes.
func (n *node) setTrigger(rel, cell string, at time.Time) {
	n.t.Helper()
	name, after, err := store.ParseTriggerCell(cell)
	if err != nil {
		n.t.Fatal(err)
	}
	res, err := n.s.SetFiles(context.Background(), []int64{n.file(rel)}, store.SetValues{Trigger: name,
		TriggerAfter: after, SetTrigger: true}, at, "2026-11-28",
		store.SetOptions{Confirm: func(store.SetResult) bool { return true }})
	if err != nil || len(res.Refusals) > 0 {
		n.t.Fatalf("%s: set the trigger of %s: %v %+v", n.name, rel, err, res.Refusals)
	}
	n.publish(at)
}

// fire fires trigger name on date here, as filo triggers set --fired does, and publishes.
func (n *node) fire(name, date string, at time.Time) {
	n.t.Helper()
	if _, err := n.s.FireTrigger(context.Background(), name, date, at); err != nil {
		n.t.Fatalf("%s: fire %s: %v", n.name, name, err)
	}
	n.publish(at)
}

// TestTriggerCellIsShared: a file's trigger cell is a file decision: set on one device, the other gets it (making
// the trigger, waiting, if it has none), and removing the trigger makes the file forget it on both.
func TestTriggerCellIsShared(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"car/v5c.pdf": "v5c"})
	a.setTrigger("car/v5c.pdf", "1y after prius-sold", t0.Add(time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(2 * time.Minute)); dr.Waiting != 0 || dr.Conflicts != 0 || len(dr.Problems) != 0 {
		t.Fatalf("b's import: %+v", dr)
	}
	if v := b.values("car/v5c.pdf"); v.Trigger != "1y after prius-sold" {
		t.Fatalf("b's file: trigger %q", v.Trigger)
	}
	if tr, err := b.s.Trigger(ctx, "prius-sold"); err != nil || tr.Fired != "" {
		t.Fatalf("b's trigger: %+v, %v", tr, err)
	}
	if _, err := a.s.RemoveTrigger(ctx, "prius-sold", t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(3 * time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(4 * time.Minute))
	if v := b.values("car/v5c.pdf"); v.Trigger != "" {
		t.Fatalf("b's file after the removal: trigger %q", v.Trigger)
	}
}

// TestTriggerCellConflictTakesTheLaterEnd: two cells on one file take the one whose date comes later, a waiting
// trigger's latest; no trigger against one is no trigger. The conflict is the file's "trigger" key, and a new
// decision resolves it.
func TestTriggerCellConflictTakesTheLaterEnd(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x", "y.pdf": "y"})
	for _, n := range []*node{a, b} {
		if _, err := n.s.AddTrigger(ctx, store.NewTrigger{Name: "prius-sold"}, "2026-11-28", t0); err != nil {
			t.Fatal(err)
		}
		if _, err := n.s.AddTrigger(ctx, store.NewTrigger{Name: "lease"}, "2026-11-28", t0); err != nil {
			t.Fatal(err)
		}
		n.fire("prius-sold", "2026-03-01", t0)
	}
	a.setTrigger("x.pdf", "prius-sold", t0.Add(time.Minute))
	b.setTrigger("x.pdf", "1y after prius-sold", t0.Add(time.Minute))
	a.setTrigger("y.pdf", "1y after prius-sold", t0.Add(time.Minute))
	b.setTrigger("y.pdf", "lease", t0.Add(time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, n := range []*node{a, b} {
		if dr := n.imp(t0.Add(2 * time.Minute)); dr.Conflicts != 2 {
			t.Fatalf("%s: %d conflicts", n.name, dr.Conflicts)
		}
		if x, y := n.values("x.pdf"), n.values("y.pdf"); x.Trigger != "1y after prius-sold" || y.Trigger != "lease" {
			t.Fatalf("%s: the later end: x %q, y %q", n.name, x.Trigger, y.Trigger)
		}
		conf, _ := n.s.ConflictedFiles(ctx)
		if k := conf[n.file("x.pdf")]; len(k) != 1 || k[0] != keyTrigger {
			t.Fatalf("%s: conflicted keys of x: %v", n.name, k)
		}
	}
	a.setTrigger("x.pdf", "", t0.Add(3*time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(4 * time.Minute)); dr.Conflicts != 1 {
		t.Fatalf("b after resolving x: %d conflicts", dr.Conflicts)
	}
	if v := b.values("x.pdf"); v.Trigger != "" {
		t.Fatalf("b's x after resolving: %q", v.Trigger)
	}
}

// TestTriggerCellWaitsForItsContent: a trigger cell, as a retention, applies only to the content it was decided on.
func TestTriggerCellWaitsForItsContent(t *testing.T) {
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	b.write("x.pdf", "edited")
	b.scan()
	a.setTrigger("x.pdf", "prius-sold", t0.Add(time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(2 * time.Minute)); dr.Waiting != 1 {
		t.Fatalf("b's import: %+v", dr)
	}
	if v := b.values("x.pdf"); v.Trigger != "" {
		t.Fatalf("b's edited file took the cell: %q", v.Trigger)
	}
}

// trigger is trigger name on n ("" fields and false when it has none).
func (n *node) trigger(name string) (store.Trigger, bool) {
	n.t.Helper()
	t, err := n.s.Trigger(context.Background(), name)
	if errors.Is(err, store.ErrNoTrigger) {
		return store.Trigger{}, false
	}
	if err != nil {
		n.t.Fatal(err)
	}
	return t, true
}

// journalText is n's own journal in its synced directory, every line's raw bytes, for a look at what it holds.
func (n *node) journalText() string {
	n.t.Helper()
	dirs, _ := n.s.SyncedDirs(context.Background())
	ls, err := n.s.JournalLines(context.Background(), dirs[0].ID, n.dev().ID)
	if err != nil {
		n.t.Fatal(err)
	}
	var b strings.Builder
	for _, l := range ls {
		b.Write(l.Raw)
		b.WriteByte('\n')
	}
	return b.String()
}

// exchange syncs both ways and imports on both, at at.
func exchange(t *testing.T, a, b *node, at time.Time) {
	t.Helper()
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	a.imp(at)
	b.imp(at)
}

// TestTriggerIsShared is scenario H1's first part: a trigger used by a file in the synced directory is shared with
// every field; fired on one device it fires on the other, whose files are worked out again, unsynced ones included;
// taken back, it waits again there; a description, a review period and a "not yet" are answered once for both. A
// trigger no file there uses is not written to the journal.
func TestTriggerIsShared(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"car/v5c.pdf": "v5c"})
	if _, err := a.s.AddTrigger(ctx, store.NewTrigger{Name: "prius-sold", Description: "when the DVLA confirms",
		Review: "1m", NextReview: "2027-01-15"}, "2026-11-28", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.AddTrigger(ctx, store.NewTrigger{Name: "lease"}, "2026-11-28", t0); err != nil {
		t.Fatal(err)
	}
	a.setTrigger("car/v5c.pdf", "1y after prius-sold", t0.Add(time.Minute))
	// b has a file of its own, outside the synced directory, waiting for the same trigger.
	b.writeAt("own.pdf", "own")
	b.scan()
	b.exchangeTo(a, t0.Add(2*time.Minute))
	tr, ok := b.trigger("prius-sold")
	if !ok || tr.Description != "when the DVLA confirms" || tr.Review != "1m" || tr.NextReview != "2027-01-15" ||
		tr.Fired != "" {
		t.Fatalf("b's trigger: %+v, %v", tr, ok)
	}
	if strings.Contains(a.journalText(), "lease") {
		t.Fatal("a trigger no file in the synced directory uses was written to the journal")
	}
	for name, want := range map[string]int{"prius-sold": 1, "lease": 0} {
		if sds, err := TriggerShared(ctx, a.s, name); err != nil || len(sds) != want {
			t.Errorf("%s shared through %+v, %v; want %d", name, sds, err, want)
		}
	}
	if _, err := b.s.SetFiles(ctx, []int64{b.fileAt("own.pdf")}, store.SetValues{Trigger: "prius-sold",
		SetTrigger: true}, t0, "2026-11-28", store.SetOptions{Confirm: func(store.SetResult) bool { return true }}); err != nil {
		t.Fatal(err)
	}

	a.fire("prius-sold", "2026-03-01", t0.Add(3*time.Minute))
	exchange(t, a, b, t0.Add(4*time.Minute))
	if tr, _ := b.trigger("prius-sold"); tr.Fired != "2026-03-01" {
		t.Fatalf("b's trigger after a fired it: %+v", tr)
	}
	until := func(n *node, id int64) string {
		fs, err := n.s.Files(ctx, "2026-11-28", store.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			if f.FileID == id {
				return f.KeepUntil
			}
		}
		return "none"
	}
	if got := until(b, b.file("car/v5c.pdf")); got != "2027-03-01" {
		t.Errorf("b's synced file: keep_until %s, want 2027-03-01", got)
	}
	if got := until(b, b.fileAt("own.pdf")); got != "2026-03-01" {
		t.Errorf("b's unsynced file: keep_until %s, want 2026-03-01", got)
	}
	// b's applying it is not written back.
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(5 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Fatal("b wrote a's fire to its own journal")
	}

	// b takes the fire back (filo triggers set --next): a waits again, and takes the next review.
	if _, err := b.s.SetTriggerNext(ctx, "prius-sold", "2027-02-01", t0.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.SetTriggerDescription(ctx, "prius-sold", "the V5C is sent", t0.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	b.publish(t0.Add(6 * time.Minute))
	exchange(t, a, b, t0.Add(7*time.Minute))
	if tr, _ := a.trigger("prius-sold"); tr.Fired != "" || tr.NextReview != "2027-02-01" ||
		tr.Description != "the V5C is sent" {
		t.Fatalf("a's trigger after b took the fire back: %+v", tr)
	}
	if got := until(a, a.file("car/v5c.pdf")); got != "" {
		t.Errorf("a's file after the fire was taken back: keep_until %q, want none", got)
	}
}

// TestTriggerConflictsTakeTheSafeSide is scenario H1's conflicts: two next reviews, the earlier; a description each
// device keeps its own; a fire against one taken back is waiting; two fired dates, the later. Counted, nothing of the
// safe side is written back, and a new decision resolves each.
func TestTriggerConflictsTakeTheSafeSide(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	a.setTrigger("x.pdf", "prius-sold", t0.Add(time.Minute))
	exchange(t, a, b, t0.Add(2*time.Minute))
	if _, ok := b.trigger("prius-sold"); !ok {
		t.Fatal("b has no trigger")
	}
	// Both answer at once: a fires it (no conflict: b decided nothing about that), each says when to ask next and
	// writes a description, and b changes the review period (no conflict either).
	a.fire("prius-sold", "2026-03-01", t0.Add(3*time.Minute))
	for _, c := range []struct {
		n          *node
		next, desc string
	}{{a, "2027-05-01", "on a"}, {b, "2027-04-01", "on b"}} {
		if _, err := c.n.s.JournalTriggerNext(ctx, "prius-sold", c.next, t0.Add(3*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.n.s.SetTriggerDescription(ctx, "prius-sold", c.desc, t0.Add(3*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.s.SetTriggerReview(ctx, "prius-sold", "1m", t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(3 * time.Minute))
	b.publish(t0.Add(3 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, c := range []struct {
		n    *node
		desc string
	}{{a, "on a"}, {b, "on b"}} {
		dr := c.n.imp(t0.Add(4 * time.Minute))
		tr, _ := c.n.trigger("prius-sold")
		if tr.Fired != "2026-03-01" || tr.NextReview != "2027-04-01" || tr.Description != c.desc || tr.Review != "1m" ||
			dr.Conflicts != 2 {
			t.Errorf("%s: %+v, %d conflicts", c.n.name, tr, dr.Conflicts)
		}
	}
	before := a.lines(a.dev().ID)
	a.publish(t0.Add(5 * time.Minute))
	if a.lines(a.dev().ID) != before {
		t.Fatalf("a wrote a conflict's safe side to its journal:\n%s", a.journalText())
	}
	// filo triggers info shows each device's description.
	sides, err := TriggerDisagreement(ctx, b.s, "prius-sold")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]TriggerSide{trigDescription: {{"desktop", "on b"}, {"laptop", "on a"}}}
	if !reflect.DeepEqual(sides, want) {
		t.Errorf("disagreement: %+v, want %+v", sides, want)
	}

	// a changes the date it fired while b takes the fire back: waiting.
	a.fire("prius-sold", "2026-02-01", t0.Add(6*time.Minute))
	if _, err := b.s.SetTriggerNext(ctx, "prius-sold", "2027-04-01", t0.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	b.publish(t0.Add(6 * time.Minute))
	exchange(t, a, b, t0.Add(7*time.Minute))
	for _, n := range []*node{a, b} {
		if tr, _ := n.trigger("prius-sold"); tr.Fired != "" {
			t.Errorf("%s: fired %s against taken back, want waiting", n.name, tr.Fired)
		}
	}

	// Each fires it on another date: the later. New decisions on the description and the next review resolve them.
	a.fire("prius-sold", "2026-03-01", t0.Add(8*time.Minute))
	b.fire("prius-sold", "2026-04-01", t0.Add(8*time.Minute))
	if _, err := a.s.SetTriggerDescription(ctx, "prius-sold", "agreed", t0.Add(8*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.JournalTriggerNext(ctx, "prius-sold", "2027-06-01", t0.Add(8*time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(8 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	a.imp(t0.Add(9 * time.Minute))
	if dr := b.imp(t0.Add(9 * time.Minute)); dr.Conflicts != 1 {
		t.Errorf("b: %d conflicts, want 1 (fired)", dr.Conflicts)
	}
	for _, n := range []*node{a, b} {
		if tr, _ := n.trigger("prius-sold"); tr.Fired != "2026-04-01" || tr.Description != "agreed" ||
			tr.NextReview != "2027-06-01" {
			t.Errorf("%s: %+v, want fired the later 2026-04-01, agreed, 2027-06-01", n.name, tr)
		}
	}
}

// TestTriggerRemovalAndMoveAreShared: a rename is a move, done on the other device; a removal is done where no file
// uses the trigger, and kept (said) where one does; a delete run's removal after the last file is not shared.
func TestTriggerRemovalAndMoveAreShared(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x", "y.pdf": "y"})
	a.setTrigger("x.pdf", "prius-sold", t0.Add(time.Minute))
	a.setTrigger("y.pdf", "lease", t0.Add(time.Minute))
	exchange(t, a, b, t0.Add(2*time.Minute))
	if _, err := a.s.MoveTrigger(ctx, "prius-sodl", "x", t0); err == nil {
		t.Fatal("moved a trigger that does not exist")
	}
	if _, err := a.s.MoveTrigger(ctx, "prius-sold", "car-sold", t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(3 * time.Minute))
	exchange(t, a, b, t0.Add(4*time.Minute))
	if _, ok := b.trigger("prius-sold"); ok {
		t.Fatal("b still has the old name")
	}
	if _, ok := b.trigger("car-sold"); !ok || b.values("x.pdf").Trigger != "car-sold" {
		t.Fatalf("b after the rename: x's trigger %q", b.values("x.pdf").Trigger)
	}

	// b uses lease on a file of its own, outside the synced directory: a's removal is kept there, and said.
	b.writeAt("own.pdf", "own")
	b.scan()
	if _, err := b.s.SetFiles(ctx, []int64{b.fileAt("own.pdf")}, store.SetValues{Trigger: "lease", SetTrigger: true},
		t0, "2026-11-28", store.SetOptions{Confirm: func(store.SetResult) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lease", "car-sold"} {
		if _, err := a.s.RemoveTrigger(ctx, name, t0.Add(5*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	a.publish(t0.Add(5 * time.Minute))
	syncFilo(t, a, b)
	dr := b.imp(t0.Add(6 * time.Minute))
	if _, ok := b.trigger("car-sold"); ok {
		t.Error("b kept car-sold, which no file of its uses any more")
	}
	if _, ok := b.trigger("lease"); !ok || b.values("y.pdf").Trigger != "" {
		t.Errorf("b: lease kept %v, y's trigger %q", ok, b.values("y.pdf").Trigger)
	}
	if len(dr.Problems) != 1 || !strings.Contains(dr.Problems[0].Text, "trigger lease was removed on another device") {
		t.Errorf("b's problems: %+v", dr.Problems)
	}
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(7 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Errorf("b wrote the trigger it kept back to its journal:\n%s", b.journalText())
	}

	// A delete run on a removes a fired trigger after its last file: b keeps it.
	a.setTrigger("x.pdf", "house-sold", t0.Add(8*time.Minute))
	a.fire("house-sold", "2026-03-01", t0.Add(8*time.Minute))
	exchange(t, a, b, t0.Add(9*time.Minute))
	cands, err := a.s.Candidates(ctx, "2026-11-28", store.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	run := a.s.BeginDeleteRun(t0.Add(10 * time.Minute))
	for _, c := range cands {
		if c.FileID == a.file("x.pdf") {
			if err := run.Deleted(ctx, c, t0.Add(10*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := run.Finish(ctx, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ts, err := run.RemoveSpentTriggers(ctx, t0.Add(10*time.Minute)); err != nil || len(ts) != 1 {
		t.Fatalf("a's spent triggers: %+v, %v", ts, err)
	}
	a.publish(t0.Add(10 * time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(11 * time.Minute))
	if _, ok := b.trigger("house-sold"); !ok {
		t.Error("a's removal after its last file went reached b")
	}
}

// writeAt writes a file at rel under n's root, outside the synced directory.
func (n *node) writeAt(rel, content string) {
	n.t.Helper()
	if err := os.WriteFile(filepath.Join(n.root, filepath.FromSlash(rel)), []byte(content), 0o644); err != nil {
		n.t.Fatal(err)
	}
}

// fileAt is the register's file at rel under n's root.
func (n *node) fileAt(rel string) int64 {
	n.t.Helper()
	root, err := n.s.RootAt(context.Background(), n.root)
	if err != nil {
		n.t.Fatal(err)
	}
	f, err := n.s.FileAt(context.Background(), root.ID, rel)
	if err != nil {
		n.t.Fatalf("%s: %s: %v", n.name, rel, err)
	}
	return f.FileID
}

// exchangeTo syncs both ways with other and imports on both, at at.
func (n *node) exchangeTo(other *node, at time.Time) { exchange(n.t, other, n, at) }

// TestJournalDate: a trigger's date from a journal is stored checked and trimmed, so it compares as a date; spaces
// alone are no date (a blank next review would remove the trigger).
func TestJournalDate(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"2026-03-01", "2026-03-01"}, {" 2026-03-01 ", "2026-03-01"}, {"  ", ""}, {"2026-02-30", ""}, {"03/01/2026", ""},
	} {
		got, err := journalDate(tc.in)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("journalDate(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

// TestSeedingATrigger: a file's trigger cell set before the directory was marked is written to the journal when it is
// marked, as its date and retention are, and a device joining gets it.
func TestSeedingATrigger(t *testing.T) {
	a, b := newNode(t, "laptop"), newNode(t, "desktop")
	for _, n := range []*node{a, b} {
		n.write("car/v5c.pdf", "v5c")
		n.scan()
	}
	a.setTrigger("car/v5c.pdf", "1y after prius-sold", t0) // before any synced directory: nothing written
	a.mark()
	syncFilo(t, a, b)
	if _, notes := b.join(); len(notes) > 0 {
		t.Fatalf("join notes: %+v", notes)
	}
	b.imp(t0.Add(time.Minute))
	if v := b.values("car/v5c.pdf"); v.Trigger != "1y after prius-sold" {
		t.Fatalf("b's file after joining: trigger %q, want a's seeded cell", v.Trigger)
	}
}
