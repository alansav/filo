package filing

import (
	"strings"
	"testing"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/store"
)

func walkRule() store.FilingRule {
	return store.FilingRule{RootID: 1, Inbox: "inbox", Matches: "ABC British Gas Invoice {date:YYYYMMDD}.pdf",
		RenameTo: "{YYYY}-{MM}-{DD} ABC British Gas Invoice.pdf", MoveTo: "bills/British Gas",
		FileDate: store.FileDateFromName, Policy: "bills",
		Tags: []store.FilingTag{{Key: "sender", Value: "British Gas"}, {Key: "type", Value: "invoice"}, {Key: "who", Value: store.Asked}}}
}

// TestMarkParts: the parts marked on matches are followed into the other fields wherever their text is whole words.
func TestMarkParts(t *testing.T) {
	got, err := MarkParts(walkRule(), []filetemplate.Pick{{From: 1, To: 2, Name: "issuer"}, {From: 3, To: 3, Name: "type"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "inbox | ABC {issuer...} {type} {date:YYYYMMDD}.pdf | {YYYY}-{MM}-{DD} ABC {issuer} {type}.pdf | " +
		"bills/{issuer} | name | - | bills | sender:{issuer},type:{type},who:?"
	if s := show(Offer{Rule: got}); s != want {
		t.Errorf("MarkParts = %q\nwant %q", s, want)
	}
	if _, err := store.CheckFilingRule(got); err != nil {
		t.Errorf("the rule marked is refused: %v", err)
	}
	if _, err := MarkParts(walkRule(), []filetemplate.Pick{{From: 0, To: 0, Name: "date"}}); err == nil {
		t.Error("a part named date was taken")
	}
	if n := DefaultPartName("Scan {1} {3}.pdf", []string{"2"}); n != "4" {
		t.Errorf("DefaultPartName = %q, want 4", n)
	}
}

// TestSetField: each field as the walk takes it, checked as far as the field alone tells.
func TestSetField(t *testing.T) {
	r := walkRule()
	for _, tc := range []struct {
		field, value, want string // want "" for refused
	}{
		{store.QuestionRenameTo, "{YYYY} x.pdf", "{YYYY} x.pdf"},
		{store.QuestionRenameTo, "?", "?"},
		{store.QuestionRenameTo, "-", ""},
		{store.QuestionRenameTo, "{other}.pdf", ""},
		{store.QuestionMoveTo, "received/{YYYY}/", "received/{YYYY}"},
		{store.QuestionMoveTo, "../x", ""},
		{store.QuestionFileDate, "name", "name"},
		{store.QuestionFileDate, "2026-01-01", ""},
		{store.QuestionCovers, "?", "?"},
		{store.QuestionCovers, "2026", ""},
		{store.QuestionRetention, "statements", "statements"},
		{store.QuestionRetention, "Not a policy", ""},
	} {
		got, err := SetField(r, tc.field, tc.value)
		switch {
		case tc.want == "" && tc.value != "-":
			if err == nil {
				t.Errorf("SetField(%s, %q) = %q, want refused", tc.field, tc.value, Field(got, tc.field))
			}
		case err != nil || Field(got, tc.field) != tc.want:
			t.Errorf("SetField(%s, %q) = %q, %v; want %q", tc.field, tc.value, Field(got, tc.field), err, tc.want)
		}
	}
	undated := r
	undated.Matches, undated.RenameTo, undated.FileDate = "a.pdf", "", ""
	if _, err := SetField(undated, store.QuestionFileDate, "name"); err == nil {
		t.Error("file_date from a name with no date was taken")
	}
}

// TestSetAndAddTag: a tag's value changed, asked or dropped; a tag added, its value a template.
func TestSetAndAddTag(t *testing.T) {
	r, err := MarkParts(walkRule(), []filetemplate.Pick{{From: 1, To: 2, Name: "issuer"}})
	if err != nil {
		t.Fatal(err)
	}
	tagsOf := func(r store.FilingRule) string {
		var out []string
		for _, t := range r.Tags {
			out = append(out, t.String())
		}
		return strings.Join(out, ",")
	}
	steps := []struct {
		do   func(store.FilingRule) (store.FilingRule, error)
		want string // "" for refused
	}{
		{func(r store.FilingRule) (store.FilingRule, error) { return SetTag(r, 1, "?") }, "sender:{issuer},type:?,who:?"},
		{func(r store.FilingRule) (store.FilingRule, error) { return SetTag(r, 0, "-") }, "type:?,who:?"},
		{func(r store.FilingRule) (store.FilingRule, error) { return SetTag(r, 0, "{nope}") }, ""},
		{func(r store.FilingRule) (store.FilingRule, error) { return AddTag(r, "year:{YYYY}") }, "type:?,who:?,year:{YYYY}"},
		{func(r store.FilingRule) (store.FilingRule, error) { return AddTag(r, "from:{issuer}") },
			"type:?,who:?,year:{YYYY},from:{issuer}"},
		{func(r store.FilingRule) (store.FilingRule, error) { return AddTag(r, "x:{nope}") }, ""},
		{func(r store.FilingRule) (store.FilingRule, error) { return AddTag(r, "a;b") }, ""},
	}
	for i, s := range steps {
		got, err := s.do(r)
		if s.want == "" {
			if err == nil {
				t.Errorf("step %d = %q, want refused", i, tagsOf(got))
			}
			continue
		}
		if err != nil || tagsOf(got) != s.want {
			t.Errorf("step %d = %q, %v; want %q", i, tagsOf(got), err, s.want)
			continue
		}
		r = got
	}
}
