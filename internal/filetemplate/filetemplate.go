// Package filetemplate reads and fills the templates of a filing rule (docs/design/file-rules.md, "Templates"). A
// Shape is a rule's matches template, the shape of an incoming file's name: a name is matched against it to read the
// date in it and the parts that change each time. A Template is a rule's rename-to or move-to template, filled from
// them to make the file's new name or the directory it moves to, and a tag's value. A part is named: {issuer} is
// a word, {issuer...} any text. Nothing here reads the disk or the register.
package filetemplate

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrTemplate means a template that cannot be a rule's: errors.Is matches each refusal, and each says which check
// failed.
var ErrTemplate = errors.New("not a template")

// templateError is one refusal of a template, which is also ErrTemplate.
type templateError string

func (e templateError) Error() string        { return string(e) }
func (e templateError) Is(target error) bool { return target == ErrTemplate }

func refuse(format string, args ...any) error { return templateError(fmt.Sprintf(format, args...)) }

var (
	// ErrNoMatch means a name the shape does not match.
	ErrNoMatch = errors.New("the name does not match")
	// ErrSplit means a name the shape matches in more than one way: where a part ends would be a guess.
	ErrSplit = errors.New("the name matches in more than one way")
	// ErrDate means a name that matches but whose date no reading makes a date of.
	ErrDate = errors.New("the date in the name is not a date")
	// ErrDateReadings means a name that matches but whose date the readings make different dates of.
	ErrDateReadings = errors.New("the date in the name reads as more than one date")
	// ErrNoDate means a template using the date filled without one.
	ErrNoDate = errors.New("no date to fill the template with")
	// ErrResult means a template whose filled parts make what cannot be a name or a directory.
	ErrResult = errors.New("the filled template is not a name or a directory")
)

// maxName is the longest template, in bytes: the longest file name most filesystems allow.
const maxName = 255

// The date's tokens, in a format and as the fields of an output template.
const (
	tokYYYY  = "YYYY"
	tokYY    = "YY"
	tokMM    = "MM"
	tokM     = "M"
	tokDD    = "DD"
	tokD     = "D"
	tokMon   = "Mon"
	tokMonth = "Month"
)

// tokens is every date token, longest first where one starts another, as a format is read.
var tokens = []string{tokMonth, tokYYYY, tokMon, tokMM, tokDD, tokYY, tokM, tokD}

// numeric is the tokens that are digits.
func numeric(tok string) bool { return tok != "" && tok != tokMon && tok != tokMonth }

// kind is what an item of a template is.
type kind int

const (
	literal kind = iota // text, matched whatever its case
	part                // {issuer} or {issuer...}: a part that changes each time
	date                // {date:...}: the date, in a Shape
	field               // {YYYY}: a field of the date, in a Template
)

type item struct {
	kind    kind
	text    string   // literal: the text; field: the token; part: its name
	any     bool     // part: any text ({issuer...}), not only a word
	formats []format // date: the formats it is read by
}

// format is one way of writing a date: its tokens and separators, in order.
type format []step

// step is a token, or a separator when tok is "".
type step struct {
	tok string
	sep string
}

func (f format) String() string {
	var b strings.Builder
	for _, s := range f {
		b.WriteString(s.tok)
		b.WriteString(s.sep)
	}
	return b.String()
}

// Shape is a matches template, read by ParseShape.
type Shape struct{ items []item }

// Template is a rename-to, move-to or tag value template, read by ParseName, ParseDir or ParseValue.
type Template struct {
	items []item
	dir   bool // a directory, its names checked when filled
	value bool // a tag's value, checked as a tag when it is given, not as a name
}

// Values is what a template is filled with: the date (if HasDate) and the parts, by name. A Match gives them from a
// name; a date asked for sets Date and HasDate.
type Values struct {
	Date    time.Time // at midnight UTC
	HasDate bool
	Parts   map[string]string
}

// Quote returns a literal name as a template that matches it and only it (whatever its case).
func Quote(s string) string { return strings.ReplaceAll(s, "{", "{{") }

// parse reads the items of a template: literal text, and each placeholder as placeholder reads it.
func parse(s string, placeholder func(string) (item, error)) ([]item, error) {
	switch {
	case s == "":
		return nil, refuse("a template is not empty")
	case strings.ContainsRune(s, 0):
		return nil, refuse("a template has no NUL")
	case !utf8.ValidString(s):
		return nil, refuse("a template is valid UTF-8")
	case len(s) > maxName:
		return nil, refuse("a template is at most %d bytes", maxName)
	}
	var items []item
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			items = append(items, item{kind: literal, text: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); {
		if s[i] != '{' {
			r, w := utf8.DecodeRuneInString(s[i:])
			lit.WriteRune(r)
			i += w
			continue
		}
		if strings.HasPrefix(s[i:], "{{") {
			lit.WriteByte('{')
			i += 2
			continue
		}
		end := strings.IndexByte(s[i:], '}')
		if end < 0 {
			return nil, refuse("%q has a { with no } (write {{ for a {)", s)
		}
		it, err := placeholder(s[i+1 : i+end])
		if err != nil {
			return nil, err
		}
		flush()
		items = append(items, it)
		i += end + 1
	}
	flush()
	return items, nil
}

// maxPartName is the longest name of a part, in characters.
const maxPartName = 32

// ValidPartName reports whether name can name a part: letters, digits and _, at most 32, and not date or a date
// token in any case (so {YYYY} in a rename to is never a part).
func ValidPartName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > maxPartName || strings.EqualFold(name, "date") {
		return false
	}
	for _, t := range tokens {
		if strings.EqualFold(name, t) {
			return false
		}
	}
	for _, r := range name {
		if !isWordRune(r) && r != '_' {
			return false
		}
	}
	return true
}

// partOf reads a part's placeholder: its name, and a trailing ... for any text.
func partOf(p string) (item, bool) {
	name, any := strings.CutSuffix(p, "...")
	if !ValidPartName(name) {
		return item{}, false
	}
	return item{kind: part, text: name, any: any}, true
}

// isWordRune reports whether r is part of a word: a letter or a digit.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// ParseShape reads a matches template, as stored: literal text, the parts ({issuer} a word, {issuer...} any text),
// each name once, and at most one {date:FORMAT|FORMAT…}. No two parts, or a part and the date, are side by side, nor
// two ... parts with only separators between them, and no literal text has a /.
func ParseShape(s string) (Shape, error) {
	items, err := parse(s, func(p string) (item, error) {
		if fs, ok := strings.CutPrefix(p, "date:"); ok {
			formats, err := parseFormats(fs)
			return item{kind: date, formats: formats}, err
		}
		if p == "date" {
			return item{}, refuse("the date in matches has its format, {date:DD.MM.YYYY}")
		}
		if it, ok := partOf(p); ok {
			return it, nil
		}
		return item{}, refuse("{%s} is not a part of matches: a name of letters, digits and _ ({issuer}, or "+
			"{issuer...} for any text), not the date's, or {date:FORMAT}", p)
	})
	if err != nil {
		return Shape{}, err
	}
	seen, dates := map[string]bool{}, 0
	lastAny := "" // the last ... part, while only separators follow it
	for i, it := range items {
		switch it.kind {
		case literal:
			if strings.ContainsRune(it.text, '/') {
				return Shape{}, refuse("matches is the shape of a name, with no /")
			}
			if strings.IndexFunc(it.text, isWordRune) >= 0 {
				lastAny = ""
			}
		case part:
			if seen[it.text] {
				return Shape{}, refuse("{%s} is in matches twice", it.text)
			}
			seen[it.text] = true
			if it.any && lastAny != "" {
				return Shape{}, refuse("{%s...} and {%s...} have only separators between them, so where one ends "+
					"would be a guess", lastAny, it.text)
			}
			lastAny = ""
			if it.any {
				lastAny = it.text
			}
		case date:
			lastAny = ""
			if dates++; dates > 1 {
				return Shape{}, refuse("matches has one date at most")
			}
		}
		if i > 0 && it.kind != literal && items[i-1].kind != literal {
			return Shape{}, refuse("two parts of matches are side by side, so where one ends would be a guess")
		}
	}
	return Shape{items: items}, nil
}

// parseFormats reads the formats of the date, separated by |: each distinct, of tokens and separators, with the year,
// the month and the day once each, and M and D never next to another number.
func parseFormats(s string) ([]format, error) {
	var out []format
	for fs := range strings.SplitSeq(s, "|") {
		f, err := parseFormat(fs)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(g format) bool { return g.String() == f.String() }) {
			return nil, refuse("the date's format %s is given twice", fs)
		}
		out = append(out, f)
	}
	return out, nil
}

func parseFormat(s string) (format, error) {
	if s == "" {
		return nil, refuse("the date's format is not empty")
	}
	var f format
	var year, month, day int
	for i := 0; i < len(s); {
		tok := ""
		for _, t := range tokens {
			if strings.HasPrefix(s[i:], t) {
				tok = t
				break
			}
		}
		if tok == "" {
			r, w := utf8.DecodeRuneInString(s[i:])
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '/' || r == '{' {
				return nil, refuse("the date's format %s has %q, which is not one of YYYY, YY, MM, M, DD, D, Mon, Month or "+
					"a separator", s, r)
			}
			if n := len(f); n > 0 && f[n-1].tok == "" {
				f[n-1].sep += string(r)
			} else {
				f = append(f, step{sep: string(r)})
			}
			i += w
			continue
		}
		switch tok {
		case tokYYYY, tokYY:
			year++
		case tokMM, tokM, tokMon, tokMonth:
			month++
		default:
			day++
		}
		if n := len(f); n > 0 && numeric(f[n-1].tok) && numeric(tok) &&
			(tok == tokM || tok == tokD || f[n-1].tok == tokM || f[n-1].tok == tokD) {
			return nil, refuse("the date's format %s has M or D next to another number, so where it ends would be a guess", s)
		}
		f = append(f, step{tok: tok})
		i += len(tok)
	}
	if year != 1 || month != 1 || day != 1 {
		return nil, refuse("the date's format %s has the year, the month and the day once each", s)
	}
	return f, nil
}

// write writes items as a template: literal text with each { doubled, and each placeholder in braces, the date's
// formats only if formats.
func write(items []item, formats bool) string {
	var b strings.Builder
	for _, it := range items {
		switch it.kind {
		case literal:
			b.WriteString(Quote(it.text))
		case part:
			b.WriteString("{" + it.text)
			if it.any {
				b.WriteString("...")
			}
			b.WriteString("}")
		case field:
			fmt.Fprintf(&b, "{%s}", it.text)
		case date:
			b.WriteString("{date")
			for i, f := range it.formats {
				if !formats {
					break
				}
				sep := "|"
				if i == 0 {
					sep = ":"
				}
				b.WriteString(sep)
				b.WriteString(f.String())
			}
			b.WriteString("}")
		}
	}
	return b.String()
}

// String is the shape as stored, with the date's formats.
func (s Shape) String() string { return write(s.items, true) }

// Show is the shape as shown, its date as {date}.
func (s Shape) Show() string { return write(s.items, false) }

// HasDate reports whether the shape has the date.
func (s Shape) HasDate() bool {
	return slices.ContainsFunc(s.items, func(it item) bool { return it.kind == date })
}

// Parts returns the names of the shape's parts, in the order of the name.
func (s Shape) Parts() []string {
	var out []string
	for _, it := range s.items {
		if it.kind == part {
			out = append(out, it.text)
		}
	}
	return out
}

// ParseName reads a rename-to template for a rule of shape s: literal text with no /, the date's fields ({YYYY},
// {YY}, {MM}, {M}, {DD}, {D}, {Mon}, {Month}) and the parts s has.
func ParseName(t string, s Shape) (Template, error) {
	items, err := parseOutput(t, s)
	if err != nil {
		return Template{}, err
	}
	for _, it := range items {
		if it.kind == literal && strings.ContainsRune(it.text, '/') {
			return Template{}, refuse("rename to makes a name, with no / (move to says where it goes)")
		}
	}
	if len(items) == 1 && items[0].kind == literal && (items[0].text == "." || items[0].text == "..") {
		return Template{}, refuse("rename to makes a name, not %s", items[0].text)
	}
	return Template{items: items}, nil
}

// ParseDir reads a move-to template for a rule of shape s, as ParseName does, but a directory relative to the root:
// its names separated by /, with a trailing / dropped, none empty, . or .. as written.
func ParseDir(t string, s Shape) (Template, error) {
	if strings.HasPrefix(t, "/") {
		return Template{}, refuse("move to is a directory relative to the root, not starting with /")
	}
	if trimmed := strings.TrimSuffix(t, "/"); trimmed != "" {
		t = trimmed
	}
	items, err := parseOutput(t, s)
	if err != nil {
		return Template{}, err
	}
	// Each name made of literal text alone is checked now; one with a placeholder when it is filled.
	for name := range strings.SplitSeq(write(items, true), "/") {
		if name == "" || name == "." || name == ".." {
			return Template{}, refuse("move to %q has an empty name, . or .. in it", t)
		}
	}
	return Template{items: items, dir: true}, nil
}

// ParseValue reads a tag value template for a rule of shape s, as ParseName does, with no limit on its text: the
// value it makes is checked as a tag when it is given.
func ParseValue(t string, s Shape) (Template, error) {
	items, err := parseOutput(t, s)
	if err != nil {
		return Template{}, err
	}
	return Template{items: items, value: true}, nil
}

// parseOutput reads the items of an output template for a rule of shape s.
func parseOutput(t string, s Shape) ([]item, error) {
	parts := s.Parts()
	return parse(t, func(p string) (item, error) {
		if slices.Contains(tokens, p) {
			return item{kind: field, text: p}, nil
		}
		it, ok := partOf(p)
		switch {
		case ok && slices.Contains(parts, it.text) && it.any:
			return item{}, refuse("write {%s} here, without ...: it is the text matches read", it.text)
		case ok && slices.Contains(parts, it.text):
			return it, nil
		case ok:
			return item{}, refuse("{%s} is not a part of matches", it.text)
		}
		return item{}, refuse("{%s} is not a part of matches or one of {YYYY}, {YY}, {MM}, {M}, {DD}, {D}, {Mon}, "+
			"{Month}", p)
	})
}

// String is the template as stored and shown.
func (t Template) String() string { return write(t.items, true) }

// UsesDate reports whether the template has a field of the date.
func (t Template) UsesDate() bool {
	return slices.ContainsFunc(t.items, func(it item) bool { return it.kind == field })
}

var monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September",
	"October", "November", "December"}

// Fill fills the template from v: a name for a rename-to template, a directory relative to the root for a move-to,
// a tag's value (checked as a tag by its caller) for a tag value template.
// A template using the date filled without one is ErrNoDate; a result that cannot be a name or a directory (a part
// making it empty, . or ..) is ErrResult.
func (t Template) Fill(v Values) (string, error) {
	var b strings.Builder
	for _, it := range t.items {
		switch it.kind {
		case literal:
			b.WriteString(it.text)
		case part:
			p, ok := v.Parts[it.text]
			if !ok {
				return "", fmt.Errorf("{%s}: %w", it.text, ErrResult)
			}
			b.WriteString(p)
		case field:
			if !v.HasDate {
				return "", ErrNoDate
			}
			b.WriteString(DateField(v.Date, it.text))
		}
	}
	out := b.String()
	if t.value {
		return out, nil
	}
	names := []string{out}
	if t.dir {
		names = strings.Split(out, "/")
	}
	for _, name := range names {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
			return "", fmt.Errorf("%q: %w", out, ErrResult)
		}
	}
	return out, nil
}

// DateField is the date d's field tok (YYYY, YY, MM, M, DD, D, Mon or Month) as an output template writes it.
func DateField(d time.Time, tok string) string {
	switch tok {
	case tokYYYY:
		return fmt.Sprintf("%04d", d.Year())
	case tokYY:
		return fmt.Sprintf("%02d", d.Year()%100)
	case tokMM:
		return fmt.Sprintf("%02d", int(d.Month()))
	case tokM:
		return strconv.Itoa(int(d.Month()))
	case tokDD:
		return fmt.Sprintf("%02d", d.Day())
	case tokD:
		return strconv.Itoa(d.Day())
	case tokMon:
		return monthNames[d.Month()-1][:3]
	default:
		return monthNames[d.Month()-1]
	}
}

// FixedStart is a move-to template's fixed start: its literal directories before the first part or date field
// (the whole directory when it has none), "" when the first name already has one. Where the template files is
// always inside its fixed start.
func (t Template) FixedStart() string {
	var lit strings.Builder
	for _, it := range t.items {
		if it.kind != literal {
			i := strings.LastIndex(lit.String(), "/")
			if i < 0 {
				return ""
			}
			return lit.String()[:i]
		}
		lit.WriteString(it.text)
	}
	return lit.String()
}

// WithStart is the template, as stored, with its fixed start replaced by the directory start, the parts kept; false
// when it has no fixed start, or start is not a directory relative to the root.
func (t Template) WithStart(start string) (string, bool) {
	old := t.FixedStart()
	if old == "" || start == "" || strings.HasPrefix(start, "/") || strings.HasSuffix(start, "/") {
		return "", false
	}
	for name := range strings.SplitSeq(start, "/") {
		if name == "" || name == "." || name == ".." || strings.ContainsRune(name, 0) {
			return "", false
		}
	}
	return Quote(start) + strings.TrimPrefix(t.String(), Quote(old)), true
}
