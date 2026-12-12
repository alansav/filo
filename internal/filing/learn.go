// Package filing learns filing rules from how the person filed the files that arrived in an inbox
// (docs/design/file-rules.md, "Learning"): it offers rules, never makes one on its own. Then it files the files
// waiting in an inbox by the rules accepted, and settles the questions left about them ("Filing"): what the rule
// gives each file, what is asked, and the moves, made through internal/dispose.
package filing

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Offer is a filing rule offered from the examples it was learned from.
type Offer struct {
	Rule     store.FilingRule      // RootID, RootPath, Inbox and the fields; no ID until it is accepted
	Examples []store.FilingExample // in the order they appeared
	Similar  *Similar              // the rule it is similar to, and that rule amended to take it; nil when none
}

// Open is where the most recent example is now, to open it; "" when no example is still there.
func (o Offer) Open() string {
	for i := len(o.Examples) - 1; i >= 0; i-- {
		if x := o.Examples[i]; x.Current != "" {
			return filepath.Join(x.RootPath, filepath.FromSlash(x.Current))
		}
	}
	return ""
}

// Inbox is a directory of a root, relative to it.
type Inbox struct {
	RootID int64
	Dir    string
}

// Learn reads the examples whose inbox is at dir or below it in a root (rootID 0: every root), the rules and the
// declined offers of their inboxes, and returns the offers.
func Learn(ctx context.Context, s *store.Store, rootID int64, dir string) ([]Offer, error) {
	xs, err := s.FilingExamples(ctx, rootID, dir)
	if err != nil {
		return nil, err
	}
	if len(xs) == 0 {
		return nil, nil
	}
	rules, err := s.FilingRules(ctx, rootID, dir)
	if err != nil {
		return nil, err
	}
	declined := map[Inbox][]string{}
	for _, x := range xs {
		in := Inbox{x.RootID, x.Inbox}
		if _, ok := declined[in]; ok {
			continue
		}
		if declined[in], err = s.FilingDeclines(ctx, x.RootID, x.Inbox); err != nil {
			return nil, err
		}
	}
	offers := Offers(xs, rules, declined)
	for i := range offers {
		if p := offers[i].Rule.Policy; p != "" && p != store.Asked {
			pol, err := s.Policy(ctx, p)
			if err != nil {
				return nil, err
			}
			offers[i].Rule.PolicyValue = pol.Value
		}
	}
	return offers, nil
}

// Offers works out the offers from the examples (in the order they appeared): for each inbox, its examples are
// grouped by shape, leaving out a file a rule of the inbox or a declined offer matches; a group whose shape has a
// date is offered from one example, one without from two; an offer similar to an enabled rule of its inbox says so.
// The offers are in the order of their inboxes' first example, then of their own.
func Offers(xs []store.FilingExample, rules []store.FilingRule, declined map[Inbox][]string) []Offer {
	taken := map[Inbox][]filetemplate.Shape{}
	for _, r := range rules {
		if sh, err := filetemplate.ParseShape(r.Matches); err == nil {
			in := Inbox{r.RootID, r.Inbox}
			taken[in] = append(taken[in], sh)
		}
	}
	for in, ms := range declined {
		for _, m := range ms {
			if sh, err := filetemplate.ParseShape(m); err == nil {
				taken[in] = append(taken[in], sh)
			}
		}
	}
	var inboxes []Inbox
	byInbox := map[Inbox][]store.FilingExample{}
	for _, x := range xs {
		in := Inbox{x.RootID, x.Inbox}
		if slices.ContainsFunc(taken[in], func(sh filetemplate.Shape) bool { return matched(sh, x.Name) }) {
			continue
		}
		if _, ok := byInbox[in]; !ok {
			inboxes = append(inboxes, in)
		}
		byInbox[in] = append(byInbox[in], x)
	}
	var out []Offer
	for _, in := range inboxes {
		for _, g := range groups(byInbox[in]) {
			if g.date == nil && len(g.xs) < 2 {
				continue
			}
			if r, ok := learn(g); ok {
				o := Offer{Rule: r, Examples: g.xs}
				o.Similar = similarTo(o, rules)
				out = append(out, o)
			}
		}
	}
	return out
}

// matched reports whether a name is of a shape: it matches it, even if its date cannot be read or it matches in
// more than one way.
func matched(sh filetemplate.Shape, name string) bool {
	_, err := sh.Match(name)
	return !errors.Is(err, filetemplate.ErrNoMatch)
}

// group is the examples of one shape: the literal text before and after the date (or the whole name, with no
// date), and the date's formats every example reads its date by.
type group struct {
	xs   []store.FilingExample
	key  string
	date []string // the formats; nil when the shape has no date
}

// groups groups the examples of one inbox by their shape, in the order of each group's first example.
func groups(xs []store.FilingExample) []*group {
	var out []*group
	for _, x := range xs {
		sh := shapeOf(x)
		key := strings.ToLower(sh.before) + "\x00" + strings.ToLower(sh.after)
		var g *group
		for _, h := range out {
			if h.key != key || (h.date == nil) != (sh.formats == nil) {
				continue
			}
			if sh.formats == nil {
				g = h
				break
			}
			if both := common(h.date, sh.formats); len(both) > 0 {
				h.date, g = both, h
				break
			}
		}
		if g == nil {
			g = &group{key: key, date: sh.formats}
			out = append(out, g)
		}
		g.xs = append(g.xs, x)
	}
	return out
}

// common returns the formats in both a and b, in a's order.
func common(a, b []string) []string {
	var out []string
	for _, f := range a {
		if slices.Contains(b, f) {
			out = append(out, f)
		}
	}
	return out
}

// learn works out a group's rule from its examples; false if its matches cannot be written.
func learn(g *group) (store.FilingRule, bool) {
	last := g.xs[len(g.xs)-1]
	sh := shapeOf(last)
	matches := filetemplate.Quote(last.Name)
	if g.date != nil {
		matches = filetemplate.Quote(sh.before) + "{date:" + strings.Join(g.date, "|") + "}" +
			filetemplate.Quote(sh.after)
	}
	shape, err := filetemplate.ParseShape(matches)
	if err != nil {
		return store.FilingRule{}, false
	}
	r := store.FilingRule{RootID: last.RootID, RootPath: last.RootPath, Inbox: last.Inbox, Matches: shape.String()}
	switch {
	case g.date != nil:
		r.FileDate = store.FileDateFromName
	case slices.ContainsFunc(g.xs, func(x store.FilingExample) bool { return x.FileDate != "" }):
		r.FileDate = store.Asked
	}
	dated := r.FileDate != ""
	r.RenameTo = field(g.xs, dated, func(x store.FilingExample) (string, bool) { return x.FiledName, x.FiledName != x.Name },
		func(t string) bool { _, err := filetemplate.ParseName(t, shape); return err == nil })
	r.MoveTo = field(g.xs, dated, func(x store.FilingExample) (string, bool) { return x.FiledDir, x.FiledDir != x.Inbox },
		func(t string) bool { _, err := filetemplate.ParseDir(t, shape); return err == nil })
	if !slices.ContainsFunc(g.xs, func(x store.FilingExample) bool { return !x.Covered }) {
		r.Covers = store.Asked
	}
	r.Policy = retention(g.xs)
	r.Tags = commonTags(g.xs)
	return r, true
}

// field works out rename to or move to: not set when no example changed it, the template every example's result
// gives (the date written as fields when dated), or asked.
func field(xs []store.FilingExample, dated bool, result func(store.FilingExample) (string, bool),
	valid func(string) bool) string {
	if !slices.ContainsFunc(xs, func(x store.FilingExample) bool { _, changed := result(x); return changed }) {
		return ""
	}
	var both map[string]score
	for _, x := range xs {
		s, _ := result(x)
		var d *time.Time
		if t, err := time.Parse(time.DateOnly, x.FileDate); err == nil && dated {
			d = &t
		}
		cs := candidates(s, d)
		if both == nil {
			both = cs
			continue
		}
		for t := range both {
			if _, ok := cs[t]; !ok {
				delete(both, t)
			}
		}
	}
	best, found := "", false
	for t, sc := range both {
		if valid(t) && (!found || sc.better(both[best]) || !both[best].better(sc) && t < best) {
			best, found = t, true
		}
	}
	if !found {
		return store.Asked
	}
	return best
}

// retention is the policy every example has; asked if they differ or one has a retention of its own; "" if none has
// one.
func retention(xs []store.FilingExample) string {
	p := xs[0].Policy
	for _, x := range xs {
		if x.OwnRetention || x.Policy != p {
			return store.Asked
		}
	}
	return p
}

// commonTags is each tag every example has, and KEY:? for a key every example has with no value common to all;
// ordered by key, then value as folded.
func commonTags(xs []store.FilingExample) []store.FilingTag {
	type kv struct{ key, folded string }
	spelled := map[kv]string{}
	count := map[kv]int{}
	keys := map[string]int{}
	for _, x := range xs {
		seen := map[string]bool{}
		for _, t := range x.Tags {
			k := kv{t.Key, tags.Fold(t.Value)}
			spelled[k] = t.Value // the latest example's spelling
			count[k]++
			if !seen[t.Key] {
				seen[t.Key] = true
				keys[t.Key]++
			}
		}
	}
	var out []store.FilingTag
	has := map[string]bool{}
	for k, n := range count {
		if n == len(xs) {
			out = append(out, store.FilingTag{Key: k.key, Value: filetemplate.Quote(spelled[k])}) // a value is a template
			has[k.key] = true
		}
	}
	for key, n := range keys {
		if key != "" && n == len(xs) && !has[key] {
			out = append(out, store.FilingTag{Key: key, Value: store.Asked})
		}
	}
	slices.SortFunc(out, func(a, b store.FilingTag) int {
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return strings.Compare(tags.Fold(a.Value), tags.Fold(b.Value))
	})
	return out
}
