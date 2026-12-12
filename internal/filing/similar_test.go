package filing

import (
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestSimilar: an offer a rule of its inbox would have filed, once a stretch of its words is a part, says so, with
// the rule amended.
func TestSimilar(t *testing.T) {
	edf := store.FilingRule{RID: "edf", RootID: 1, Inbox: "inbox", Matches: "EDF-Invoice_{date:YYYY-MM-DD}.pdf",
		RenameTo: "{YYYY}-{MM}-{DD} EDF Invoice.pdf", MoveTo: "invoices/{YYYY}", FileDate: store.FileDateFromName,
		Policy: "bills", Tags: []store.FilingTag{{Key: "sender", Value: "EDF"}, {Key: "type", Value: "invoice"}}}
	gas := func(opts ...func(*store.FilingExample)) store.FilingExample {
		opts = append([]func(*store.FilingExample){policy("bills")}, opts...)
		return ex("British-Gas-Invoice_2026-12-15.pdf", "2026-12-15",
			"invoices/2026/2026-12-15 British-Gas Invoice.pdf", opts...)
	}
	with := func(edit func(*store.FilingRule)) store.FilingRule {
		r := edf
		edit(&r)
		return r
	}
	for _, tc := range []struct {
		name  string
		x     store.FilingExample
		rules []store.FilingRule
		want  string // the amended rule; "" for none
	}{
		{"similar: a tag value the file does not have asked", gas(tagged("sender:British Gas", "type:invoice")),
			[]store.FilingRule{edf}, "inbox | {1...}-Invoice_{date:YYYY-MM-DD}.pdf | {YYYY}-{MM}-{DD} {1} Invoice.pdf | " +
				"invoices/{YYYY} | name | - | bills | sender:?,type:invoice"},
		{"the part's text is the tag's value", gas(tagged("sender:British-Gas", "type:invoice")),
			[]store.FilingRule{edf}, "inbox | {1...}-Invoice_{date:YYYY-MM-DD}.pdf | {YYYY}-{MM}-{DD} {1} Invoice.pdf | " +
				"invoices/{YYYY} | name | - | bills | sender:{1},type:invoice"},
		{"filed elsewhere", ex("British-Gas-Invoice_2026-12-15.pdf", "2026-12-15", "gas/x.pdf", policy("bills")),
			[]store.FilingRule{edf}, ""},
		{"another retention", gas(), []store.FilingRule{with(func(r *store.FilingRule) { r.Policy = "other" })}, ""},
		{"the rule's retention asked", gas(),
			[]store.FilingRule{with(func(r *store.FilingRule) { r.Policy, r.Tags = store.Asked, nil })},
			"inbox | {1...}-Invoice_{date:YYYY-MM-DD}.pdf | {YYYY}-{MM}-{DD} {1} Invoice.pdf | invoices/{YYYY} | " +
				"name | - | ? | -"},
		{"a disabled rule", gas(), []store.FilingRule{with(func(r *store.FilingRule) { r.Disabled = true })}, ""},
		{"another inbox", gas(), []store.FilingRule{with(func(r *store.FilingRule) { r.Inbox = "other" })}, ""},
		{"two similar rules", gas(), []store.FilingRule{edf, with(func(r *store.FilingRule) {
			r.RID, r.Matches = "octo", "Octopus-Invoice_{date:YYYY-MM-DD}.pdf"
			r.RenameTo = "{YYYY}-{MM}-{DD} Octopus Invoice.pdf"
		})}, ""},
		{"a part taken: the next number", gas(), []store.FilingRule{with(func(r *store.FilingRule) {
			r.Matches, r.RenameTo, r.Tags = "EDF-Invoice_{date:YYYY-MM-DD}_{1}.pdf", "", nil
		})}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			os := Offers([]store.FilingExample{tc.x}, tc.rules, nil)
			if len(os) != 1 {
				t.Fatalf("offers = %d, want 1", len(os))
			}
			got := ""
			if s := os[0].Similar; s != nil {
				got = show(Offer{Rule: s.Amended})
			}
			if got != tc.want {
				t.Errorf("similar = %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestAmendNamed: the part takes the name the person gives it.
func TestAmendNamed(t *testing.T) {
	rule := store.FilingRule{RootID: 1, Inbox: "inbox", Matches: "EDF Bill {date:DD.MM.YYYY}.pdf",
		RenameTo: "EDF {YYYY}.pdf", FileDate: store.FileDateFromName}
	o := Offer{Rule: store.FilingRule{RootID: 1, Inbox: "inbox", Matches: "Octopus Bill {date:DD.MM.YYYY}.pdf"},
		Examples: []store.FilingExample{ex("Octopus Bill 03.10.2026.pdf", "2026-10-03", "inbox/Octopus 2026.pdf")}}
	got, ok := Amend(rule, o, "issuer")
	if !ok || got.Matches != "{issuer} Bill {date:DD.MM.YYYY}.pdf" || got.RenameTo != "{issuer} {YYYY}.pdf" {
		t.Errorf("Amend = %+v, %v", got, ok)
	}
}
