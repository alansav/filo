package filing

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/store"
)

// run is a stretch of a name of one kind: digits, letters, or anything else.
type run struct {
	kind       int // runDigits, runLetters or runOther
	text       string
	start, end int // in bytes
}

const (
	runDigits = iota
	runLetters
	runOther
)

func runs(s string) []run {
	var out []run
	for i, r := range s {
		k := runOther
		switch {
		case r >= '0' && r <= '9':
			k = runDigits
		case unicode.IsLetter(r):
			k = runLetters
		}
		if n := len(out); n > 0 && out[n-1].kind == k {
			out[n-1].end = i + len(string(r))
			out[n-1].text = s[out[n-1].start:out[n-1].end]
			continue
		}
		out = append(out, run{kind: k, text: string(r), start: i, end: i + len(string(r))})
	}
	return out
}

// exampleShape is an example's name split at its date: the text before and after it and the formats it reads as the
// file's date by; with no date, before is the whole name and formats nil.
type exampleShape struct {
	before, after string
	formats       []string
}

// shapeOf finds the date in an example's name: the one place that reads as its file_date, in the formats that read
// it so (docs/design/file-rules.md, "Learning"). No such place, or more than one: no date.
func shapeOf(x store.FilingExample) exampleShape {
	none := exampleShape{before: x.Name}
	d, err := time.Parse(time.DateOnly, x.FileDate)
	if err != nil {
		return none
	}
	type span struct{ start, end int }
	found := map[span][]string{}
	var order []span
	rs := runs(x.Name)
	add := func(start, end int, f string) {
		sp := span{start, end}
		shape := filetemplate.Quote(x.Name[:start]) + "{date:" + f + "}" + filetemplate.Quote(x.Name[end:])
		sh, err := filetemplate.ParseShape(shape)
		if err != nil {
			return
		}
		v, err := sh.Match(x.Name)
		if err != nil || !v.HasDate || !v.Date.Equal(d) {
			return
		}
		if _, ok := found[sp]; !ok {
			order = append(order, sp)
		}
		if !slices.Contains(found[sp], f) {
			found[sp] = append(found[sp], f)
		}
	}
	for i, r := range rs {
		switch r.kind {
		case runDigits:
			for _, f := range compact(r.text, d) {
				add(r.start, r.end, f)
			}
			fallthrough
		case runLetters:
			for _, w := range windows(rs, i) {
				for _, f := range formatsOf(rs, w, d) {
					add(rs[w[0]].start, rs[w[len(w)-1]].end, f)
				}
			}
		}
	}
	if len(order) != 1 {
		return none
	}
	sp := order[0]
	return exampleShape{before: x.Name[:sp.start], after: x.Name[sp.end:], formats: found[sp]}
}

// windows returns the runs from i that can hold a date written with separators: three values (digits or letters),
// each two next to each other or with one separator between them, as indexes into rs.
func windows(rs []run, i int) [][]int {
	var out [][]int
	var walk func(w []int)
	walk = func(w []int) {
		values := 0
		for _, j := range w {
			if rs[j].kind != runOther {
				values++
			}
		}
		if values == 3 {
			out = append(out, slices.Clone(w))
			return
		}
		j := w[len(w)-1] + 1
		if j < len(rs) && rs[j].kind == runOther {
			if strings.ContainsAny(rs[j].text, "{}|") {
				return
			}
			if j+1 < len(rs) && rs[j+1].kind != runOther {
				walk(append(w, j, j+1))
			}
			return
		}
		if j < len(rs) {
			walk(append(w, j))
		}
	}
	walk([]int{i})
	return out
}

// formatsOf returns the formats a window of runs reads as the date d by: its values as the day, month and year in
// the orders day-month-year, month-day-year and year-month-day.
func formatsOf(rs []run, w []int, d time.Time) []string {
	var values, seps []string
	for _, j := range w {
		if rs[j].kind == runOther {
			seps[len(seps)-1] = rs[j].text
			continue
		}
		values = append(values, rs[j].text)
		seps = append(seps, "")
	}
	var out []string
	for _, order := range [][3]byte{{'d', 'm', 'y'}, {'m', 'd', 'y'}, {'y', 'm', 'd'}} {
		f := ""
		for i, role := range order {
			tok := token(role, values[i], d)
			if tok == "" {
				f = ""
				break
			}
			f += tok + seps[i]
		}
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// token is the token that reads v as the date d's year, month or day (role y, m or d), or "": a month or day in
// digits as M or D (one or two digits), a month's name as Mon or Month, a year as YYYY or YY.
func token(role byte, v string, d time.Time) string {
	digits := v[0] >= '0' && v[0] <= '9'
	n, _ := strconv.Atoi(v)
	switch {
	case role == 'y' && digits && len(v) == 4 && n == d.Year():
		return "YYYY"
	case role == 'y' && digits && len(v) == 2 && 2000+n == d.Year():
		return "YY"
	case role == 'm' && digits && len(v) <= 2 && n == int(d.Month()):
		return "M"
	case role == 'm' && !digits && strings.EqualFold(v, monthNames[d.Month()-1][:3]):
		return "Mon"
	case role == 'm' && !digits && strings.EqualFold(v, monthNames[d.Month()-1]):
		return "Month"
	case role == 'd' && digits && len(v) <= 2 && n == d.Day():
		return "D"
	}
	return ""
}

// compact returns the formats six or eight digits, with no separators, read as the date d by.
func compact(s string, d time.Time) []string {
	var out []string
	for _, f := range [][]string{{"YYYY", "MM", "DD"}, {"DD", "MM", "YYYY"}, {"MM", "DD", "YYYY"}, {"YY", "MM", "DD"},
		{"DD", "MM", "YY"}, {"MM", "DD", "YY"}} {
		v := ""
		for _, tok := range f {
			v += filetemplate.DateField(d, tok)
		}
		if v == s {
			out = append(out, strings.Join(f, ""))
		}
	}
	return out
}

var monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September",
	"October", "November", "December"}
