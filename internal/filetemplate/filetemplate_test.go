package filetemplate

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
)

func day(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func TestParseShape(t *testing.T) {
	tests := []struct {
		in, stored, shown string
		parts             []string
		hasDate           bool
	}{
		{"a.pdf", "a.pdf", "a.pdf", nil, false},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Energy Bill {date:DD.MM.YYYY}.pdf",
			"Acme Energy Bill {date}.pdf", nil, true},
		{"Scan {2} {1}.pdf", "Scan {2} {1}.pdf", "Scan {2} {1}.pdf", []string{"2", "1"}, false},
		{"{issuer...}-Invoice_{date:YYYY-MM-DD}.pdf", "{issuer...}-Invoice_{date:YYYY-MM-DD}.pdf",
			"{issuer...}-Invoice_{date}.pdf", []string{"issuer"}, true},
		{"{a...} b {c...}", "{a...} b {c...}", "{a...} b {c...}", []string{"a", "c"}, false},
		{"{0}{{x}}{_x}", "{0}{{x}}{_x}", "{0}{{x}}{_x}", []string{"0", "_x"}, false},
		{"{{draft}} {1}", "{{draft}} {1}", "{{draft}} {1}", []string{"1"}, false},
		{"x {date:DD.MM.YYYY|MM.DD.YYYY}", "x {date:DD.MM.YYYY|MM.DD.YYYY}", "x {date}", nil, true},
		{"{date:D Month YYYY}", "{date:D Month YYYY}", "{date}", nil, true},
		{"{date:YYYYMMDD}_{1}", "{date:YYYYMMDD}_{1}", "{date}_{1}", []string{"1"}, true},
		{"{1}", "{1}", "{1}", []string{"1"}, false},
	}
	for _, tt := range tests {
		s, err := ParseShape(tt.in)
		if err != nil {
			t.Errorf("ParseShape(%q): %v", tt.in, err)
			continue
		}
		if s.String() != tt.stored || s.Show() != tt.shown || s.HasDate() != tt.hasDate ||
			!slices.Equal(s.Parts(), tt.parts) {
			t.Errorf("ParseShape(%q) = %q, %q, %v, %v", tt.in, s.String(), s.Show(), s.Parts(), s.HasDate())
		}
	}
}

func TestParseShapeRefuses(t *testing.T) {
	for _, in := range []string{
		"",
		"a\x00b",
		"\xff",
		"a/b",
		"a {",
		"{date}.pdf",
		"{a b}",
		"{x.}",
		"{Date}",
		"{yyyy}",
		"{...}",
		"{a......}",
		"{a...} {b...}",
		"{a...}-{b}x{c...}_{d...}",
		"{a} {a...}",
		"{abcdefghijklmnopqrstuvwxyzabcdefg}",
		"{YYYY}",
		"{1}{2}",
		"{1}{date:DD.MM.YYYY}",
		"{1} {1}",
		"{date:DD.MM.YYYY} {date:DD.MM.YYYY}",
		"{date:}",
		"{date:DD.MM}",
		"{date:DD.MM.YYYY.YY}",
		"{date:DDMYYYY}",
		"{date:YYYYMD}",
		"{date:DMMYYYY}",
		"{date:DD.MM.YYYY|DD.MM.YYYY}",
		"{date:DD/MM/YYYY}",
		"{date:DD.MM.YYYYx}",
		"{date:DD.MM.YYYY|}",
		string(make([]byte, 256)),
	} {
		if _, err := ParseShape(in); !errors.Is(err, ErrTemplate) {
			t.Errorf("ParseShape(%q) = %v, want ErrTemplate", in, err)
		}
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		shape, name string
		date        time.Time // zero: no date
		parts       map[string]string
		err         error
	}{
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Energy Bill 03.10.2026.pdf", day(2026, 10, 3), nil, nil},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "ACME energy bill 03.10.2026.PDF", day(2026, 10, 3), nil, nil},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Energy Bill 3.10.2026.pdf", time.Time{}, nil, ErrNoMatch},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Gas Bill 03.10.2026.pdf", time.Time{}, nil, ErrNoMatch},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Energy Bill 31.02.2026.pdf", time.Time{}, nil, ErrDate},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Energy Bill 03.13.2026.pdf", time.Time{}, nil, ErrDate},
		{"Acme Energy Bill {date:DD.MM.YYYY}.pdf", "Acme Energy Bill 00.10.2026.pdf", time.Time{}, nil, ErrDate},
		{"a.pdf", "A.PDF", time.Time{}, map[string]string{}, nil},
		{"a.pdf", "a.pdf.pdf", time.Time{}, nil, ErrNoMatch},
		{"a.pdf", "a\xff.pdf", time.Time{}, nil, ErrNoMatch},
		{"Scan {1}.pdf", "Scan 0042.pdf", time.Time{}, map[string]string{"1": "0042"}, nil},
		{"Scan {1}.pdf", "Scan .pdf", time.Time{}, nil, ErrNoMatch},
		{"Scan {1}.pdf", "scan a.b.pdf", time.Time{}, nil, ErrNoMatch},
		{"Scan {1...}.pdf", "scan a.b.pdf", time.Time{}, map[string]string{"1": "a.b"}, nil},
		{"Scan {1}.pdf", "scan AbC12.pdf", time.Time{}, map[string]string{"1": "AbC12"}, nil},
		{"{1} {2}.pdf", "a b.pdf", time.Time{}, map[string]string{"1": "a", "2": "b"}, nil},
		{"{1} {2}.pdf", "a b c.pdf", time.Time{}, nil, ErrNoMatch},
		{"ABC {issuer...} {type} {date:YYYYMMDD}.pdf", "ABC EDF Energy Bill 20261215.pdf", day(2026, 12, 15),
			map[string]string{"issuer": "EDF Energy", "type": "Bill"}, nil},
		{"{issuer...}-Invoice_{date:YYYY-MM-DD}.pdf", "British-Gas-Invoice_2026-12-15.pdf", day(2026, 12, 15),
			map[string]string{"issuer": "British-Gas"}, nil},
		{"{a...} b {c...}.pdf", "x b y.pdf", time.Time{}, map[string]string{"a": "x", "c": "y"}, nil},
		{"{a...} b {c...}.pdf", "x b y b z.pdf", time.Time{}, nil, ErrSplit},
		{"{2} - {1}", "Bank - Statement", time.Time{}, map[string]string{"2": "Bank", "1": "Statement"}, nil},
		// Ambiguous formats: read only while the readings that make a date agree.
		{"x {date:DD.MM.YYYY|MM.DD.YYYY}", "x 05.05.2026", day(2026, 5, 5), nil, nil},
		{"x {date:DD.MM.YYYY|MM.DD.YYYY}", "x 13.04.2026", day(2026, 4, 13), nil, nil},
		{"x {date:DD.MM.YYYY|MM.DD.YYYY}", "x 04.13.2026", day(2026, 4, 13), nil, nil},
		{"x {date:DD.MM.YYYY|MM.DD.YYYY}", "x 03.04.2026", time.Time{}, nil, ErrDateReadings},
		{"x {date:DD.MM.YYYY|MM.DD.YYYY}", "x 13.13.2026", time.Time{}, nil, ErrDate},
		// Other formats.
		{"{date:YY-MM-DD} note", "26-10-03 note", day(2026, 10, 3), nil, nil},
		{"{date:D.M.YYYY}", "3.10.2026", day(2026, 10, 3), nil, nil},
		{"{date:D.M.YYYY}", "03.1.2026", day(2026, 1, 3), nil, nil},
		{"{date:D.M.YYYY}", "003.1.2026", time.Time{}, nil, ErrNoMatch},
		{"{date:D Month YYYY}.pdf", "3 october 2026.pdf", day(2026, 10, 3), nil, nil},
		{"{date:D Month YYYY}.pdf", "3 Oct 2026.pdf", time.Time{}, nil, ErrNoMatch},
		{"{date:DD Mon YYYY}.pdf", "03 OCT 2026.pdf", day(2026, 10, 3), nil, nil},
		{"{date:DD Mon YYYY}.pdf", "03 Okt 2026.pdf", time.Time{}, nil, ErrNoMatch},
		{"{date:YYYYMMDD}_{1}.jpg", "20261003_120501.jpg", day(2026, 10, 3), map[string]string{"1": "120501"}, nil},
		{"{date:YYYY-MM-DD} {1}", "2024-02-29 a", day(2024, 2, 29), map[string]string{"1": "a"}, nil},
		{"{date:YYYY-MM-DD} {1}", "2026-02-29 a", time.Time{}, nil, ErrDate},
		// A day of one or two digits before literal digits: one way only.
		{"{1}x{date:D.M.YYYY}", "ax3.10.2026", day(2026, 10, 3), map[string]string{"1": "a"}, nil},
		{"{date:YYYY.M.D}1", "2026.10.31", day(2026, 10, 3), nil, nil},
		{"{date:YYYY.M.D}1", "2026.10.311", day(2026, 10, 31), nil, nil},
		{"{date:YYYY.M.D}", "2026.10.31", day(2026, 10, 31), nil, nil},
	}
	for _, tt := range tests {
		s, err := ParseShape(tt.shape)
		if err != nil {
			t.Fatalf("ParseShape(%q): %v", tt.shape, err)
		}
		v, err := s.Match(tt.name)
		if tt.err != nil {
			if !errors.Is(err, tt.err) {
				t.Errorf("%q.Match(%q) = %v, want %v", tt.shape, tt.name, err, tt.err)
			}
			continue
		}
		parts := tt.parts
		if parts == nil {
			parts = map[string]string{}
		}
		if err != nil || v.HasDate != !tt.date.IsZero() || !v.Date.Equal(tt.date) || !maps.Equal(v.Parts, parts) {
			t.Errorf("%q.Match(%q) = %+v, %v; want %v %v", tt.shape, tt.name, v, err, tt.date, parts)
		}
	}
}

func TestMatchManyParts(t *testing.T) {
	// The ways are counted once per item and position: a name of many letters against many parts ends quickly.
	s, err := ParseShape("{1...}a{2...}a{3...}a{4...}a{5...}b")
	if err != nil {
		t.Fatal(err)
	}
	name := make([]byte, 250)
	for i := range name {
		name[i] = 'a'
	}
	if _, err := s.Match(string(name)); !errors.Is(err, ErrNoMatch) {
		t.Errorf("Match = %v, want ErrNoMatch", err)
	}
}

func TestQuote(t *testing.T) {
	for _, name := range []string{"a.pdf", "report {draft}.pdf", "{{x}}", "}{"} {
		s, err := ParseShape(Quote(name))
		if err != nil {
			t.Errorf("ParseShape(Quote(%q)): %v", name, err)
			continue
		}
		if _, err := s.Match(name); err != nil || s.Show() != Quote(name) {
			t.Errorf("Quote(%q): %q matches it: %v", name, s.Show(), err)
		}
	}
}

func TestFill(t *testing.T) {
	shape, err := ParseShape("{2} Bill {date:DD.MM.YYYY} {1}.pdf")
	if err != nil {
		t.Fatal(err)
	}
	v := Values{Date: day(2026, 3, 7), HasDate: true, Parts: map[string]string{"1": "final", "2": "Acme"}}
	tests := []struct {
		tpl  string
		dir  bool
		want string
		err  error
	}{
		{"{YYYY}-{MM}-{DD} {2} Bill.pdf", false, "2026-03-07 Acme Bill.pdf", nil},
		{"{D} {Mon} {YY} {M} {Month} {1}.pdf", false, "7 Mar 26 3 March final.pdf", nil},
		{"{{x} {2}.pdf", false, "{x} Acme.pdf", nil},
		{"received/{YYYY}/{MM}/", true, "received/2026/03", nil},
		{"received/{YYYY}/{MM}", true, "received/2026/03", nil},
		{"{2}/{1}", true, "Acme/final", nil},
		{"bills", true, "bills", nil},
	}
	for _, tt := range tests {
		parse := ParseName
		if tt.dir {
			parse = ParseDir
		}
		tpl, err := parse(tt.tpl, shape)
		if err != nil {
			t.Errorf("parse %q: %v", tt.tpl, err)
			continue
		}
		got, err := tpl.Fill(v)
		if err != nil || got != tt.want {
			t.Errorf("%q.Fill = %q, %v; want %q", tt.tpl, got, err, tt.want)
		}
	}
}

func TestFillRefuses(t *testing.T) {
	shape, err := ParseShape("{1} x {2}")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		tpl   string
		dir   bool
		parts map[string]string
		date  bool
		err   error
	}{
		{"{YYYY} {1}", false, map[string]string{"1": "a", "2": "b"}, false, ErrNoDate},
		{"{1}{2}", false, map[string]string{"1": ".", "2": "."}, false, ErrResult},
		{"{1}", false, map[string]string{"1": "."}, false, ErrResult},
		{"a/{1}", true, map[string]string{"1": ".."}, false, ErrResult},
		{"{1}", true, map[string]string{"1": "."}, false, ErrResult},
		{"{1}", false, map[string]string{"2": "b"}, false, ErrResult},
	}
	for _, tt := range tests {
		parse := ParseName
		if tt.dir {
			parse = ParseDir
		}
		tpl, err := parse(tt.tpl, shape)
		if err != nil {
			t.Errorf("parse %q: %v", tt.tpl, err)
			continue
		}
		if _, err := tpl.Fill(Values{HasDate: tt.date, Parts: tt.parts}); !errors.Is(err, tt.err) {
			t.Errorf("%q.Fill(%v) = %v, want %v", tt.tpl, tt.parts, err, tt.err)
		}
	}
}

func TestParseOutputRefuses(t *testing.T) {
	shape, err := ParseShape("Bill {1}.pdf")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"", "a/b", "{2}.pdf", "{1...}.pdf", "{date}.pdf", "{yyyy}", "{x}", "a {", ".", "..", "a\x00"}
	dirs := []string{"", "/abs", "a//b", "a/../b", "..", "./a", "{2}", "a/{x}", "//"}
	for _, in := range names {
		if _, err := ParseName(in, shape); !errors.Is(err, ErrTemplate) {
			t.Errorf("ParseName(%q) = %v, want ErrTemplate", in, err)
		}
	}
	for _, in := range dirs {
		if _, err := ParseDir(in, shape); !errors.Is(err, ErrTemplate) {
			t.Errorf("ParseDir(%q) = %v, want ErrTemplate", in, err)
		}
	}
}

func TestUsesDate(t *testing.T) {
	shape, _ := ParseShape("Bill {1}.pdf")
	for _, tt := range []struct {
		tpl  string
		want bool
	}{{"{1}.pdf", false}, {"{YYYY} {1}.pdf", true}, {"YYYY.pdf", false}} {
		tpl, err := ParseName(tt.tpl, shape)
		if err != nil || tpl.UsesDate() != tt.want || tpl.String() != tt.tpl {
			t.Errorf("ParseName(%q) = %q, UsesDate %v, %v", tt.tpl, tpl.String(), tpl.UsesDate(), err)
		}
	}
}

func TestParseValue(t *testing.T) {
	shape, _ := ParseShape("{issuer...}-Invoice_{date:YYYY-MM-DD}.pdf")
	v := Values{HasDate: true, Date: day(2026, 12, 15), Parts: map[string]string{"issuer": "British-Gas"}}
	for _, tt := range []struct{ tpl, want string }{
		{"{issuer}", "British-Gas"}, {"{YYYY}", "2026"}, {"a/b {{x}", "a/b {x}"}, {"..", ".."},
	} {
		tpl, err := ParseValue(tt.tpl, shape)
		if err != nil {
			t.Errorf("ParseValue(%q): %v", tt.tpl, err)
			continue
		}
		if got, err := tpl.Fill(v); err != nil || got != tt.want {
			t.Errorf("%q.Fill = %q, %v; want %q", tt.tpl, got, err, tt.want)
		}
	}
	for _, in := range []string{"{issuer...}", "{other}", "{x", ""} {
		if _, err := ParseValue(in, shape); !errors.Is(err, ErrTemplate) {
			t.Errorf("ParseValue(%q) = %v, want ErrTemplate", in, err)
		}
	}
}

// FuzzMatch checks that any shape and name are read without a panic, and that a name read is a date read by the
// shape's own fields.
func FuzzMatch(f *testing.F) {
	f.Add("Acme {date:DD.MM.YYYY|MM.DD.YYYY} {1}.pdf", "Acme 03.04.2026 x.pdf")
	f.Add("{date:D Month YY}_{1}", "3 may 26_a")
	f.Add("{1} {2}", "a b c")
	f.Fuzz(func(t *testing.T, shape, name string) {
		s, err := ParseShape(shape)
		if err != nil {
			return
		}
		if s.Show() == "" || s.String() == "" {
			t.Fatalf("%q shows as nothing", shape)
		}
		again, err := ParseShape(s.String())
		if err != nil || again.String() != s.String() {
			t.Fatalf("%q stored as %q reads back as %q, %v", shape, s.String(), again.String(), err)
		}
		v, err := s.Match(name)
		if err == nil && v.HasDate != s.HasDate() {
			t.Fatalf("%q.Match(%q): HasDate %v", shape, name, v.HasDate)
		}
	})
}

func TestFixedStart(t *testing.T) {
	sh, err := ParseShape("{issuer} bill {date:DD.MM.YYYY}.pdf")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ dir, start, moved, with string }{
		{"Bills", "Bills", "Archive/Bills", "Archive/Bills"},
		{"Bills/{YYYY}", "Bills", "Archive/Bills", "Archive/Bills/{YYYY}"},
		{"Bills/Energy/{YYYY}/{MM}", "Bills/Energy", "Old", "Old/{YYYY}/{MM}"},
		{"Bills/x{YYYY}", "Bills", "A", "A/x{YYYY}"},
		{"{issuer}/{YYYY}", "", "A", ""},
		{"Bills{YYYY}", "", "A", ""},
		{"a{{b/{YYYY}", "a{b", "c{d", "c{{d/{YYYY}"},
	}
	for _, tc := range tests {
		tm, err := ParseDir(tc.dir, sh)
		if err != nil {
			t.Fatalf("ParseDir(%q): %v", tc.dir, err)
		}
		if got := tm.FixedStart(); got != tc.start {
			t.Errorf("FixedStart(%q) = %q, want %q", tc.dir, got, tc.start)
		}
		got, ok := tm.WithStart(tc.moved)
		if ok != (tc.with != "") || got != tc.with {
			t.Errorf("WithStart(%q, %q) = %q, %v, want %q", tc.dir, tc.moved, got, ok, tc.with)
		}
	}
	tm, _ := ParseDir("Bills", sh)
	for _, bad := range []string{"", "/a", "a/", "a//b", "a/../b", "."} {
		if got, ok := tm.WithStart(bad); ok {
			t.Errorf("WithStart(%q) = %q, want refused", bad, got)
		}
	}
}
