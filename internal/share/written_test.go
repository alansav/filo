package share

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
)

// writtenIndex adds an index on Sync on n and records the files it wrote, as tagindex does.
func writtenIndex(t *testing.T, n *node, files map[string]string) store.TagIndex {
	t.Helper()
	ctx := context.Background()
	ix, err := n.s.AddTagIndex(ctx, n.rootID(), "Sync", "index", t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.s.RecordTagIndex(ctx, ix.ID, store.IndexWrite{Files: files, DataHash: "d"}, t0); err != nil {
		t.Fatal(err)
	}
	ix, err = n.s.TagIndex(ctx, ix.ID)
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func publishWritten(t *testing.T, n *node, at time.Time) {
	t.Helper()
	if problems, err := PublishWritten(context.Background(), n.s, at); err != nil || len(problems) != 0 {
		t.Fatalf("PublishWritten: %v, %v", problems, err)
	}
}

// TestWrittenFiles: each device lists in its written file what it wrote of its synced indexes, rewritten only when
// that changes; another trusted device reads it, and nothing else counts.
func TestWrittenFiles(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	h := strings.Repeat("ab", 32)
	writtenIndex(t, a, map[string]string{"index.html": h, ".index": ""})
	publishWritten(t, a, t0)
	name := filepath.Join(a.sync, journal.FiloDir, journal.WrittenName(a.dev().ID))
	first, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	publishWritten(t, a, t0.Add(time.Hour))
	if again, _ := os.ReadFile(name); string(again) != string(first) {
		t.Error("the written file was rewritten with nothing changed")
	}

	syncFilo(t, a, b)
	b.imp(t0)
	w, err := ReadWritten(ctx, b.s)
	if err != nil || len(w.Problems) != 0 {
		t.Fatalf("ReadWritten: %v, %v", w.Problems, err)
	}
	bix := store.TagIndex{RootID: b.rootID(), Dir: "Sync", Name: "index"}
	got := w.For(bix)
	if !slices.Equal(got["index.html"], []string{h}) || !slices.Equal(got[".index"], []string{""}) {
		t.Fatalf("b reads %v, want a's files", got)
	}
	if o := w.Others(bix); !slices.Equal(o["index.html"], []string{h}) {
		t.Errorf("Others = %v, want For's", o)
	}
	if w.For(store.TagIndex{RootID: b.rootID(), Dir: "", Name: "index"}) != nil {
		t.Error("an index outside the synced directory has files of other devices")
	}
	// b's own written file is not among the others.
	writtenIndex(t, b, map[string]string{"index.html": strings.Repeat("cd", 32)})
	publishWritten(t, b, t0)
	if w, _ := ReadWritten(ctx, b.s); len(w.For(bix)["index.html"]) != 1 {
		t.Errorf("b counts its own written file among the others: %v", w.For(bix))
	}

	// A file whose signature does not check is reported, and counts for nothing.
	data, _ := os.ReadFile(name)
	tampered := strings.Replace(string(data), h, strings.Repeat("ef", 32), 1)
	if err := os.WriteFile(filepath.Join(b.sync, journal.FiloDir, journal.WrittenName(a.dev().ID)),
		[]byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	w, _ = ReadWritten(ctx, b.s)
	if len(w.Problems) != 1 || w.For(bix) != nil {
		t.Errorf("a tampered list: problems %v, files %v", w.Problems, w.For(bix))
	}

	// A device not trusted here counts for nothing, and is not reported.
	c := newNode(t, "stranger")
	c.write("Sync/x.pdf", "x")
	c.scan()
	syncFilo(t, a, c)
	c.join()
	writtenIndex(t, c, map[string]string{"index.html": strings.Repeat("12", 32)})
	publishWritten(t, c, t0)
	syncFilo(t, c, b)
	syncFilo(t, a, b)
	b.imp(t0.Add(time.Minute))
	w, _ = ReadWritten(ctx, b.s)
	if hs := w.For(bix)["index.html"]; len(hs) != 1 || hs[0] != h || len(w.Problems) != 0 {
		t.Errorf("with an untrusted device's list: %v, problems %v", hs, w.Problems)
	}

	// A retired device's list counts for nothing.
	kd, _ := FindDevice(ctx, b.s, "laptop")
	in, _ := Where(ctx, b.s, kd.Dev)
	if err := retireEach(ctx, b.s, kd, in, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if w, _ := ReadWritten(ctx, b.s); w.For(bix) != nil {
		t.Errorf("a retired device's list: %v", w.For(bix))
	}

	// An index gone: the list is written again, empty.
	ixs, _ := a.s.TagIndexes(ctx)
	if err := a.s.RemoveTagIndex(ctx, ixs[0].ID); err != nil {
		t.Fatal(err)
	}
	publishWritten(t, a, t0.Add(2*time.Hour))
	data, _ = os.ReadFile(name)
	if ws, err := journal.ReadWritten(data, a.dev().ID, a.dev().Public()); err != nil || len(ws) != 0 {
		t.Errorf("a's list after its index went: %v, %v", ws, err)
	}
}

// TestWrittenFileOfAnotherKey: a written file under this device's ID signed with another key (another machine using
// the ID) is left as it is, and reported.
func TestWrittenFileOfAnotherKey(t *testing.T) {
	a, _ := pair(t, map[string]string{"x.pdf": "x"})
	writtenIndex(t, a, map[string]string{"index.html": strings.Repeat("ab", 32)})
	other := newNode(t, "copy")
	lines, err := journal.NewWritten(other.dev().Key, a.dev().ID, map[string]journal.WrittenIndex{}, t0)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(a.sync, journal.FiloDir, journal.WrittenName(a.dev().ID))
	data := []byte(strings.Join(func() []string {
		var out []string
		for _, l := range lines {
			out = append(out, string(l)+"\n")
		}
		return out
	}(), ""))
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	problems, err := PublishWritten(context.Background(), a.s, t0)
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0].Text, "another machine uses this ID") {
		t.Fatalf("PublishWritten: %v, %v", problems, err)
	}
	if got, _ := os.ReadFile(name); string(got) != string(data) {
		t.Error("the other machine's file was replaced")
	}
}

// TestIndexRemovedWithPagesLeft: a removal taken in while pages this device wrote are still there keeps the index as
// removed by that device, reported, never deleting them; added again, it is kept again.
func TestIndexRemovedWithPagesLeft(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	if _, err := a.s.AddTagIndex(ctx, a.rootID(), "Sync", "index", t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0)
	syncFilo(t, a, b)
	b.imp(t0)
	// b wrote a page while out of contact.
	page := filepath.Join(b.sync, "index.html")
	if err := os.WriteFile(page, []byte("b's page"), 0o644); err != nil {
		t.Fatal(err)
	}
	ixs, _ := b.s.TagIndexes(ctx)
	sum := sha256.Sum256([]byte("b's page"))
	if err := b.s.RecordTagIndex(ctx, ixs[0].ID, store.IndexWrite{Files: map[string]string{
		"index.html": hex.EncodeToString(sum[:])}}, t0); err != nil {
		t.Fatal(err)
	}
	ixs, _ = a.s.TagIndexes(ctx)
	if err := a.s.RemoveTagIndex(ctx, ixs[0].ID); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(time.Minute))
	syncFilo(t, a, b)
	dr := b.imp(t0.Add(2 * time.Minute))
	ixs, _ = b.s.TagIndexes(ctx)
	if len(ixs) != 1 || ixs[0].RemovedBy != a.dev().ID {
		t.Fatalf("b's indexes: %+v", ixs)
	}
	want := next.With("the index "+page+" was removed on laptop ("+a.dev().ID+"); 1 page this device wrote is left",
		next.RemoveIndexPages, b.sync)
	if !slices.Contains(dr.Problems, want) {
		t.Errorf("problems %+v, want %+v", dr.Problems, want)
	}
	if _, err := os.Stat(page); err != nil {
		t.Errorf("the page was touched: %v", err)
	}
	// Its page gone (removed by hand, or by the sync service), the next import forgets it.
	keep, _ := os.ReadFile(page)
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	b.imp(t0.Add(150 * time.Second))
	if ixs, _ := b.s.TagIndexes(ctx); len(ixs) != 0 {
		t.Fatalf("b keeps an index removed elsewhere with nothing left: %+v", ixs)
	}
	// Back as it was, for what follows: removed on a, b's page left.
	if err := os.WriteFile(page, keep, 0o644); err != nil {
		t.Fatal(err)
	}
	// Not held by b: nothing written back.
	before := b.lines(b.dev().ID)
	b.publish(t0.Add(3 * time.Minute))
	if b.lines(b.dev().ID) != before {
		t.Error("b wrote back an index removed on a")
	}
	// Added again on a: kept again on b.
	if _, err := a.s.AddTagIndex(ctx, a.rootID(), "Sync", "index", t0); err != nil {
		t.Fatal(err)
	}
	a.publish(t0.Add(4 * time.Minute))
	syncFilo(t, a, b)
	b.imp(t0.Add(5 * time.Minute))
	if ixs, _ = b.s.TagIndexes(ctx); len(ixs) != 1 || ixs[0].RemovedBy != "" {
		t.Fatalf("b's indexes after a added it again: %+v", ixs)
	}
}

// TestWrittenLastByAndSharedWith: who last wrote an index's main page, and who shares its synced directory.
func TestWrittenLastByAndSharedWith(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"x.pdf": "x"})
	h := strings.Repeat("ab", 32)
	writtenIndex(t, a, map[string]string{"index.html": h})
	publishWritten(t, a, t0)
	syncFilo(t, a, b)
	b.imp(t0)
	w, _ := ReadWritten(ctx, b.s)
	bix := store.TagIndex{RootID: b.rootID(), Dir: "Sync", Name: "index"}
	if name, at := w.LastBy(bix, h); name != "laptop" || at == "" {
		t.Errorf("LastBy = %q, %q; want laptop, when", name, at)
	}
	if name, _ := w.LastBy(bix, strings.Repeat("cd", 32)); name != "" {
		t.Errorf("LastBy of a page nobody else wrote = %q", name)
	}
	sh, ok, err := SharedWith(ctx, b.s, bix)
	if err != nil || !ok || sh.Me != "desktop" || !slices.Equal(sh.Devices, []string{"laptop"}) {
		t.Errorf("SharedWith = %+v, %v, %v", sh, ok, err)
	}
	if _, ok, _ := SharedWith(ctx, b.s, store.TagIndex{RootID: b.rootID(), Dir: "", Name: "index"}); ok {
		t.Error("an index outside the synced directory is shared")
	}
}

// TestLastByTheLatest: of several devices that wrote the same page, the one that wrote it last is named.
func TestLastByTheLatest(t *testing.T) {
	sd := store.SyncedDir{ID: 1, RootID: 1, Dir: "Sync"}
	h := strings.Repeat("ab", 32)
	page := func(at string) journal.WrittenIndex {
		return journal.WrittenIndex{At: at, Files: map[string]string{"index.html": h}}
	}
	w := Written{dirs: []store.SyncedDir{sd}, by: map[int64]map[string][]deviceWrote{1: {"//index": {
		{name: "laptop", WrittenIndex: page("2026-11-27 10:00:00")},
		{name: "phone", WrittenIndex: page("2026-11-28 09:00:00")},
		{name: "tablet", WrittenIndex: page("2026-11-26 08:00:00")},
	}}}}
	if name, at := w.LastBy(store.TagIndex{RootID: 1, Dir: "Sync", Name: "index"}, h); name != "phone" ||
		at != "2026-11-28 09:00:00" {
		t.Errorf("LastBy = %q, %q; want phone, the latest", name, at)
	}
}
