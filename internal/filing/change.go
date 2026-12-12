package filing

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Changing a filing rule's fields by name (docs/design/file-rules.md, "Managing rules"): what filo rules add, set and
// copy are given for each field, applied to a rule. The store checks the rule as a whole.

// Drop is the value that drops a field: it is then not set.
const Drop = "-"

var (
	// ErrChangeValue means a value a field never takes: file_date other than name or ?, covers other than ?, or
	// matches dropped.
	ErrChangeValue = errors.New("not a value this field takes")
	// ErrNoSuchTag means a tag to remove that the rule does not have.
	ErrNoSuchTag = errors.New("the rule has no such tag")
)

// Change is the fields given, each nil when not given: a value, store.Asked, or Drop. Tags are added and Untags
// removed (Untags first), each as filo tag and filo untag take one.
type Change struct {
	Matches, RenameTo, MoveTo, FileDate, Covers, Retention *string
	Tags, Untags                                           []string
}

// Empty says whether no field is given.
func (c Change) Empty() bool {
	return c.Matches == nil && c.RenameTo == nil && c.MoveTo == nil && c.FileDate == nil && c.Covers == nil &&
		c.Retention == nil && len(c.Tags) == 0 && len(c.Untags) == 0
}

// Apply returns r with the fields given changed. It checks what only a field's own value tells (a file_date, a
// covers, a tag); the rule as a whole is checked when the store writes it.
func (c Change) Apply(r store.FilingRule) (store.FilingRule, error) {
	set := func(name string, field *string, v *string) error {
		switch {
		case v == nil:
		case *v == Drop && name == "matches":
			return fmt.Errorf("matches %q: %w (a rule always has one)", *v, ErrChangeValue)
		case *v == Drop:
			*field = ""
		default:
			*field = *v
		}
		return nil
	}
	for _, f := range []struct {
		name  string
		field *string
		v     *string
	}{{"matches", &r.Matches, c.Matches}, {"rename to", &r.RenameTo, c.RenameTo},
		{"move to", &r.MoveTo, c.MoveTo}, {"retention", &r.Policy, c.Retention}} {
		if err := set(f.name, f.field, f.v); err != nil {
			return store.FilingRule{}, err
		}
	}
	if v := c.FileDate; v != nil {
		if *v != store.FileDateFromName && *v != store.Asked && *v != Drop {
			return store.FilingRule{}, fmt.Errorf("file_date %q: %w (name, ? or -)", *v, ErrChangeValue)
		}
		_ = set("file_date", &r.FileDate, v)
	}
	if v := c.Covers; v != nil {
		if *v != store.Asked && *v != Drop {
			return store.FilingRule{}, fmt.Errorf("covers %q: %w (? or -: a cover is never set by a rule)", *v,
				ErrChangeValue)
		}
		_ = set("covers", &r.Covers, v)
	}
	if len(c.Tags) > 0 || len(c.Untags) > 0 {
		var err error
		if r.Tags, err = c.applyTags(r.Tags); err != nil {
			return store.FilingRule{}, err
		}
	}
	return r, nil
}

// applyTags returns had with c's Untags removed, then its Tags added (one already there is not added twice).
func (c Change) applyTags(had []store.FilingTag) ([]store.FilingTag, error) {
	out := slices.Clone(had)
	for _, u := range c.Untags {
		q, err := tags.ParseRemoval(u)
		if err != nil {
			return nil, err
		}
		n := len(out)
		out = slices.DeleteFunc(out, func(t store.FilingTag) bool {
			if q.Key != t.Key {
				return false
			}
			return q.AnyValue || (t.Value != store.Asked && tags.Fold(t.Value) == tags.Fold(q.Value)) ||
				(t.Value == store.Asked && q.Value == store.Asked)
		})
		if len(out) == n {
			return nil, fmt.Errorf("%s: %w", q, ErrNoSuchTag)
		}
	}
	for _, s := range c.Tags {
		t, err := parseRuleTag(s)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(out, func(o store.FilingTag) bool {
			return o.Key == t.Key && tags.Fold(o.Value) == tags.Fold(t.Value)
		}) {
			out = append(out, t)
		}
	}
	return out, nil
}

// parseRuleTag reads a tag a rule gives: KEY:? for a key asked for each file, else a tag as filo tag takes one.
func parseRuleTag(s string) (store.FilingTag, error) {
	if key, v, ok := strings.Cut(strings.TrimSpace(s), ":"); ok && strings.TrimSpace(v) == store.Asked &&
		tags.ValidKey(key) {
		return store.FilingTag{Key: strings.ToLower(key), Value: store.Asked}, nil
	}
	t, err := tags.Parse(s)
	if err != nil {
		return store.FilingTag{}, err
	}
	return store.FilingTag{Key: t.Key, Value: t.Value}, nil
}
