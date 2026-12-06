package covers

import (
	"strings"
	"testing"
)

// TestParse is scenario A1 (docs/design/covers.md): each spelling, its two dates and its shortest spelling, and the
// refusals with why.
func TestParse(t *testing.T) {
	tests := []struct {
		typed, from, to, shown string
		refused                string // a part of the refusal; "" = read
	}{
		{"2026-10-03", "2026-10-03", "2026-10-03", "2026-10-03", ""},
		{"2026-10", "2026-10-01", "2026-10-31", "2026-10", ""},
		{"2024-02", "2024-02-01", "2024-02-29", "2024-02", ""},
		{"2026", "2026-01-01", "2026-12-31", "2026", ""},
		{"2026-04-06..2027-04-05", "2026-04-06", "2027-04-05", "2026-04-06..2027-04-05", ""},
		{"2026-10-01..2026-12-31", "2026-10-01", "2026-12-31", "2026-10..2026-12", ""},
		{"2026-01-01..2026-12-31", "2026-01-01", "2026-12-31", "2026", ""},
		{"2026-10-01..2026-10-31", "2026-10-01", "2026-10-31", "2026-10", ""},
		{"2026..2027", "2026-01-01", "2027-12-31", "2026..2027", ""},
		{"2026-10..2026-12-06", "2026-10-01", "2026-12-06", "2026-10-01..2026-12-06", ""},
		{"2026..2026-03", "2026-01-01", "2026-03-31", "2026-01..2026-03", ""},
		{"2026-12-06..", "2026-12-06", OpenEnd, "2026-12-06..", ""},
		{"..2026-12-06", OpenStart, "2026-12-06", "..2026-12-06", ""},
		{"2026..", "2026-01-01", OpenEnd, "2026..", ""},
		{"..2026-03", OpenStart, "2026-03-31", "..2026-03", ""},
		{" 2026-10 ", "2026-10-01", "2026-10-31", "2026-10", ""},
		{"2026-10-03..2026-10-03", "2026-10-03", "2026-10-03", "2026-10-03", ""},
		{"", "", "", "", ""},
		{"..", "", "", "", "give a start, an end or both"},
		{"2026-12-31..2026-01-01", "", "", "", "ends before it starts"},
		{"2026-02-30", "", "", "", "not a cover"},
		{"2026-13", "", "", "", "not a cover"},
		{"2026-10-01-2026-10-31", "", "", "", "joined by .."},
		{"10/2026", "", "", "", "not a cover"},
		{"Oct-26", "", "", "", "not a cover"},
		{"2026-1", "", "", "", "not a cover"},
		{"2026..2027..2028", "", "", "", "not a cover"},
		{"0999", "", "", "", "not a cover"},
		{"9999", "", "", "", "not a cover"},
		{"+2026", "", "", "", "not a cover"},
	}
	for _, tt := range tests {
		t.Run(tt.typed, func(t *testing.T) {
			c, err := Parse(tt.typed)
			if tt.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tt.refused) {
					t.Fatalf("Parse(%q) = %v, %v; want a refusal with %q", tt.typed, c, err, tt.refused)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.typed, err)
			}
			if c.From != tt.from || c.To != tt.to {
				t.Errorf("Parse(%q) = %s..%s, want %s..%s", tt.typed, c.From, c.To, tt.from, tt.to)
			}
			if got := c.String(); got != tt.shown {
				t.Errorf("Parse(%q) shown as %q, want %q", tt.typed, got, tt.shown)
			}
			if back, err := Parse(c.String()); err != nil || back != c {
				t.Errorf("Parse(%q) shown as %q reads back as %v, %v", tt.typed, c.String(), back, err)
			}
		})
	}
}

// TestOverlaps is scenario C1's overlap table: a cover is found when it shares a day with WHEN, open ends included.
func TestOverlaps(t *testing.T) {
	march, edge := must(t, "2026-03"), must(t, "2026-03-31..2026-04-02")
	tests := []struct {
		covers        string
		inMarch, edge bool
	}{
		{"2026-03", true, true},
		{"2026-04", false, true},
		{"2026-01..2026-12", true, true},
		{"2026-02-01..2026-02-28", false, false},
		{"2026-03-20..", true, true},
		{"..2026-03-01", true, false},
		{"", false, false},
	}
	for _, tt := range tests {
		c := must(t, tt.covers)
		if got := c.Overlaps(march); got != tt.inMarch {
			t.Errorf("%q overlaps 2026-03 = %v, want %v", tt.covers, got, tt.inMarch)
		}
		if got := c.Overlaps(edge); got != tt.edge {
			t.Errorf("%q overlaps 2026-03-31..2026-04-02 = %v, want %v", tt.covers, got, tt.edge)
		}
		if got := march.Overlaps(c); got != tt.inMarch {
			t.Errorf("2026-03 overlaps %q = %v, want %v (not symmetric)", tt.covers, got, tt.inMarch)
		}
	}
}

func must(t *testing.T, s string) Cover {
	t.Helper()
	c, err := Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
