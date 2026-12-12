package filing

import (
	"slices"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// A similar rule (docs/design/file-rules.md, "A similar rule"): an offer whose examples a rule of the same inbox
// would have filed as they were filed, once one stretch of words of its matches is a part, is offered as an
// amendment of that rule as well as a new rule.

// Similar is the rule an offer is similar to, and the rule amended to take the offer's files too (its part named
// by DefaultPartName until the person names it).
type Similar struct {
	Rule, Amended store.FilingRule
}

// similarTo returns the one enabled rule of the offer's inbox that Amend amends to take it; nil with none, or more
// than one.
func similarTo(o Offer, rules []store.FilingRule) *Similar {
	var found *Similar
	for _, r := range rules {
		if r.Disabled || r.RootID != o.Rule.RootID || r.Inbox != o.Rule.Inbox {
			continue
		}
		amended, ok := Amend(r, o, DefaultPartName(r.Matches, nil))
		if !ok {
			continue
		}
		if found != nil {
			return nil
		}
		found = &Similar{Rule: r, Amended: amended}
	}
	return found
}

// Amend returns rule with the stretch of words its matches differs from the offer's in made the part name, and
// that text the part in its other fields too (as the walk marks a part); false when they are not similar, or the
// rule so amended would not have filed each example of the offer as it was filed: the same name and directory, and
// the same retention (or the rule's asked). A tag value an example does not have becomes asked.
func Amend(rule store.FilingRule, o Offer, name string) (store.FilingRule, bool) {
	rs, err := filetemplate.ParseShape(rule.Matches)
	if err != nil {
		return store.FilingRule{}, false
	}
	os, err := filetemplate.ParseShape(o.Rule.Matches)
	if err != nil {
		return store.FilingRule{}, false
	}
	widened, text, ok := rs.Widen(os, name)
	if !ok || (rule.Policy != store.Asked && rule.Policy != o.Rule.Policy) {
		return store.FilingRule{}, false
	}
	out := rule
	out.Matches = widened.String()
	out.Tags = slices.Clone(rule.Tags)
	follow(&out, text, name)
	for _, x := range o.Examples {
		v, err := widened.Match(x.Name)
		if err != nil {
			return store.FilingRule{}, false
		}
		if d, err := time.Parse(time.DateOnly, x.FileDate); err == nil && !v.HasDate {
			v.Date, v.HasDate = d, true
		}
		if !filedAs(out.RenameTo, x.Name, x.FiledName, widened, v, filetemplate.ParseName) ||
			!filedAs(out.MoveTo, x.Inbox, x.FiledDir, widened, v, filetemplate.ParseDir) {
			return store.FilingRule{}, false
		}
		for i, t := range out.Tags {
			if t.Value == store.Asked {
				continue
			}
			if !hasFilled(x, t, widened, v) {
				if t.Key == "" {
					return store.FilingRule{}, false // a bare tag has no key to ask
				}
				out.Tags[i].Value = store.Asked
			}
		}
	}
	if _, err := store.CheckFilingRule(out); err != nil {
		return store.FilingRule{}, false
	}
	return out, true
}

// filedAs reports whether a rule's rename to or move to (tpl) gives what an example was filed as: kept (before) when
// not set, anything when asked, else the template filled from the example's name.
func filedAs(tpl, before, filed string, sh filetemplate.Shape, v filetemplate.Values,
	parse func(string, filetemplate.Shape) (filetemplate.Template, error)) bool {
	switch tpl {
	case "":
		return filed == before
	case store.Asked:
		return true
	}
	t, err := parse(tpl, sh)
	if err != nil {
		return false
	}
	got, err := t.Fill(v)
	return err == nil && got == filed
}

// hasFilled reports whether the example has the rule's tag t, its value filled from the example's name.
func hasFilled(x store.FilingExample, t store.FilingTag, sh filetemplate.Shape, v filetemplate.Values) bool {
	tpl, err := filetemplate.ParseValue(t.Value, sh)
	if err != nil {
		return false
	}
	value, err := tpl.Fill(v)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(x.Tags, func(o store.FilingTag) bool {
		return o.Key == t.Key && tags.Fold(o.Value) == tags.Fold(value)
	})
}
