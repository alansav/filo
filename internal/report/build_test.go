package report

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
)

// scanned opens a register in a temp dir, adds a temp dir holding files (path relative to it: content) as its root
// and scans it.
func scanned(t *testing.T, files map[string]string) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := store.Open(ctx, store.Options{DBPath: filepath.Join(privateDir(t), "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.AddRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := reconcile.Scan(ctx, s, reconcile.Options{Target: root}); err != nil {
		t.Fatal(err)
	}
	return s, root
}

// privateDir is a temp dir only this user can write to: the store refuses a database directory others can write to,
// which a t.TempDir is under a umask of 002.
func privateDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.Chmod(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestBuild(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	s, root := scanned(t, map[string]string{
		"a.txt":        "a",
		"big.bin":      strings.Repeat("x", 1000),
		"docs/x/b.txt": "same",
		"docs/x/c.txt": "same",
	})
	files, err := s.Files(ctx, "2026-01-01", store.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == "a.txt" {
			if _, err := s.SetRetention(ctx, f.FileID, store.Forever, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.AddPolicy(ctx, "old", "2020-01-01", now); err != nil { // passed, no files: needs attention
		t.Fatal(err)
	}
	if err := s.AddPolicy(ctx, "bills", "7y", now); err != nil {
		t.Fatal(err)
	}
	for _, nt := range []store.NewTrigger{{Name: "car-sold", Review: "1m"}, {Name: "house-sold", Review: "10y"}} {
		if _, err := s.AddTrigger(ctx, nt, "2026-01-01", now); err != nil {
			t.Fatal(err)
		}
	}

	r, err := Build(ctx, s, 10, "2027-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Roots) != 1 || r.Roots[0].Root.Path != root || r.Roots[0].Files != 4 || r.Roots[0].Bytes != 1009 {
		t.Errorf("Roots = %+v", r.Roots)
	}
	if r.Status[store.StatusForever] != 1 || r.Status[store.StatusUndated] != 3 {
		t.Errorf("Status = %v, want 1 forever and 3 with no retention", r.Status)
	}
	if r.Undecided != 3 {
		t.Errorf("Undecided = %d, want 3", r.Undecided)
	}
	wantIn := []DirGroup{{Root: root, Rel: "docs/x", Files: 2, Bytes: 8}, {Root: root, Rel: ".", Files: 1, Bytes: 1000}}
	if len(r.UndecidedIn) != len(wantIn) || r.UndecidedIn[0] != wantIn[0] || r.UndecidedIn[1] != wantIn[1] {
		t.Errorf("UndecidedIn = %+v, want %+v", r.UndecidedIn, wantIn)
	}
	if len(r.Largest) != 4 || r.Largest[0].Rel != "big.bin" {
		t.Errorf("Largest = %+v, want big.bin first of 4", r.Largest)
	}
	if r.Duplicates.Groups != 1 || r.Duplicates.Copies != 2 {
		t.Errorf("Duplicates = %+v, want one group of two copies", r.Duplicates)
	}
	if r.Policies != 2 || r.PolicyAttn != 1 {
		t.Errorf("Policies = %d, PolicyAttn = %d, want 2 and 1", r.Policies, r.PolicyAttn)
	}
	if r.Triggers != 2 || len(r.TriggersDue) != 1 || r.TriggersDue[0].Name != "car-sold" {
		t.Errorf("Triggers = %d, TriggersDue = %+v, want 2 and car-sold", r.Triggers, r.TriggersDue)
	}
	if len(r.NeedDateIn) != 0 || r.RuleSet != 0 || len(r.RuleTies) != 0 {
		t.Errorf("NeedDateIn = %v, RuleSet = %d, RuleTies = %v, want none", r.NeedDateIn, r.RuleSet, r.RuleTies)
	}

	r, err = Build(ctx, s, 1, "2027-01-01") // top cuts the lists, not the counts
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Largest) != 1 || len(r.UndecidedIn) != 1 || r.Undecided != 3 {
		t.Errorf("top 1: Largest = %+v, UndecidedIn = %+v, Undecided = %d", r.Largest, r.UndecidedIn, r.Undecided)
	}
}

func TestBuildEmpty(t *testing.T) {
	s, err := store.Open(context.Background(), store.Options{DBPath: filepath.Join(privateDir(t), "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err := Build(context.Background(), s, 10, "2027-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Roots) != 0 || r.Undecided != 0 || r.Policies != 0 || r.Triggers != 0 || r.Status == nil {
		t.Errorf("empty register: %+v", r)
	}
}

// TestBuildRuleNeedsDate: a rule giving files a duration policy counts them as set by a rule and names the policy
// among those needing a file_date.
func TestBuildRuleNeedsDate(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	s, _ := scanned(t, map[string]string{"a.txt": "a", "bank/b.txt": "b", "bank/c.txt": "c"})
	if err := s.AddPolicy(ctx, "bills", "7y", now); err != nil {
		t.Fatal(err)
	}
	roots, err := s.Roots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.AddRule(ctx, roots[0].ID, "bank", "", "bills", "2026-11-16", now); err != nil {
		t.Fatal(err)
	}
	r, err := Build(ctx, s, 10, "2027-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if r.RuleSet != 2 || r.Status[store.StatusNeedsFileDate] != 2 {
		t.Errorf("RuleSet = %d, Status = %v, want 2 set by the rule, both needing a file_date", r.RuleSet, r.Status)
	}
	if len(r.NeedDateIn) != 1 || r.NeedDateIn[0] != "bills, 7y" {
		t.Errorf("NeedDateIn = %v, want [bills, 7y]", r.NeedDateIn)
	}
}
