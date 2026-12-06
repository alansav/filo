// Package covers reads and writes the dates a file covers (docs/design/covers.md): one range of dates, typed and
// searched for in one spelling, WHEN. A day 2026-10-03, a month 2026-10 or a year 2026, or two of those joined by ..,
// a start and an end; either end may be left open, not both.
package covers

import (
	"fmt"
	"strings"
	"time"
)

// OpenStart and OpenEnd are an open end as stored: a cover with no start begins on OpenStart, one with no end stops
// on OpenEnd, so a search is one comparison of plain dates. Neither is ever shown as a date.
const (
	OpenStart = "0001-01-01"
	OpenEnd   = "9999-12-31"
)

const layout = "2006-01-02" // the register's date format, store.DateLayout

// Cover is a range of dates, From and To as YYYY-MM-DD, From not after To, an open end as OpenStart or OpenEnd. The
// zero Cover is none.
type Cover struct{ From, To string }

// IsZero reports whether c is no cover.
func (c Cover) IsZero() bool { return c.From == "" && c.To == "" }

// Open reports whether c has no end yet (a policy in force until cancelled).
func (c Cover) Open() bool { return c.To == OpenEnd }

// Overlaps reports whether c and o share at least one day, open ends reaching as far as they go. No cover overlaps
// nothing.
func (c Cover) Overlaps(o Cover) bool {
	if c.IsZero() || o.IsZero() {
		return false
	}
	return c.From <= o.To && o.From <= c.To
}

// hint is how WHEN is spelled, for a refusal.
const hint = "use a day 2026-10-03, a month 2026-10, a year 2026, or two of them joined by .., as 2026-04-06..2027-04-05"

// Parse reads a typed WHEN: "" (after trimming spaces) is no cover and no error; anything that is not a day, a month,
// a year or two of them joined by .. is refused, as is a range with no end at all or one that ends before it starts.
// Nothing is guessed: 10/2026 and 2026-10-01-2026-10-31 are refused.
func Parse(s string) (Cover, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Cover{}, nil
	}
	start, end, isRange := strings.Cut(s, "..")
	if !isRange {
		from, to, ok := span(s)
		if !ok {
			return Cover{}, fmt.Errorf("%q is not a cover: %s", s, hint)
		}
		return Cover{from, to}, nil
	}
	start, end = strings.TrimSpace(start), strings.TrimSpace(end)
	if start == "" && end == "" {
		return Cover{}, fmt.Errorf("%q is not a cover: give a start, an end or both, as 2026-10..2026-12", s)
	}
	c := Cover{OpenStart, OpenEnd}
	var ok bool
	if start != "" {
		if c.From, _, ok = span(start); !ok {
			return Cover{}, fmt.Errorf("%q is not a cover: %s", s, hint)
		}
	}
	if end != "" {
		if _, c.To, ok = span(end); !ok {
			return Cover{}, fmt.Errorf("%q is not a cover: %s", s, hint)
		}
	}
	if c.From > c.To {
		return Cover{}, fmt.Errorf("%q is not a cover: it ends before it starts", s)
	}
	return c, nil
}

// span reads one day, month or year as its first and last day. A year is 1000 to 9998, so no date read is ever an
// open end's.
func span(s string) (from, to string, ok bool) {
	for _, c := range s {
		if (c < '0' || c > '9') && c != '-' {
			return "", "", false
		}
	}
	var t time.Time
	var err error
	var last func(time.Time) time.Time
	switch len(s) {
	case len("2026"):
		t, err = time.Parse("2006", s)
		last = func(t time.Time) time.Time { return t.AddDate(1, 0, -1) }
	case len("2026-10"):
		t, err = time.Parse("2006-01", s)
		last = func(t time.Time) time.Time { return t.AddDate(0, 1, -1) }
	case len("2026-10-03"):
		t, err = time.Parse(layout, s)
		last = func(t time.Time) time.Time { return t }
	default:
		return "", "", false
	}
	if err != nil || t.Year() < 1000 || t.Year() > 9998 {
		return "", "", false
	}
	return t.Format(layout), last(t).Format(layout), true
}

// String is c in the shortest spelling for the same dates: both ends spelled as years if each is a whole year's edge,
// else as months if each is a whole month's, else as days; one spelling when the two are the same (2026-10-01..
// 2026-10-31 is 2026-10); an open end left out. The zero Cover is "".
func (c Cover) String() string {
	if c.IsZero() {
		return ""
	}
	from, to := parseDay(c.From), parseDay(c.To)
	years := (c.From == OpenStart || (from.Month() == time.January && from.Day() == 1)) &&
		(c.To == OpenEnd || (to.Month() == time.December && to.Day() == 31))
	months := (c.From == OpenStart || from.Day() == 1) && (c.To == OpenEnd || to.AddDate(0, 0, 1).Day() == 1)
	format := layout
	switch {
	case years:
		format = "2006"
	case months:
		format = "2006-01"
	}
	start, end := "", ""
	if c.From != OpenStart {
		start = from.Format(format)
	}
	if c.To != OpenEnd {
		end = to.Format(format)
	}
	if start == end {
		return start
	}
	return start + ".." + end
}

// parseDay reads a stored YYYY-MM-DD; a malformed one reads as the zero time, which no spelling relies on.
func parseDay(s string) time.Time {
	t, _ := time.Parse(layout, s)
	return t
}
