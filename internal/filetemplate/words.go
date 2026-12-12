package filetemplate

import (
	"slices"
	"strings"
	"unicode"
)

// The words of a matches template, as the edit walk numbers them and a similar rule compares them
// (docs/design/file-rules.md, "Editing" and "A similar rule").

// Word is a word of a shape's literal text: a run of letters or of digits, split too where a lower-case letter is
// followed by a capital.
type Word struct {
	Text       string
	item       int // the literal item it is in
	start, end int // in runes, in the item's text
}

// wordBreak reports whether a word ends between runes a and b.
func wordBreak(a, b rune) bool {
	switch {
	case !isWordRune(a) || !isWordRune(b):
		return true
	case unicode.IsDigit(a) != unicode.IsDigit(b):
		return true
	default:
		return unicode.IsLower(a) && unicode.IsUpper(b)
	}
}

// words returns the words of text, each as its start and end in runes.
func words(text []rune) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); i++ {
		if !isWordRune(text[i]) {
			continue
		}
		j := i + 1
		for j < len(text) && !wordBreak(text[j-1], text[j]) {
			j++
		}
		out = append(out, [2]int{i, j})
		i = j - 1
	}
	return out
}

// Words returns the words of the shape's literal text, in order, leaving out the extension: the last word, when it
// ends the shape and a . is just before it.
func (s Shape) Words() []Word {
	var out []Word
	for i, it := range s.items {
		if it.kind != literal {
			continue
		}
		text := []rune(it.text)
		for _, w := range words(text) {
			if s.extension(i, text, w) {
				continue
			}
			out = append(out, Word{Text: string(text[w[0]:w[1]]), item: i, start: w[0], end: w[1]})
		}
	}
	return out
}

// extension reports whether the word w of item i's text is the extension: it ends the shape, a . just before it.
func (s Shape) extension(i int, text []rune, w [2]int) bool {
	return i == len(s.items)-1 && w[1] == len(text) && w[0] > 0 && text[w[0]-1] == '.'
}

// Piece is a piece of the shape as shown (Show): its text, and the index in Words of the word it is, or -1.
type Piece struct {
	Text string
	Word int
}

// Pieces returns the shape as shown, in pieces: each word of Words one, the text between them the others.
func (s Shape) Pieces() []Piece {
	var out []Piece
	n := 0
	gap := func(t string) {
		if t == "" {
			return
		}
		if k := len(out); k > 0 && out[k-1].Word < 0 {
			out[k-1].Text += t
			return
		}
		out = append(out, Piece{Text: t, Word: -1})
	}
	for i, it := range s.items {
		if it.kind != literal {
			gap(write([]item{it}, false))
			continue
		}
		text := []rune(it.text)
		pos := 0
		for _, w := range words(text) {
			if s.extension(i, text, w) {
				continue
			}
			gap(Quote(string(text[pos:w[0]])))
			out = append(out, Piece{Text: Quote(string(text[w[0]:w[1]])), Word: n})
			n++
			pos = w[1]
		}
		gap(Quote(string(text[pos:])))
	}
	return out
}

// Pick is a part the person marks in the walk: the words From to To (indexes in Words, To >= From), named Name. One
// word makes a word part, more than one a ... part.
type Pick struct {
	From, To int
	Name     string
}

// Text is the text the pick covers in the shape: its words and what is between them.
func (p Pick) Text(ws []Word, s Shape) string {
	from, to := ws[p.From], ws[p.To]
	return string([]rune(s.items[from.item].text)[from.start:to.end])
}

// WithParts returns the shape with each pick a part. A pick must be within one stretch of literal text (not across
// the date or another part), the picks must not overlap, and the shape made is checked as ParseShape checks one.
func (s Shape) WithParts(picks []Pick) (Shape, error) {
	ws := s.Words()
	sorted := slices.Clone(picks)
	slices.SortFunc(sorted, func(a, b Pick) int { return b.From - a.From }) // the last first, so indexes hold
	items := slices.Clone(s.items)
	end := len(ws)
	for _, p := range sorted {
		if p.From < 0 || p.To < p.From || p.To >= end {
			return Shape{}, refuse("the parts chosen overlap or are not words of matches")
		}
		end = p.From
		from, to := ws[p.From], ws[p.To]
		if from.item != to.item {
			return Shape{}, refuse("a part is within the text between the date and other parts")
		}
		if !ValidPartName(p.Name) {
			return Shape{}, refuse("%q cannot name a part: letters, digits and _, not date or a date's field", p.Name)
		}
		text := []rune(items[from.item].text)
		var repl []item
		if from.start > 0 {
			repl = append(repl, item{kind: literal, text: string(text[:from.start])})
		}
		repl = append(repl, item{kind: part, text: p.Name, any: p.From != p.To})
		if to.end < len(text) {
			repl = append(repl, item{kind: literal, text: string(text[to.end:])})
		}
		items = slices.Replace(items, from.item, from.item+1, repl...)
	}
	return ParseShape(write(items, true))
}

// Substitute returns the output template t (a rename to, a move to or a tag value, as stored) with text, wherever it
// is whole words in its literal text (in any case), as the part name ({name}). t is not checked: its placeholders are
// kept as they are.
func Substitute(t, text, name string) string {
	items, err := parse(t, func(p string) (item, error) { return item{kind: field, text: p}, nil })
	if err != nil || text == "" {
		return t
	}
	find := []rune(text)
	var out []item
	for _, it := range items {
		if it.kind != literal {
			out = append(out, it)
			continue
		}
		lit := []rune(it.text)
		start := 0
		for k := 0; k+len(find) <= len(lit); k++ {
			if !sameRunes(lit[k:k+len(find)], find) || !boundary(lit, k) || !boundary(lit, k+len(find)) {
				continue
			}
			if k > start {
				out = append(out, item{kind: literal, text: string(lit[start:k])})
			}
			out = append(out, item{kind: field, text: name})
			start = k + len(find)
			k = start - 1
		}
		if start < len(lit) {
			out = append(out, item{kind: literal, text: string(lit[start:])})
		}
	}
	return write(out, true)
}

// boundary reports whether a word can start or end at position i of text: at its ends, or between runes a word
// breaks between. Next to a placeholder is a boundary.
func boundary(text []rune, i int) bool {
	return i == 0 || i == len(text) || wordBreak(text[i-1], text[i])
}

// sameRunes reports whether a and b are the same text whatever its case.
func sameRunes(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameLetter(a[i], b[i]) {
			return false
		}
	}
	return true
}

// token is a piece of a shape compared word by word: a word, the separators between words, the date or a part.
type token struct {
	kind  kind // literal (a word or separators), date or part
	word  bool
	text  string // as stored
	plain string // a literal's own text
}

func (s Shape) tokens() []token {
	var out []token
	for _, it := range s.items {
		if it.kind != literal {
			out = append(out, token{kind: it.kind, text: write([]item{it}, true)})
			continue
		}
		text := []rune(it.text)
		pos := 0
		for _, w := range words(text) {
			if w[0] > pos {
				sep := string(text[pos:w[0]])
				out = append(out, token{kind: literal, text: Quote(sep), plain: sep})
			}
			word := string(text[w[0]:w[1]])
			out = append(out, token{kind: literal, word: true, text: Quote(word), plain: word})
			pos = w[1]
		}
		if pos < len(text) {
			sep := string(text[pos:])
			out = append(out, token{kind: literal, text: Quote(sep), plain: sep})
		}
	}
	return out
}

func (t token) same(o token) bool {
	if t.kind != o.kind || t.word != o.word {
		return false
	}
	switch t.kind {
	case literal:
		return sameRunes([]rune(t.plain), []rune(o.plain))
	case date:
		return true // whether the rule's formats read the other's names is for its caller to check, by matching them
	}
	return t.text == o.text
}

// Widen compares the shape s (a rule's) with other (an offer's) word by word from each end (docs/design/file-rules.md,
// "A similar rule"). When what differs is one stretch of words, and the separators between them, in each, with no
// date or part in it, and a word that is not the extension is the same in both, it returns s with its stretch the
// part name (a word part when both stretches are one word, else a ... part), and the text of s's stretch. A date is
// the same as a date whatever their formats: the shape returned keeps s's.
func (s Shape) Widen(other Shape, name string) (Shape, string, bool) {
	a, b := s.tokens(), other.tokens()
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre].same(b[pre]) {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf].same(b[len(b)-1-suf]) {
		suf++
	}
	midA, midB := a[pre:len(a)-suf], b[pre:len(b)-suf]
	stretch := func(ts []token) bool {
		if len(ts) == 0 || !ts[0].word || !ts[len(ts)-1].word {
			return false
		}
		return !slices.ContainsFunc(ts, func(t token) bool { return t.kind != literal })
	}
	if !stretch(midA) || !stretch(midB) {
		return Shape{}, "", false
	}
	if suf == 0 && pre > 0 && strings.HasSuffix(a[pre-1].plain, ".") {
		return Shape{}, "", false // the extension differs
	}
	// A word the same in both, not the extension: the last word, when a . is just before it and nothing after.
	same := slices.ContainsFunc(a[:pre], func(t token) bool { return t.word })
	for i, t := range a[len(a)-suf:] {
		k := len(a) - suf + i
		ext := k == len(a)-1 && k > 0 && a[k-1].kind == literal && strings.HasSuffix(a[k-1].plain, ".")
		if t.word && !ext {
			same = true
		}
	}
	if !same {
		return Shape{}, "", false
	}
	var b2 strings.Builder
	for _, t := range a[:pre] {
		b2.WriteString(t.text)
	}
	b2.WriteString("{" + name)
	if len(midA) > 1 || len(midB) > 1 {
		b2.WriteString("...")
	}
	b2.WriteString("}")
	for _, t := range a[len(a)-suf:] {
		b2.WriteString(t.text)
	}
	var text strings.Builder
	for _, t := range midA {
		text.WriteString(t.plain)
	}
	sh, err := ParseShape(b2.String())
	if err != nil {
		return Shape{}, "", false
	}
	return sh, text.String(), true
}
