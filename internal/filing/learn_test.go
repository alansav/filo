package filing

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/store"
)

// ex is an example in inbox/ of root 1, filed as dir/name, with the file_date date; options set the rest.
func ex(name, date, filed string, opts ...func(*store.FilingExample)) store.FilingExample {
	x := store.FilingExample{RootID: 1, RootPath: "/r", Inbox: "inbox", Name: name, FileDate: date,
		FiledDir: filepath.Dir(filed), FiledName: filepath.Base(filed), Current: filed}
	if x.FiledDir == "." {
		x.FiledDir = ""
	}
	for _, o := range opts {
		o(&x)
	}
	return x
}

func policy(p string) func(*store.FilingExample) {
	return func(x *store.FilingExample) { x.Policy = p }
}
func own(x *store.FilingExample)     { x.OwnRetention = true }
func covered(x *store.FilingExample) { x.Covered = true }
func gone(x *store.FilingExample)    { x.Current = "" }
func tagged(ts ...string) func(*store.FilingExample) {
	return func(x *store.FilingExample) {
		for _, t := range ts {
			k, v, ok := strings.Cut(t, ":")
			if !ok {
				k, v = "", t
			}
			x.Tags = append(x.Tags, store.FilingTag{Key: k, Value: v})
		}
	}
}

// show is an offer in one line: each field, - for one not set.
func show(o Offer) string {
	r := o.Rule
	f := func(v string) string {
		if v == "" {
			return "-"
		}
		return v
	}
	var ts []string
	for _, t := range r.Tags {
		ts = append(ts, t.String())
	}
	return strings.Join([]string{r.Inbox, r.Matches, f(r.RenameTo), f(r.MoveTo), f(r.FileDate), f(r.Covers),
		f(r.Policy), f(strings.Join(ts, ","))}, " | ")
}

// TestOffers: the offers learned from examples (docs/design/file-rules.md, "Learning").
func TestOffers(t *testing.T) {
	bill := "inbox | Acme Energy Bill {date:D.M.YYYY}.pdf | {YYYY}-{MM}-{DD} Acme Energy Bill.pdf | " +
		"received/{YYYY}/{MM} | name | - | bills | sender:Acme Energy,type:bill"
	for _, tc := range []struct {
		name     string
		xs       []store.FilingExample
		rules    []store.FilingRule
		declined map[Inbox][]string
		want     []string
	}{
		{name: "one dated example", xs: []store.FilingExample{
			ex("Acme Energy Bill 03.10.2026.pdf", "2026-10-03", "received/2026/10/2026-10-03 Acme Energy Bill.pdf",
				policy("bills"), tagged("sender:Acme Energy", "type:bill"))},
			want: []string{bill}},
		{name: "two of one shape agree, the tag spelled as the latest", xs: []store.FilingExample{
			ex("Acme Energy Bill 03.10.2026.pdf", "2026-10-03", "received/2026/10/2026-10-03 Acme Energy Bill.pdf",
				policy("bills"), tagged("sender:acme energy", "type:bill")),
			ex("acme energy bill 5.11.2026.pdf", "2026-11-05", "received/2026/11/2026-11-05 Acme Energy Bill.pdf",
				policy("bills"), tagged("sender:Acme Energy", "type:bill", "extra"))},
			want: []string{strings.Replace(bill, "Acme Energy Bill {date", "acme energy bill {date", 1)}},
		{name: "an undated name filed once is not offered",
			xs: []store.FilingExample{ex("a.pdf", "", "b.pdf")}},
		{name: "an undated name filed twice", xs: []store.FilingExample{
			ex("statement.pdf", "", "statements/acme/Acme statement.pdf", policy("statements"),
				tagged("issuer:Acme Energy", "type:statement")),
			ex("Statement.pdf", "", "statements/acme/Acme statement.pdf", policy("statements"),
				tagged("issuer:Acme Energy", "type:statement"))},
			want: []string{"inbox | Statement.pdf | Acme statement.pdf | statements/acme | - | - | statements | " +
				"issuer:Acme Energy,type:statement"}},
		{name: "examples that disagree: asked", xs: []store.FilingExample{
			ex("Scan 01.02.2026.pdf", "2026-02-01", "work/Scan 01.02.2026.pdf", policy("a"), covered,
				tagged("sender:X", "type:scan", "only:one")),
			ex("Scan 03.04.2026.pdf", "2026-04-03", "home/Scan 03.04.2026.pdf", own, covered,
				tagged("sender:Y", "type:scan"))},
			want: []string{"inbox | Scan {date:D.M.YYYY}.pdf | - | ? | name | ? | ? | sender:?,type:scan"}},
		{name: "a policy on one only", xs: []store.FilingExample{
			ex("s.pdf", "", "x/s.pdf", policy("a")), ex("s.pdf", "", "x/s.pdf")},
			want: []string{"inbox | s.pdf | - | x | - | - | ? | -"}},
		{name: "day and month the same: both formats kept, two digits and year first offered", xs: []store.FilingExample{
			ex("Bill 05.05.2026.pdf", "2026-05-05", "r/2026-05-05.pdf")},
			want: []string{"inbox | Bill {date:D.M.YYYY|M.D.YYYY}.pdf | {YYYY}-{MM}-{DD}.pdf | r | name | - | - | -"}},
		{name: "a second example settles the format and the fields", xs: []store.FilingExample{
			ex("Bill 05.05.2026.pdf", "2026-05-05", "r/05/2026-05-05.pdf"),
			ex("Bill 3.10.2026.pdf", "2026-10-03", "r/10/2026-10-03.pdf")},
			want: []string{"inbox | Bill {date:D.M.YYYY}.pdf | {YYYY}-{MM}-{DD}.pdf | r/{MM} | name | - | - | -"}},
		{name: "formats that differ make two groups", xs: []store.FilingExample{
			ex("Bill 03.10.2026.pdf", "2026-10-03", "r/a.pdf"), ex("Bill 2026.10.03.pdf", "2026-10-03", "r/b.pdf")},
			want: []string{"inbox | Bill {date:D.M.YYYY}.pdf | a.pdf | r | name | - | - | -",
				"inbox | Bill {date:YYYY.M.D}.pdf | b.pdf | r | name | - | - | -"}},
		{name: "six or eight digits, and a month's name", xs: []store.FilingExample{
			ex("IMG_20261003.jpg", "2026-10-03", "photos/2026/IMG_20261003.jpg"),
			ex("3 Oct 2026 receipt.pdf", "2026-10-03", "receipts/October 2026/receipt.pdf"),
			ex("x 261003.txt", "2026-10-03", "t/x.txt")},
			want: []string{"inbox | IMG_{date:YYYYMMDD}.jpg | - | photos/{YYYY} | name | - | - | -",
				"inbox | {date:D Mon YYYY} receipt.pdf | receipt.pdf | receipts/{Month} {YYYY} | name | - | - | -",
				"inbox | x {date:YYMMDD}.txt | x.txt | t | name | - | - | -"}},
		{name: "the date twice in the name: no date", xs: []store.FilingExample{
			ex("2026-10-03 Bill 03.10.2026.pdf", "2026-10-03", "r/b.pdf")}},
		{name: "a name dated by hand: file_date asked, the date written as fields", xs: []store.FilingExample{
			ex("statement.pdf", "2026-10-01", "st/2026-10-01 statement.pdf"),
			ex("statement.pdf", "2026-11-01", "st/2026-11-01 statement.pdf")},
			want: []string{"inbox | statement.pdf | {YYYY}-{MM}-{DD} statement.pdf | st | ? | - | - | -"}},
		{name: "a rule of the inbox or a declined offer matches", xs: []store.FilingExample{
			ex("Bill 03.10.2026.pdf", "2026-10-03", "r/a.pdf"), ex("Scan 03.10.2026.pdf", "2026-10-03", "r/a.pdf"),
			ex("Other 03.10.2026.pdf", "2026-10-03", "r/a.pdf")},
			rules: []store.FilingRule{{RootID: 1, Inbox: "inbox", Matches: "bill {date:DD.MM.YYYY}.pdf", Disabled: true},
				{RootID: 1, Inbox: "elsewhere", Matches: "Other {date:D.M.YYYY}.pdf"}},
			declined: map[Inbox][]string{{1, "inbox"}: {"SCAN {date:DD.MM.YYYY}.PDF"}},
			want:     []string{"inbox | Other {date:D.M.YYYY}.pdf | a.pdf | r | name | - | - | -"}},
		{name: "moved to the root: asked", xs: []store.FilingExample{ex("B 03.10.2026.pdf", "2026-10-03", "B.pdf")},
			want: []string{"inbox | B {date:D.M.YYYY}.pdf | B.pdf | ? | name | - | - | -"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, o := range Offers(tc.xs, tc.rules, tc.declined) {
				got = append(got, show(o))
			}
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("offers:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// TestOfferOpen: an offer opens its most recent example still there.
func TestOfferOpen(t *testing.T) {
	o := Offer{Examples: []store.FilingExample{ex("a.pdf", "", "x/a.pdf"), ex("a.pdf", "", "y/a.pdf", gone)}}
	if got, want := o.Open(), filepath.Join("/r", "x", "a.pdf"); got != want {
		t.Errorf("Open = %q, want %q", got, want)
	}
	if got := (Offer{Examples: []store.FilingExample{ex("a.pdf", "", "y/a.pdf", gone)}}).Open(); got != "" {
		t.Errorf("Open with every example gone = %q", got)
	}
}

// TestCommonTagsQuoted: a tag value learned is a template, so a { in it is written {{.
func TestCommonTagsQuoted(t *testing.T) {
	xs := []store.FilingExample{ex("a.pdf", "", "b.pdf", tagged("note:{x}")), ex("a.pdf", "", "b.pdf", tagged("note:{x}"))}
	got := commonTags(xs)
	if len(got) != 1 || got[0].Value != "{{x}" {
		t.Errorf("commonTags = %v, want note:{{x}", got)
	}
}
