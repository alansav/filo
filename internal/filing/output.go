package filing

import (
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
)

// score ranks the templates that write one result: the one that uses more of the date's fields (year, month and
// day), then more of them, then two digits rather than one, then the fields in the order year, month, day (rank).
type score struct {
	fields, tokens, fixed int
	ranks                 []int
}

func (a score) better(b score) bool {
	switch {
	case a.fields != b.fields:
		return a.fields > b.fields
	case a.tokens != b.tokens:
		return a.tokens > b.tokens
	case a.fixed != b.fixed:
		return a.fixed > b.fixed
	}
	return slices.Compare(a.ranks, b.ranks) < 0
}

// outputTokens is the date's fields an output template can write, in the order an offer prefers them.
var outputTokens = []string{"YYYY", "MM", "DD", "YY", "M", "D", "Mon", "Month"}

// compactTokens is the fields six or eight digits with no separators can be written by.
var compactTokens = [][]string{{"YYYY", "MM", "DD"}, {"DD", "MM", "YYYY"}, {"MM", "DD", "YYYY"}, {"YY", "MM", "DD"},
	{"DD", "MM", "YY"}, {"MM", "DD", "YY"}}

// option is one way of writing a run of a result: its text in the template and the date's fields it uses.
type option struct {
	text string
	toks []string
}

// maxCandidates bounds the templates worked out for one result; past it, only the literal one is.
const maxCandidates = 4096

// candidates returns every template that writes s, a filed name or directory, with its score: each run of digits or
// letters written literally or, with a date d, as the fields of d it equals.
func candidates(s string, d *time.Time) map[string]score {
	var opts [][]option
	total := 1
	for _, r := range runs(s) {
		var os []option
		if d != nil && r.kind != runOther {
			for _, tok := range outputTokens {
				if filetemplate.DateField(*d, tok) == r.text {
					os = append(os, option{"{" + tok + "}", []string{tok}})
				}
			}
			if r.kind == runDigits && (len(r.text) == 6 || len(r.text) == 8) {
				for _, toks := range compactTokens {
					v, t := "", ""
					for _, tok := range toks {
						v += filetemplate.DateField(*d, tok)
						t += "{" + tok + "}"
					}
					if v == r.text {
						os = append(os, option{t, toks})
					}
				}
			}
		}
		os = append(os, option{text: filetemplate.Quote(r.text)})
		opts = append(opts, os)
		if total *= len(os); total > maxCandidates {
			return map[string]score{filetemplate.Quote(s): {}}
		}
	}
	out := map[string]score{}
	pick := make([]int, len(opts))
	for {
		var b strings.Builder
		var toks []string
		for i, os := range opts {
			b.WriteString(os[pick[i]].text)
			toks = append(toks, os[pick[i]].toks...)
		}
		out[b.String()] = scoreOf(toks)
		i := len(pick) - 1
		for ; i >= 0; i-- {
			if pick[i]++; pick[i] < len(opts[i]) {
				break
			}
			pick[i] = 0
		}
		if i < 0 {
			return out
		}
	}
}

// scoreOf scores a template by the date's fields it uses, in order.
func scoreOf(toks []string) score {
	var sc score
	roles := map[byte]bool{}
	for _, tok := range toks {
		sc.tokens++
		if tok != "M" && tok != "D" {
			sc.fixed++
		}
		roles[strings.ToUpper(tok)[0]] = true // Y, M (MM, M, Mon, Month) or D
		sc.ranks = append(sc.ranks, slices.Index(outputTokens, tok))
	}
	sc.fields = len(roles)
	return sc
}
