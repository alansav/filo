package tagcsv

import (
	"testing"

	"github.com/alansav/filo/internal/store"
)

// FuzzParseCell reads any text as a tags cell: ParseCell returns without a panic, gives no tag twice, and the tags it
// reads, written back as export writes them (GuardCell), read back as the same tags. `go test` runs the seeds;
// `go test -fuzz FuzzParseCell ./internal/tagcsv` fuzzes by hand.
func FuzzParseCell(f *testing.F) {
	for _, s := range []string{
		"Type:Bill ;  urgent;; type:bill ", "'=x; y", "  ", "sender:", "a*b", "'@home", "-1; +2", "key:a:b",
		"Ünïcode; ÜNÏCODE", "\t;\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, cell string) {
		got, err := ParseCell(cell)
		if err != nil {
			return
		}
		for i := range got {
			for _, o := range got[:i] {
				if got[i].Same(o) {
					t.Fatalf("ParseCell(%q) gives %q twice", cell, got[i])
				}
			}
		}
		joined := store.JoinTags(got)
		again, err := ParseCell(GuardCell(joined))
		if err != nil || store.JoinTags(again) != joined {
			t.Fatalf("ParseCell(%q) = %q, written back and read again %q, %v", cell, joined, store.JoinTags(again), err)
		}
	})
}
