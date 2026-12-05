package share

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// keys is n's tag key definitions in effect, "key type [several] [set] [held] [allowed,...]", ";"-separated.
func (n *node) keys() string {
	n.t.Helper()
	ks, err := n.s.TagKeys(context.Background())
	if err != nil {
		n.t.Fatal(err)
	}
	var out []string
	for _, k := range ks {
		l := k.Key + " " + string(k.Type)
		if k.Several {
			l += " several"
		}
		if k.Set {
			l += " set"
		}
		if k.Held {
			l += " held"
		}
		if len(k.Allowed) > 0 {
			l += " " + strings.Join(k.Allowed, ",")
		}
		out = append(out, l)
	}
	return strings.Join(out, "; ")
}

// tag gives n's file rel the tags of cell (as a CSV's tags cell).
func (n *node) tag(rel, cell string, at time.Time) {
	n.t.Helper()
	var ts []tags.Tag
	for _, c := range strings.Split(cell, ";") {
		tg, err := tags.Parse(strings.TrimSpace(c))
		if err != nil {
			n.t.Fatal(err)
		}
		ts = append(ts, tg)
	}
	r, err := n.s.TagFiles(context.Background(), []int64{n.file(rel)}, ts, at)
	if err != nil || len(r.Misfits) > 0 {
		n.t.Fatalf("%s: tag %s %s: %v %+v", n.name, rel, cell, err, r.Misfits)
	}
}

// TestTagKeyDefinitionsAreShared: every definition reaches the other device, deduced or set, its type, once or
// several and allowed values; applying one is not written back, and never touches a tag.
func TestTagKeyDefinitionsAreShared(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	at := t0
	step := func(name string, change func(), want string) {
		t.Helper()
		at = at.Add(time.Minute)
		change()
		a.publish(at)
		syncFilo(t, a, b)
		dr := b.imp(at)
		if got := b.keys(); got != want || dr.Conflicts != 0 || len(dr.Problems) > 0 {
			t.Fatalf("%s: b's definitions %+v (%d conflicts, %+v), want %+v", name, got, dr.Conflicts, dr.Problems, want)
		}
		before := b.lines(b.dev().ID)
		b.publish(at)
		if b.lines(b.dev().ID) != before {
			t.Fatalf("%s: b wrote a's definition to its journal", name)
		}
	}
	keyChange := func(c store.KeyChange, err error) {
		t.Helper()
		if err != nil || !c.Changed {
			t.Fatalf("change: %+v, %v", c, err)
		}
	}
	step("deduced with its first value", func() { a.tag("x.pdf", "paid:2026-01-31", at) }, "paid date held")
	step("set ahead, no file", func() { keyChange(a.s.SetKeyType(ctx, "type", tags.TypeList, at)) },
		"paid date held; type list set")
	step("an allowed value", func() { keyChange(a.s.AddKeyValue(ctx, "type", "Bill", at)) },
		"paid date held; type list set Bill")
	step("several", func() { keyChange(a.s.SetKeySeveral(ctx, "paid", true, at)) },
		"paid date several set; type list set Bill")
	step("an allowed value removed", func() { keyChange(a.s.RemoveKeyValue(ctx, "type", "bill", at)) },
		"paid date several set; type list set")
	step("a set definition removed", func() { keyChange(a.s.RemoveKey(ctx, "type", at)) }, "paid date several set")
	if got := strings.Join(b.tags("x.pdf"), " "); got != "paid:2026-01-31" {
		t.Fatalf("b's tags = %q", got)
	}
	// A key deduced on a is held on b (taken in before the file's tag here: kept until a removes it); one from a file
	// b does not have is too, with no file.
	a.write("only-a.pdf", "a")
	a.scan()
	step("a file b does not have", func() { a.tag("only-a.pdf", "ref:A1", at) }, "paid date several set; ref string held")
}

// TestTagKeyDisagreement: two devices deducing a key's type apart make it unknown on both, a conflict neither
// writes back; filo tags set settles it. Once against several is several.
func TestTagKeyDisagreement(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x", "y.pdf": "y"})
	a.tag("x.pdf", "code:2026-01-01; ref:1; ref:2", t0)
	b.tag("y.pdf", "code:abc; ref:3", t0)
	a.publish(t0)
	b.publish(t0)
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, n := range []*node{a, b} {
		dr := n.imp(t0.Add(time.Minute))
		if got := n.keys(); got != "code unknown; ref string several" || dr.Conflicts != 1 {
			t.Fatalf("%s: definitions %q, %d conflicts", n.name, got, dr.Conflicts)
		}
	}
	for _, n := range []*node{a, b} {
		before := n.lines(n.dev().ID)
		n.publish(t0.Add(2 * time.Minute))
		if n.lines(n.dev().ID) != before {
			t.Fatalf("%s wrote the safe side of the conflict", n.name)
		}
	}
	if _, err := b.s.SetKeyType(ctx, "code", tags.TypeString, t0); err != nil {
		t.Fatal(err)
	}
	b.publish(t0.Add(3 * time.Minute))
	syncFilo(t, b, a)
	if dr := a.imp(t0.Add(4 * time.Minute)); a.keys() != "code string set; ref string several" || dr.Conflicts != 0 {
		t.Fatalf("a after b set code: %q, %d conflicts", a.keys(), dr.Conflicts)
	}
}

// TestOnceKeyGivenTwoValuesOnTwoDevices: both tags stay, a conflict on the file, ended by removing one.
func TestOnceKeyGivenTwoValuesOnTwoDevices(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	a.tag("x.pdf", "sender:EDF", t0)
	b.tag("x.pdf", "sender:Engie", t0)
	a.publish(t0)
	b.publish(t0)
	syncFilo(t, a, b)
	syncFilo(t, b, a)
	for _, n := range []*node{a, b} {
		dr := n.imp(t0.Add(time.Minute))
		conf, _ := n.s.ConflictedFiles(ctx)
		if got := strings.Join(n.tags("x.pdf"), " "); got != "sender:EDF sender:Engie" || dr.Conflicts != 1 ||
			strings.Join(conf[n.file("x.pdf")], " ") != "tag:sender" {
			t.Fatalf("%s: tags %q, %d conflicts, %v", n.name, got, dr.Conflicts, conf)
		}
	}
	s, _ := tags.ParseSearch("sender:engie")
	if _, err := a.s.UntagFiles(ctx, []int64{a.file("x.pdf")}, []tags.Search{s}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(2 * time.Minute))
	syncFilo(t, a, b)
	if dr := b.imp(t0.Add(3 * time.Minute)); dr.Conflicts != 0 || strings.Join(b.tags("x.pdf"), " ") != "sender:EDF" {
		t.Fatalf("b after a removed one: %v, %d conflicts", b.tags("x.pdf"), dr.Conflicts)
	}
}

// TestTagKeyEffective: the safe side of each part of a definition in a conflict.
func TestTagKeyEffective(t *testing.T) {
	tests := []struct {
		key    string
		values []string
		want   string
	}{
		{keyTagKey + "k", []string{"date", "string"}, "unknown"},
		{keyTagKey + "k", []string{"set date", "string"}, "unknown"},
		{keyTagKey + "k", []string{"set date", "date"}, "set date"},
		{keyTagKey + "k", []string{"", "list"}, "list"},
		{keyTagSeveral + "k", []string{once, several}, several},
		{keyTagSeveral + "k", []string{once, ""}, once},
		{keyTagValue + "k//bill", []string{"", "Bill"}, "Bill"},
	}
	for _, tt := range tests {
		var ds []store.Decision
		for _, v := range tt.values {
			ds = append(ds, store.Decision{Key: tt.key, Value: v})
		}
		if got, _ := settingEffective(tt.key, ds); got != tt.want {
			t.Errorf("settingEffective(%s, %q) = %q, want %q", tt.key, tt.values, got, tt.want)
		}
	}
}

// TestTagKeyTypeOverAStaleDefinition: a type from another device given to a key whose definition here went stale (its
// last file disposed of, nothing published yet) keeps the key's several and allowed values as they are in effect,
// and nothing of them is written back.
func TestTagKeyTypeOverAStaleDefinition(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	b.write("only-b.pdf", "b")
	b.scan()
	b.tag("only-b.pdf", "ref:1; ref:2", t0)
	b.publish(t0)
	syncFilo(t, b, a)
	a.imp(t0.Add(time.Minute))
	if got := a.keys(); got != "ref string several held" {
		t.Fatalf("a's definitions %q", got)
	}
	id := b.file("only-b.pdf")
	if err := os.Remove(filepath.Join(b.sync, "only-b.pdf")); err != nil {
		t.Fatal(err)
	}
	b.scan()
	if ok, err := b.s.MarkDeletedElsewhere(ctx, id, t0.Add(time.Minute)); err != nil || !ok {
		t.Fatalf("mark deleted: %v %v", ok, err)
	}
	if _, err := a.s.SetKeyType(ctx, "ref", tags.TypeList, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.s.AddKeyValue(ctx, "ref", "1", t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(2 * time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(3 * time.Minute))
	if got := b.keys(); got != "ref list several set 1" {
		t.Fatalf("b's definitions %q, want ref list several set 1", got)
	}
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(4 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Fatal("b wrote a's definition to its journal")
	}
}
