package filing

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestNewStart: the files a rule filed moved by one new start, keeping what followed it, give that start; files moved
// apart, not moved, moved to the root, out of their root, or filed where the rule no longer files, give none.
func TestNewStart(t *testing.T) {
	p := func(filed, now string) store.FiledPlace {
		return store.FiledPlace{Filed: filed, Now: now, SameRoot: true}
	}
	tests := []struct {
		name   string
		start  string
		places []store.FiledPlace
		want   string
	}{
		{"fixed", "Bills", []store.FiledPlace{p("Bills/a.pdf", "Archive/Bills/a.pdf"), p("Bills/b.pdf",
			"Archive/Bills/b.pdf")}, "Archive/Bills"},
		{"renamed too", "Bills", []store.FiledPlace{p("Bills/a.pdf", "Old/x.pdf")}, "Old"},
		{"parts kept", "Bills", []store.FiledPlace{p("Bills/2024/a.pdf", "Archive/Bills/2024/a.pdf"),
			p("Bills/2025/b.pdf", "Archive/Bills/2025/b.pdf")}, "Archive/Bills"},
		{"apart", "Bills", []store.FiledPlace{p("Bills/a.pdf", "Archive/a.pdf"), p("Bills/b.pdf", "Old/b.pdf")}, ""},
		{"some stayed", "Bills", []store.FiledPlace{p("Bills/a.pdf", "Archive/a.pdf"), p("Bills/b.pdf",
			"Bills/b.pdf")}, ""},
		{"none moved", "Bills", []store.FiledPlace{p("Bills/a.pdf", "Bills/a.pdf")}, ""},
		{"parts changed", "Bills", []store.FiledPlace{p("Bills/2024/a.pdf", "Archive/2025/a.pdf")}, ""},
		{"to the root", "Bills", []store.FiledPlace{p("Bills/a.pdf", "a.pdf")}, ""},
		{"filed elsewhere", "Bills", []store.FiledPlace{p("Billing/a.pdf", "Archive/a.pdf")}, ""},
		{"another root", "Bills", []store.FiledPlace{{Filed: "Bills/a.pdf", Now: "Archive/a.pdf"}}, ""},
		{"no start", "", []store.FiledPlace{p("2024/a.pdf", "Archive/2024/a.pdf")}, ""},
		{"no files", "Bills", nil, ""},
	}
	for _, tc := range tests {
		got, ok := newStart(tc.start, tc.places)
		if ok != (tc.want != "") || got != tc.want && ok {
			t.Errorf("%s: newStart = %q, %v; want %q", tc.name, got, ok, tc.want)
		}
	}
}

// TestMovedTo: a rule whose filed files were moved together is offered its move to with the new start, the parts
// kept; not when the new place leaves its inbox's synced directory.
func TestMovedTo(t *testing.T) {
	e := newFilingEnv(t)
	e.write("inbox/Acme Energy Bill 3.10.2026.pdf")
	e.scan()
	r := e.rule(bill)
	e.file(e.plan().Files)
	if _, ok, err := MovedTo(e.ctx, e.s, r); err != nil || ok {
		t.Fatalf("MovedTo before any move = %v, %v; want none", ok, err)
	}
	if err := osRename(e.root, "received", "Sync/received"); err != nil {
		t.Fatal(err)
	}
	e.scan()
	got, ok, err := MovedTo(e.ctx, e.s, r)
	if err != nil || !ok || got != "Sync/received/{YYYY}/{MM}" {
		t.Fatalf("MovedTo = %q, %v, %v; want Sync/received/{YYYY}/{MM}", got, ok, err)
	}
	e.synced("inbox")
	if got, ok, err := MovedTo(e.ctx, e.s, r); err != nil || ok {
		t.Errorf("MovedTo leaving the synced directory = %q, %v, %v; want none", got, ok, err)
	}
}

// osRename renames the directory from to to (each relative to root), making to's parent.
func osRename(root, from, to string) error {
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, to)), 0o700); err != nil {
		return err
	}
	return os.Rename(filepath.Join(root, from), filepath.Join(root, to))
}
