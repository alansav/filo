package share

import (
	"context"
	"errors"
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestRulesAbove: the rules above a synced directory are found, previewed, copied and moved to its top; the synced
// directory is found under the directory of a rule above it.
func TestRulesAbove(t *testing.T) {
	ctx := context.Background()
	a := newNode(t, "laptop")
	a.write("bills/gas.pdf", "gas")
	if err := a.s.AddPolicy(ctx, "bills", "7y", t0); err != nil {
		t.Fatal(err)
	}
	roots, err := a.s.Roots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rootID := roots[0].ID
	for _, p := range []string{"*.pdf", "*.txt"} {
		if _, _, _, err := a.s.AddRule(ctx, rootID, "", p, "bills", "2026-11-28", t0); err != nil {
			t.Fatal(err)
		}
	}
	a.scan()
	sd := a.mark()
	if sd.Dir == "" {
		t.Fatal("the synced directory is the root's top; the test needs one inside it")
	}

	under, err := SyncedUnder(ctx, a.s, rootID, "")
	if err != nil || len(under) != 1 || under[0].ID != sd.ID {
		t.Fatalf("SyncedUnder the root = %+v, %v; want the synced directory", under, err)
	}
	if under, err := SyncedUnder(ctx, a.s, rootID, sd.Dir); err != nil || len(under) != 0 {
		t.Errorf("SyncedUnder the synced directory itself = %+v, %v; want none", under, err)
	}
	above, err := RulesAbove(ctx, a.s, sd)
	if err != nil || len(above) != 2 {
		t.Fatalf("RulesAbove = %+v, %v; want the two rules on the root", above, err)
	}
	pdf, txt := above[0], above[1]
	if pdf.Pattern != "*.pdf" {
		pdf, txt = txt, pdf
	}
	p, err := PreviewRuleTo(ctx, a.s, sd, pdf, "2026-11-28", t0)
	if err != nil {
		t.Fatal(err)
	}
	if p.Outside != 0 {
		t.Errorf("preview %+v: no file outside the synced directory", p)
	}

	if err := CopyRuleTo(ctx, a.s, sd, pdf, false, "2026-11-28", t0); err != nil {
		t.Fatal(err)
	}
	if err := CopyRuleTo(ctx, a.s, sd, txt, true, "2026-11-28", t0); err != nil {
		t.Fatal(err)
	}
	atTop := rulesAt(t, a.s, rootID, sd.Dir)
	onRoot := rulesAt(t, a.s, rootID, "")
	if !atTop["*.pdf"] || !atTop["*.txt"] || !onRoot["*.pdf"] || onRoot["*.txt"] {
		t.Errorf("after copying *.pdf and moving *.txt: at the top %v, on the root %v", atTop, onRoot)
	}
	if err := CopyRuleTo(ctx, a.s, sd, pdf, false, "2026-11-28", t0); !errors.Is(err, ErrRuleNotCopied) {
		t.Errorf("copying a rule there already = %v, want ErrRuleNotCopied", err)
	}
}

// rulesAt is the patterns of the rules on exactly dir.
func rulesAt(t *testing.T, s *store.Store, rootID int64, dir string) map[string]bool {
	t.Helper()
	rs, err := s.Rules(context.Background(), rootID, dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, r := range rs {
		if r.Dir == dir {
			out[r.Pattern] = true
		}
	}
	return out
}
