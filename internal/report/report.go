// Package report builds the `filo report` overview from the register: what the CLI renders.
package report

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/store"
)

// Report is everything `filo report` shows.
type Report struct {
	Roots       []store.RootTotal
	Largest     []store.FileRow
	Duplicates  store.Duplicates
	Broken      []store.LinkRow
	BrokenTotal int64
	Unreadable  []store.UnreadableRow
	UnreadTotal int64
	Events      []store.EventRow
	Status      map[store.Status]int64 // present files by lifespan status
	Undecided   int64                  // files that need a keep_until decision
	UndecidedIn []DirGroup             // the directories holding most of them
	Deleted     store.DeletedTotals    // what filo has deleted
	Snapshots   store.SnapshotInfo     // copies of the register
	Policies    int64                  // the named retention policies
	PolicyAttn  int64                  // of those, the ones that need attention (PolicyAttention)
	NeedDateIn  []string               // the policies of the files that need a file_date: "bills, 7y"
	RuleSet     int64                  // present files whose policy a directory rule set
	RuleTies    []store.RuleTie        // files no rule gives a policy: two or more rules match them equally
	Triggers    int64                  // the triggers
	TriggersDue []store.Trigger        // of those, the ones due for review (Trigger.Due), by name
}

// DirDepth is how many levels below a root the report groups files needing a decision by.
const DirDepth = 2

// StatusLabel names a lifespan status for people.
func StatusLabel(s store.Status) string {
	switch s {
	case store.StatusUnreadable:
		return "unreadable"
	case store.StatusPossibleMove:
		return "possible moves"
	case store.StatusNeedsFileDate:
		return "no file_date for their policy"
	case store.StatusUndated:
		return "no retention"
	case store.StatusChanged:
		return "past retention, changed since it was set"
	case store.StatusExpired:
		return "past retention"
	case store.StatusKept:
		return "kept"
	case store.StatusForever:
		return "kept forever"
	case store.StatusWaiting:
		return "waiting for a trigger"
	case store.StatusInForce:
		return "in force, no end"
	}
	return string(s)
}

// Build reads the report from the register, with top entries in each list. today (YYYY-MM-DD) decides which
// keep_until dates have passed.
func Build(ctx context.Context, s *store.Store, top int, today string) (Report, error) {
	var r Report
	var err error
	if r.Roots, err = s.RootTotals(ctx); err != nil {
		return r, err
	}
	files, err := s.Files(ctx, today, store.Filter{})
	if err != nil {
		return r, err
	}
	r.Status = map[store.Status]int64{}
	var undecided []store.FileItem
	for _, it := range files {
		r.Status[it.Status]++
		if it.RuleID != 0 {
			r.RuleSet++
		}
		if it.Status.NeedsDecision() {
			undecided = append(undecided, it)
		}
		// Named from the files the line counts, so a policy is named only for a file of that status.
		if p := it.Policy + ", " + it.PolicyValue; it.Status == store.StatusNeedsFileDate &&
			!slices.Contains(r.NeedDateIn, p) {
			r.NeedDateIn = append(r.NeedDateIn, p)
		}
	}
	slices.Sort(r.NeedDateIn)
	r.Undecided = int64(len(undecided))
	r.UndecidedIn = DirGroups(undecided, DirDepth, top)
	if r.Largest, err = s.Largest(ctx, top); err != nil {
		return r, err
	}
	if r.Duplicates, err = s.Duplicates(ctx, top); err != nil {
		return r, err
	}
	if r.Broken, r.BrokenTotal, err = s.BrokenLinks(ctx, top); err != nil {
		return r, err
	}
	if r.Unreadable, r.UnreadTotal, err = s.UnreadableFiles(ctx, top); err != nil {
		return r, err
	}
	if r.Events, err = s.RecentEvents(ctx, top); err != nil {
		return r, err
	}
	if r.Deleted, err = s.Deleted(ctx); err != nil {
		return r, err
	}
	if r.Snapshots, err = s.Snapshots(ctx, time.Now()); err != nil {
		return r, err
	}
	policies, err := s.Policies(ctx)
	if err != nil {
		return r, err
	}
	r.Policies = int64(len(policies))
	for _, rt := range r.Roots {
		ties, err := s.RuleTies(ctx, rt.Root.ID, today, time.Now())
		if err != nil {
			return r, err
		}
		r.RuleTies = append(r.RuleTies, ties...)
	}
	for _, p := range policies {
		if PolicyAttention(p, today) != PolicyFine {
			r.PolicyAttn++
		}
	}
	triggers, err := s.Triggers(ctx)
	if err != nil {
		return r, err
	}
	r.Triggers = int64(len(triggers))
	for _, t := range triggers {
		if t.Due(today) {
			r.TriggersDue = append(r.TriggersDue, t)
		}
	}
	return r, nil
}

// PolicyNeed is what needs attention about a policy (docs/design/named-retention-policies.md).
type PolicyNeed int

const (
	PolicyFine       PolicyNeed = iota // nothing
	PolicyNoValue                      // it has no value yet
	PolicyPassedNone                   // its date has passed and no file uses it
	PolicyPassed                       // its date has passed: its files are past their retention
	PolicyNoFileDate                   // it is a period, and some of its files have no file_date (Policy.NoFileDate)
)

// PolicyAttention is what needs attention about a policy: no value, a date passed, files with no file_date under a
// period. today is YYYY-MM-DD.
func PolicyAttention(p store.Policy, today string) PolicyNeed {
	dated := p.Value != "" && p.Value != store.Forever && !store.IsPeriod(p.Value)
	switch {
	case p.Value == "":
		return PolicyNoValue
	case dated && p.Value <= today && p.Files == 0:
		return PolicyPassedNone
	case dated && p.Value <= today:
		return PolicyPassed
	case p.NoFileDate > 0:
		return PolicyNoFileDate
	}
	return PolicyFine
}

// DirGroup is a directory and the files counted in it.
type DirGroup struct {
	Root, Rel    string // the root (absolute) and the directory relative to it ("." for the root itself)
	Files, Bytes int64
}

// DirGroups counts files by their directory, cut at depth levels below the root, largest count first, at most top.
// A symlink counts as a file but adds no bytes (its size is only the length of its target).
func DirGroups(items []store.FileItem, depth, top int) []DirGroup {
	m := map[string]*DirGroup{}
	for _, it := range items {
		parts := strings.Split(it.Path, "/")
		dirs := parts[:len(parts)-1]
		if len(dirs) > depth {
			dirs = dirs[:depth]
		}
		dir := filepath.Join(append([]string{it.RootPath}, dirs...)...)
		g := m[dir]
		if g == nil {
			rel := strings.Join(dirs, "/")
			if rel == "" {
				rel = "."
			}
			g = &DirGroup{Root: it.RootPath, Rel: rel}
			m[dir] = g
		}
		g.Files++
		if it.Kind == "file" {
			g.Bytes += it.Size
		}
	}
	out := make([]DirGroup, 0, len(m))
	for _, g := range m {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b DirGroup) int {
		if a.Files != b.Files {
			if a.Files > b.Files {
				return -1
			}
			return 1
		}
		if a.Root != b.Root {
			return strings.Compare(a.Root, b.Root)
		}
		return strings.Compare(a.Rel, b.Rel)
	})
	if len(out) > top {
		out = out[:top]
	}
	return out
}

// EventParts splits an event into its kind as a word ("moved", "missing", …) and, for a move, the path it came
// from ("" otherwise); its path and detail are the event's own.
func EventParts(e store.Event) (word, from string) {
	switch e.Kind {
	case "moved":
		return "moved", e.OtherPath
	case "possible_move":
		return "possible move", e.OtherPath
	case store.EventDeleted:
		return "deleted", ""
	case store.EventSameAsDeleted:
		return "new", ""
	case store.EventCopyTags:
		return "took tags", ""
	case store.EventOtherFS:
		return "other filesystem", ""
	}
	return e.Kind, ""
}
