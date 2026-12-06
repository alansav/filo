package share

import (
	"context"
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
