package filing

import (
	"errors"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestChangeApply: each field given replaces the rule's, - drops it, one not given stays; file_date and covers take
// only what they can hold, and matches is never dropped; tags are removed (KEY: every value, in any case) and then
// added, never twice; a tag to remove the rule lacks is refused.
func TestChangeApply(t *testing.T) {
	str := func(s string) *string { return &s }
	base := store.FilingRule{Matches: "Acme {date:DD.MM.YYYY}.pdf", RenameTo: "{YYYY} Acme.pdf", MoveTo: "received",
		FileDate: store.FileDateFromName, Policy: "bills",
		Tags: []store.FilingTag{{Key: "type", Value: "Bill"}, {Key: "sender", Value: "Acme"}, {Key: "due", Value: "?"}}}
	show := func(r store.FilingRule) string {
		var ts []string
		for _, t := range r.Tags {
			ts = append(ts, t.String())
		}
		return strings.Join([]string{r.Matches, r.RenameTo, r.MoveTo, r.FileDate, r.Covers, r.Policy,
			strings.Join(ts, ",")}, "|")
	}
	for _, tc := range []struct {
		name string
		c    Change
		want string
		err  error
	}{
		{"nothing given", Change{}, "Acme {date:DD.MM.YYYY}.pdf|{YYYY} Acme.pdf|received|name||bills|type:Bill,sender:Acme,due:?", nil},
		{"fields set and dropped", Change{MoveTo: str("-"), Covers: str("?"), Retention: str("?"), RenameTo: str("x.pdf")},
			"Acme {date:DD.MM.YYYY}.pdf|x.pdf||name|?|?|type:Bill,sender:Acme,due:?", nil},
		{"file_date asked", Change{FileDate: str("?")}, "Acme {date:DD.MM.YYYY}.pdf|{YYYY} Acme.pdf|received|?||bills|type:Bill,sender:Acme,due:?", nil},
		{"tags replaced", Change{Untags: []string{"TYPE:", "due:?"}, Tags: []string{"type:Statement", "Sender:acme",
			"paper", "ref:?"}},
			"Acme {date:DD.MM.YYYY}.pdf|{YYYY} Acme.pdf|received|name||bills|sender:Acme,type:Statement,paper,ref:?", nil},
		{"one value removed", Change{Untags: []string{"sender:ACME"}},
			"Acme {date:DD.MM.YYYY}.pdf|{YYYY} Acme.pdf|received|name||bills|type:Bill,due:?", nil},
		{"matches dropped", Change{Matches: str("-")}, "", ErrChangeValue},
		{"a file_date of its own", Change{FileDate: str("2026-01-01")}, "", ErrChangeValue},
		{"a cover", Change{Covers: str("2026")}, "", ErrChangeValue},
		{"a tag it lacks", Change{Untags: []string{"colour:"}}, "", ErrNoSuchTag},
	} {
		got, err := tc.c.Apply(base)
		if tc.err != nil {
			if !errors.Is(err, tc.err) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, tc.err)
			}
			continue
		}
		if err != nil || show(got) != tc.want {
			t.Errorf("%s:\n got %s, %v\nwant %s", tc.name, show(got), err, tc.want)
		}
	}
	if len(base.Tags) != 3 {
		t.Errorf("Apply changed the rule it was given: %+v", base.Tags)
	}
	if !(Change{}).Empty() || (Change{Untags: []string{"a:"}}).Empty() {
		t.Error("Empty is wrong")
	}
}
