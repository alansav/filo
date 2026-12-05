package share

import (
	"context"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
)

// TestOrigins: a candidate whose retention another device decided names it; one outside every synced directory
// names none; the other trusted device sharing the candidates' synced directory is listed with when it was seen.
func TestOrigins(t *testing.T) {
	ctx := context.Background()
	a, b := pair(t, map[string]string{"bills/gas.pdf": "gas"})
	a.set("bills/gas.pdf", "2020-01-01", "1y", t0.Add(time.Minute))
	syncFilo(t, a, b)
	rep, err := Import(ctx, b.s, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	roots, err := b.s.Roots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sd := mustDir(t, b)
	var in, out store.Candidate
	in.FileID, in.RootID, in.Path = b.file("bills/gas.pdf"), roots[0].ID, sd.Dir+"/bills/gas.pdf"
	if sd.Dir == "" {
		in.Path = "bills/gas.pdf"
	}
	out.RootID, out.Path = roots[0].ID, "outside/x.txt"
	from, unknown, err := Origins(ctx, b.s, rep, []store.Candidate{in, out})
	if err != nil {
		t.Fatal(err)
	}
	if from[0].Device != "laptop" || from[0].Dev != a.dev().ID || from[0].Decided == "" {
		t.Errorf("the shared candidate's retention from %+v, want laptop", from[0])
	}
	if from[1] != (RetentionFrom{}) {
		t.Errorf("the candidate outside from %+v, want none", from[1])
	}
	if len(unknown) != 1 || unknown[0].Device != "laptop" || !unknown[0].Known || unknown[0].Dir.ID != sd.ID {
		t.Errorf("unknown = %+v, want laptop, seen, in the synced directory", unknown)
	}
	if from, unknown, err := Origins(ctx, b.s, Report{}, []store.Candidate{in}); err != nil || len(from) != 1 ||
		from[0] != (RetentionFrom{}) || unknown != nil {
		t.Errorf("with no synced directories: %+v, %+v, %v; want nothing", from, unknown, err)
	}
}
