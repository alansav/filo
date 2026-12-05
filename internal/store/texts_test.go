package store

import (
	"slices"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/tags"
)

func TestWhyNotRestorable(t *testing.T) {
	for _, tc := range []struct {
		f    SnapshotFile
		want string
	}{
		{SnapshotFile{Problem: "disk I/O error"}, "cannot be read (disk I/O error)"},
		{SnapshotFile{State: PeekNoMigration, Version: 3}, "schema 3 is too old"},
		{SnapshotFile{State: PeekNewer, Version: 99}, "a newer filo (schema 99)"},
		{SnapshotFile{State: PeekNotFilo}, "not a filo register"},
	} {
		if got := tc.f.WhyNotRestorable(); !strings.Contains(got, tc.want) {
			t.Errorf("%+v: %q, want %q", tc.f, got, tc.want)
		}
	}
}

func TestCurrentText(t *testing.T) {
	for _, tc := range []struct {
		p    RestorePlan
		want string
	}{
		{RestorePlan{CurrentProblem: "locked"}, "locked"},
		{RestorePlan{Current: PeekUpgrade, CurrentVersion: 20}, "schema 20, older than this filo"},
		{RestorePlan{Current: PeekNewer, CurrentVersion: 99}, "made by a newer filo, schema 99"},
		{RestorePlan{Current: PeekNotFilo}, "not a filo register"},
		{RestorePlan{Current: PeekMissing}, ""},
	} {
		if got := tc.p.CurrentText(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.p, got, tc.want)
		}
	}
}

// TestKeyHelpers: the keys of the tags and the definitions, once each; a list key's values with its allowed ones no
// file has; the values that do not fit a key's definition.
func TestKeyHelpers(t *testing.T) {
	count := func(key, value string) TagCount { return TagCount{Tag: tags.Tag{Key: key, Value: value}} }
	defs := []TagKey{{Key: "type", Definition: tags.Definition{Type: tags.TypeList}, Allowed: []string{"bill",
		"Letter"}}, {Key: "due", Definition: tags.Definition{Type: tags.TypeDate}}}
	if got := KeysIn([]TagCount{count("type", "bill"), count("", "draft"), count("type", "memo")}, defs); !slices.Equal(got,
		[]string{"due", "type"}) {
		t.Errorf("KeysIn = %v, want [due type]", got)
	}
	var values []string
	for _, c := range defs[0].ListValues([]TagCount{count("type", "memo"), count("type", "Bill")}) {
		values = append(values, c.Tag.Value)
	}
	if !slices.Equal(values, []string{"Bill", "Letter", "memo"}) {
		t.Errorf("ListValues = %v, want Bill, Letter (allowed, no file) and memo, in folded order", values)
	}
	files := []KeyFile{{Values: []string{"2026-01-01"}}, {Values: []string{"soon"}}, {Values: []string{"2026-02-30"}}}
	if n := defs[1].UnfitCount(files); n != 2 {
		t.Errorf("UnfitCount = %d, want 2 (soon, and 2026-02-30)", n)
	}
}

// TestNeedsAskingAndFileDate: a policy change asks when it puts files past their date, leaves them without a file
// date, or takes their keep_until away; a rule run counts the files it gave a period with no file date to count from.
func TestNeedsAskingAndFileDate(t *testing.T) {
	for _, tc := range []struct {
		p    PolicyPreview
		want bool
	}{
		{PolicyPreview{Files: 3}, false},
		{PolicyPreview{Past: make([]PolicyFile, 1)}, true},
		{PolicyPreview{NoFileDate: make([]PolicyFile, 1)}, true},
		{PolicyPreview{LoseDate: make([]PolicyFile, 1)}, true},
	} {
		if got := tc.p.NeedsAsking(); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.p, got, tc.want)
		}
	}
	dated := func(fileDate, value string) RuleDated {
		var d RuleDated
		d.Policy, d.FileDate, d.PolicyValue = "bills", fileDate, value
		return d
	}
	run := RuleRun{Dated: []RuleDated{dated("", "7y"), dated("2026-01-01", "7y"), dated("", Forever)}}
	if n := run.NeedFileDate(); n != 1 {
		t.Errorf("NeedFileDate = %d, want 1", n)
	}
}
