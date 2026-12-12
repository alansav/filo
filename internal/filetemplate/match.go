package filetemplate

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Match matches a file's name against the shape and reads it: the parts that change each time, and the date. A name
// the shape does not match is ErrNoMatch (so is one that is not valid UTF-8); one it matches in more than one way is
// ErrSplit; one that matches but whose date cannot be read is ErrDate or ErrDateReadings.
func (s Shape) Match(name string) (Values, error) {
	if !utf8.ValidString(name) {
		return Values{}, ErrNoMatch
	}
	m := matcher{items: s.items, name: []rune(name), ways: map[[2]int]int{}}
	switch m.count(0, 0) {
	case 0:
		return Values{}, ErrNoMatch
	case 1:
	default:
		return Values{}, ErrSplit
	}
	v := Values{Parts: map[string]string{}}
	var dateText string
	for i, pos := 0, 0; i < len(s.items); i++ {
		// The one way on: the end from which the rest of the name matches.
		for _, end := range m.ends(i, pos) {
			if m.count(i+1, end) == 0 {
				continue
			}
			switch s.items[i].kind {
			case part:
				v.Parts[s.items[i].text] = string(m.name[pos:end])
			case date:
				dateText = string(m.name[pos:end])
			}
			pos = end
			break
		}
	}
	for _, it := range s.items {
		if it.kind != date {
			continue
		}
		d, err := readDate(it.formats, dateText)
		if err != nil {
			return Values{}, err
		}
		v.Date, v.HasDate = d, true
	}
	return v, nil
}

// matcher counts the ways a name matches items, from an item and a position in the name, never more than 2: the
// counts are kept, so a name with many parts is not matched again and again.
type matcher struct {
	items []item
	name  []rune
	ways  map[[2]int]int
}

func (m *matcher) count(i, pos int) int {
	if i == len(m.items) {
		if pos == len(m.name) {
			return 1
		}
		return 0
	}
	key := [2]int{i, pos}
	if n, ok := m.ways[key]; ok {
		return n
	}
	n := 0
	for _, end := range m.ends(i, pos) {
		if n += m.count(i+1, end); n >= 2 {
			n = 2
			break
		}
	}
	m.ways[key] = n
	return n
}

// ends returns where item i can end in the name when it starts at pos, each end once.
func (m *matcher) ends(i, pos int) []int {
	it := m.items[i]
	switch it.kind {
	case literal:
		lit := []rune(it.text)
		if pos+len(lit) > len(m.name) {
			return nil
		}
		for k, r := range lit {
			if !sameLetter(r, m.name[pos+k]) {
				return nil
			}
		}
		return []int{pos + len(lit)}
	case part:
		// A word part ends before the first rune that is not a letter or a digit; a ... part anywhere.
		var out []int
		for end := pos + 1; end <= len(m.name) && (it.any || isWordRune(m.name[end-1])); end++ {
			out = append(out, end)
		}
		return out
	default:
		var out []int
		for _, f := range it.formats {
			for _, end := range formatEnds(f, m.name, pos) {
				if !slices.Contains(out, end) {
					out = append(out, end)
				}
			}
		}
		return out
	}
}

// sameLetter reports whether two runes are the same whatever their case.
func sameLetter(a, b rune) bool {
	if a == b {
		return true
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

// formatEnds returns where a date written in format f can end in name when it starts at pos: its shape only (a
// number's digits, a month's name, the separators), not whether it is a date.
func formatEnds(f format, name []rune, pos int) []int {
	if len(f) == 0 {
		return []int{pos}
	}
	var out []int
	for _, n := range stepLengths(f[0], name[pos:]) {
		out = append(out, formatEnds(f[1:], name, pos+n)...)
	}
	return out
}

// stepLengths returns how many runes at the start of rest step s can take.
func stepLengths(s step, rest []rune) []int {
	digits := 0
	for digits < len(rest) && digits < 4 && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	switch s.tok {
	case "":
		sep := []rune(s.sep)
		if len(rest) < len(sep) || string(rest[:len(sep)]) != s.sep {
			return nil
		}
		return []int{len(sep)}
	case tokYYYY:
		return fixed(digits, 4)
	case tokYY, tokMM, tokDD:
		return fixed(digits, 2)
	case tokM, tokD:
		var out []int
		for n := 1; n <= 2 && n <= digits; n++ {
			out = append(out, n)
		}
		return out
	default:
		var out []int
		for _, m := range monthNames {
			if s.tok == tokMon {
				m = m[:3]
			}
			if len(rest) >= len(m) && strings.EqualFold(string(rest[:len(m)]), m) && !slices.Contains(out, len(m)) {
				out = append(out, len(m))
			}
		}
		return out
	}
}

func fixed(digits, n int) []int {
	if digits >= n {
		return []int{n}
	}
	return nil
}

// readDate reads text, the date's part of a name, by each format: the date is the one the readings that make a date
// all make. None: ErrDate; more than one: ErrDateReadings.
func readDate(formats []format, text string) (time.Time, error) {
	var found []time.Time
	for _, f := range formats {
		d, ok := readFormat(f, []rune(text))
		if ok && !slices.ContainsFunc(found, d.Equal) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 0:
		return time.Time{}, ErrDate
	case 1:
		return found[0], nil
	default:
		return time.Time{}, ErrDateReadings
	}
}

// readFormat reads text written in format f as a date, if it is written so (all of it) and is a date. M and D are
// never next to another number, so a text is written in a format one way at most.
func readFormat(f format, text []rune) (time.Time, bool) {
	year, month, day := 0, 0, 0
	for _, s := range f {
		ns := stepLengths(s, text)
		if len(ns) == 0 {
			return time.Time{}, false
		}
		// The longest: only M and D take more than one length, and what follows them is never a digit.
		n := ns[len(ns)-1]
		v := string(text[:n])
		switch s.tok {
		case tokYYYY:
			year = atoi(v)
		case tokYY:
			year = 2000 + atoi(v)
		case tokMM, tokM:
			month = atoi(v)
		case tokDD, tokD:
			day = atoi(v)
		case tokMon, tokMonth:
			for i, m := range monthNames {
				if strings.EqualFold(v, m) || (s.tok == tokMon && strings.EqualFold(v, m[:3])) {
					month = i + 1
				}
			}
		}
		text = text[n:]
	}
	if len(text) != 0 || month < 1 || month > 12 || day < 1 {
		return time.Time{}, false
	}
	d := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if d.Day() != day || d.Month() != time.Month(month) {
		return time.Time{}, false
	}
	return d, true
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}
