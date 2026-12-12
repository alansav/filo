package filing

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/store"
)

// The edit walk's changes to a rule (docs/design/file-rules.md, "Editing"): the parts marked on the words of matches
// and followed into the other fields, then each field as the person gives it, each checked as it is given. The rule
// as a whole is checked at the end, by store.CheckFilingRule.

// WalkFields is the fields the walk shows after the parts, in order; then each tag.
var WalkFields = []string{store.QuestionRenameTo, store.QuestionMoveTo, store.QuestionFileDate, store.QuestionCovers,
	store.QuestionRetention}

// ErrNotTag means a tag given in the walk that is not KEY:VALUE, KEY:? or a bare tag.
var ErrNotTag = errors.New("not a tag")

// DefaultPartName is the name a part gets when the person gives none: the smallest number from 1 that no part of
// matches, and none in taken, has.
func DefaultPartName(matches string, taken []string) string {
	var parts []string
	if sh, err := filetemplate.ParseShape(matches); err == nil {
		parts = sh.Parts()
	}
	for n := 1; ; n++ {
		name := strconv.Itoa(n)
		if !slices.Contains(parts, name) && !slices.Contains(taken, name) {
			return name
		}
	}
}

// MarkParts returns r with each pick a part of matches, and the text each covers, wherever it is whole words in
// rename to, move to and the tags' values, that part too.
func MarkParts(r store.FilingRule, picks []filetemplate.Pick) (store.FilingRule, error) {
	sh, err := filetemplate.ParseShape(r.Matches)
	if err != nil {
		return store.FilingRule{}, err
	}
	widened, err := sh.WithParts(picks)
	if err != nil {
		return store.FilingRule{}, err
	}
	ws := sh.Words()
	out := r
	out.Matches = widened.String()
	out.Tags = slices.Clone(r.Tags)
	for _, p := range picks {
		follow(&out, p.Text(ws, sh), p.Name)
	}
	return out, nil
}

// follow puts the part name where text is whole words in r's rename to, move to and tag values.
func follow(r *store.FilingRule, text, name string) {
	for _, v := range []*string{&r.RenameTo, &r.MoveTo} {
		if *v != "" && *v != store.Asked {
			*v = filetemplate.Substitute(*v, text, name)
		}
	}
	for i, t := range r.Tags {
		if t.Value != store.Asked {
			r.Tags[i].Value = filetemplate.Substitute(t.Value, text, name)
		}
	}
}

// Field is the value of a field of WalkFields in r, as the walk shows it: "" for not set.
func Field(r store.FilingRule, field string) string {
	switch field {
	case store.QuestionRenameTo:
		return r.RenameTo
	case store.QuestionMoveTo:
		return r.MoveTo
	case store.QuestionFileDate:
		return r.FileDate
	case store.QuestionCovers:
		return r.Covers
	default:
		return r.Policy
	}
}

// SetField returns r with field (one of WalkFields) set to value as the walk takes it (a template or value, ?, or
// Drop), checked as far as the field alone tells: its template against matches (the date allowed: whether the rule
// has one is checked at the end), file_date from the name only with a date in matches, the retention a policy's name.
func SetField(r store.FilingRule, field, value string) (store.FilingRule, error) {
	var c Change
	switch field {
	case store.QuestionRenameTo:
		c.RenameTo = &value
	case store.QuestionMoveTo:
		c.MoveTo = &value
	case store.QuestionFileDate:
		c.FileDate = &value
	case store.QuestionCovers:
		c.Covers = &value
	case store.QuestionRetention:
		c.Retention = &value
	default:
		return store.FilingRule{}, fmt.Errorf("%s: %w", field, store.ErrQuestionField)
	}
	out, err := c.Apply(r)
	if err != nil {
		return store.FilingRule{}, err
	}
	if field == store.QuestionRetention {
		if out.Policy != "" && out.Policy != store.Asked {
			if out.Policy, err = store.PolicyName(out.Policy); err != nil {
				return store.FilingRule{}, err
			}
		}
		return out, nil
	}
	probe := store.FilingRule{RootID: r.RootID, Inbox: r.Inbox, Matches: r.Matches, FileDate: store.Asked}
	switch field {
	case store.QuestionRenameTo:
		probe.RenameTo = out.RenameTo
	case store.QuestionMoveTo:
		probe.MoveTo = out.MoveTo
	case store.QuestionFileDate:
		probe.FileDate = out.FileDate
	case store.QuestionCovers:
		probe.Covers = out.Covers
	}
	checked, err := store.CheckFilingRule(probe)
	if err != nil {
		return store.FilingRule{}, err
	}
	out.RenameTo, out.MoveTo = keepChecked(out.RenameTo, checked.RenameTo), keepChecked(out.MoveTo, checked.MoveTo)
	return out, nil
}

// keepChecked is a template in its stored form, as the check gave it, or the value as it was when not set.
func keepChecked(v, checked string) string {
	if checked != "" {
		return checked
	}
	return v
}

// SetTag returns r with its tag i given value: a new value (a template), ? (its key asked, so not a bare tag), or
// Drop.
func SetTag(r store.FilingRule, i int, value string) (store.FilingRule, error) {
	out := r
	out.Tags = slices.Clone(r.Tags)
	t := r.Tags[i]
	switch {
	case value == Drop:
		out.Tags = slices.Delete(out.Tags, i, i+1)
		return out, nil
	case value == store.Asked && t.Key == "":
		return store.FilingRule{}, fmt.Errorf("%s: a bare tag has no key to ask: %w", t, ErrNotTag)
	}
	t.Value = value
	if err := checkTag(r, t); err != nil {
		return store.FilingRule{}, err
	}
	out.Tags[i] = t
	return out, nil
}

// AddTag returns r with the tag s (KEY:VALUE, its value a template, KEY:? or a bare tag) added; one it has already
// is not added twice.
func AddTag(r store.FilingRule, s string) (store.FilingRule, error) {
	t, err := parseRuleTag(s)
	if err != nil {
		return store.FilingRule{}, fmt.Errorf("%w: %w", ErrNotTag, err)
	}
	if err := checkTag(r, t); err != nil {
		return store.FilingRule{}, err
	}
	out := r
	out.Tags, err = Change{Tags: []string{s}}.applyTags(r.Tags)
	return out, err
}

// checkTag checks a tag of r as the store does, its value a template against r's matches.
func checkTag(r store.FilingRule, t store.FilingTag) error {
	probe := store.FilingRule{RootID: r.RootID, Inbox: r.Inbox, Matches: r.Matches, FileDate: store.Asked,
		Tags: []store.FilingTag{t}}
	_, err := store.CheckFilingRule(probe)
	return err
}
