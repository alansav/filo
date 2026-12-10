package share

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/store"
)

// Sharing the dates a file covers (docs/design/covers.md, Sharing; scenarios E1 and E2).

// setCovers gives the file at rel the cover WHEN (blank: none), as filo file set does, and publishes.
func (n *node) setCovers(rel, when string, at time.Time) {
	n.t.Helper()
	c, err := covers.Parse(when)
	if err != nil {
		n.t.Fatal(err)
	}
	res, err := n.s.SetFiles(context.Background(), []int64{n.file(rel)}, store.SetValues{Covers: c, SetCovers: true},
		at, "2026-11-28", store.SetOptions{Confirm: func(store.SetResult) bool { return true }})
	if err != nil || len(res.Refusals) > 0 {
		n.t.Fatalf("%s: set the cover of %s: %v %+v", n.name, rel, err, res.Refusals)
	}
	n.publish(at)
}

// coversLines are the covers lines in n's journal, parsed.
func coversLines(t *testing.T, n *node) []journal.Line {
	t.Helper()
	var out []journal.Line
	for _, jl := range mustLines(t, n, n.dev().ID) {
		if l := mustParse(t, jl.Raw); l.Kind == KindCovers {
			out = append(out, l)
		}
	}
	return out
}

// TestCoversAreShared: a file's cover is a file decision: set on one device, the other gets it; cleared, it is
// cleared there. A covers line is written in format version 2, every other line still in version 1, so a build
// reading only version 1 stops at it ("made by a newer Filo") rather than skip it.
func TestCoversAreShared(t *testing.T) {
	a, b := pair(t, map[string]string{"bills/oct.pdf": "oct"})
	a.setCovers("bills/oct.pdf", "2026-10-01..2026-10-31", t0.Add(time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(2 * time.Minute)); dr.Waiting != 0 || dr.Conflicts != 0 || len(dr.Problems) != 0 {
		t.Fatalf("b's import: %+v", dr)
	}
	if v := b.values("bills/oct.pdf"); v.Covers.String() != "2026-10" {
		t.Fatalf("b's file: covers %q", v.Covers)
	}
	ls := coversLines(t, a)
	if len(ls) != 1 {
		t.Fatalf("a's covers lines: %d", len(ls))
	}
	var body FileBody
	if err := ls[0].Body(&body); err != nil || body.Value != "2026-10" {
		t.Errorf("the covers line's value: %q, %v; want the shortest spelling", body.Value, err)
	}
	if ls[0].V != 2 || ls[0].V <= journal.Version1 {
		t.Errorf("a covers line in format version %d, want 2", ls[0].V)
	}
	for _, jl := range mustLines(t, a, a.dev().ID) {
		if l := mustParse(t, jl.Raw); l.Kind != KindCovers && l.V != journal.Version1 {
			t.Errorf("a %s line in format version %d, want %d", l.Kind, l.V, journal.Version1)
		}
	}

	a.setCovers("bills/oct.pdf", "", t0.Add(3*time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(4 * time.Minute))
	if v := b.values("bills/oct.pdf"); !v.Covers.IsZero() {
		t.Fatalf("b's file after clearing: covers %q", v.Covers)
	}
}

// TestCoversLineChecked: a covers line is read only in format version 2 or later, with a cover as Filo writes it.
func TestCoversLineChecked(t *testing.T) {
	a, _ := pair(t, map[string]string{"x.pdf": "x"})
	me := a.dev()
	line := func(v int, value string) journal.Line {
		raw, err := journal.Encode(me.Key, journal.Header{V: v, Dev: me.ID, Seq: 9, Prev: strings.Repeat("a", 64),
			Time: "2026-11-28T12:00:00Z", Kind: KindCovers}, FileBody{File: me.ID, Hash: strings.Repeat("b", 64),
			Path: "x.pdf", Value: value})
		if err != nil {
			t.Fatal(err)
		}
		return mustParse(t, raw)
	}
	tests := []struct {
		name  string
		v     int
		value string
		ok    bool
	}{
		{"a month", 2, "2026-10", true},
		{"an open end", 2, "2026-12-06..", true},
		{"cleared", 2, "", true},
		{"format version 1", 1, "2026-10", false},
		{"not the shortest spelling", 2, "2026-10-01..2026-10-31", false},
		{"not a cover", 2, "10/2026", false},
		{"no end at all", 2, "..", false},
	}
	for _, tt := range tests {
		d, _, err := readDecision(1, line(tt.v, tt.value))
		if (err == nil) != tt.ok || (tt.ok && (d.Key != keyCovers || d.Value != tt.value)) {
			t.Errorf("%s: %+v, %v; want ok %v", tt.name, d, err, tt.ok)
		}
	}
}

// TestCoversConflictTakesTheLaterEnd: two covers on one file take the one that ends later, an open end beating any
// date. The conflict is the file's "covers" key, and a new decision resolves it.
func TestCoversConflictTakesTheLaterEnd(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x", "y.pdf": "y"})
	a.setCovers("x.pdf", "2026-10", t0.Add(time.Minute))
	b.setCovers("x.pdf", "2026-11", t0.Add(time.Minute))
	a.setCovers("y.pdf", "2026-12-06..", t0.Add(time.Minute))
	b.setCovers("y.pdf", "2026", t0.Add(time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, n := range []*node{a, b} {
		if dr := n.imp(t0.Add(2 * time.Minute)); dr.Conflicts != 2 {
			t.Fatalf("%s: %d conflicts", n.name, dr.Conflicts)
		}
		if x, y := n.values("x.pdf"), n.values("y.pdf"); x.Covers.String() != "2026-11" ||
			y.Covers.String() != "2026-12-06.." {
			t.Fatalf("%s: the later end: x %q, y %q", n.name, x.Covers, y.Covers)
		}
		conf, _ := n.s.ConflictedFiles(ctx)
		if k := conf[n.file("x.pdf")]; len(k) != 1 || k[0] != keyCovers {
			t.Fatalf("%s: conflicted keys of x: %v", n.name, k)
		}
	}
	a.setCovers("x.pdf", "2026-10", t0.Add(3*time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(4 * time.Minute)); dr.Conflicts != 1 {
		t.Fatalf("b after resolving x: %d conflicts", dr.Conflicts)
	}
	if v := b.values("x.pdf"); v.Covers.String() != "2026-10" {
		t.Fatalf("b's x after resolving: %q", v.Covers)
	}
}

// TestRetentionConflictOnAFileWithNoEnd: a file in force has no end yet, so in a conflict of retentions a period
// outlasts any date, as forever does: the cover is counted when the two are compared.
func TestRetentionConflictOnAFileWithNoEnd(t *testing.T) {
	a, b := pair(t, map[string]string{"policy.pdf": "p"})
	a.setCovers("policy.pdf", "2026-11-01..", t0.Add(time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(2 * time.Minute))
	a.set("policy.pdf", "2026-11-01", "1y", t0.Add(3*time.Minute))
	b.set("policy.pdf", "2026-11-01", "2030-01-01", t0.Add(3*time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, n := range []*node{a, b} {
		n.imp(t0.Add(4 * time.Minute))
		if v := n.values("policy.pdf"); v.Retention != "1y" {
			t.Errorf("%s: retention %q, want the period, which has no end while in force", n.name, v.Retention)
		}
	}
}

// TestDateConflictOnACoveredFile: a file with a cover has an end without a file_date, so in a conflict of dates no
// date does not win when it would end the file sooner: the later end does.
func TestDateConflictOnACoveredFile(t *testing.T) {
	a, b := pair(t, map[string]string{"bill.pdf": "b"})
	a.setCovers("bill.pdf", "2026-01", t0.Add(time.Minute))
	a.set("bill.pdf", "2026-03-01", "1y", t0.Add(2*time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(3 * time.Minute))
	a.set("bill.pdf", "2026-06-30", "1y", t0.Add(4*time.Minute))
	res, err := b.s.SetFiles(context.Background(), []int64{b.file("bill.pdf")}, store.SetValues{SetFileDate: true},
		t0.Add(4*time.Minute), "2026-11-28", store.SetOptions{Confirm: func(store.SetResult) bool { return true }})
	if err != nil || len(res.Refusals) > 0 {
		t.Fatalf("b: clear the file_date: %v %+v", err, res.Refusals)
	}
	b.publish(t0.Add(4 * time.Minute))
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, n := range []*node{a, b} {
		n.imp(t0.Add(5 * time.Minute))
		if v := n.values("bill.pdf"); v.FileDate != "2026-06-30" {
			t.Errorf("%s: file_date %q, want 2026-06-30: no date would end it at the cover's end, sooner", n.name,
				v.FileDate)
		}
	}
}

// TestSeedingACover: a cover set before the directory was marked is written to the journal when it is marked.
func TestSeedingACover(t *testing.T) {
	a := newNode(t, "laptop")
	a.write("bills/oct.pdf", "oct")
	a.scan()
	c, _ := covers.Parse("2026-10")
	if _, err := a.s.SetFiles(context.Background(), []int64{a.file("bills/oct.pdf")}, store.SetValues{Covers: c,
		SetCovers: true}, t0, "2026-11-28", store.SetOptions{}); err != nil {
		t.Fatal(err)
	}
	a.mark()
	ls := coversLines(t, a)
	var body FileBody
	if len(ls) != 1 || ls[0].Body(&body) != nil || body.Value != "2026-10" || ls[0].V != 2 {
		t.Fatalf("a's seeded covers lines: %d %+v", len(ls), body)
	}
}
