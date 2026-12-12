package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/opener"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// walkLabelWidth lines the walk's fields up as the offer's are: after "rename to", the longest label.
const walkLabelWidth = 9

// walker is one walk through a filing rule's fields (docs/design/file-rules.md, "Editing"): what it asks on, and
// the file o opens ("" when none, or nothing can be opened).
type walker struct {
	e    *env
	s    *store.Store
	pr   *prompter
	op   opener.Opener
	open string
}

// newWalker returns a walker asking on pr; o opens path where a file can be opened.
func (e *env) newWalker(s *store.Store, pr *prompter, path string) *walker {
	w := &walker{e: e, s: s, pr: pr, op: opener.New(e.getenv)}
	if path != "" && w.op.Available() {
		w.open = path
	}
	return w
}

// errWalkEnd is the end of input during the walk: the rule is left as it was.
var errWalkEnd = errors.New("the end of input")

// ask asks question, with its hint in brackets, until the answer is not o (which opens the file and asks again);
// errWalkEnd at the end of input.
func (w *walker) ask(ctx context.Context, question, hint string) (string, error) {
	if w.open != "" {
		hint += "; o opens"
	}
	question += " (" + hint + ")"
	for {
		ans, ok, err := w.pr.ask(ctx, func() { w.e.view.AskText(question) })
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errWalkEnd
		}
		ans = strings.TrimSpace(ans)
		if ans != "o" || w.open == "" {
			return ans, nil
		}
		if err := w.op.Open(w.open); err != nil {
			w.e.view.Result(view.Refused, "could not open it: "+err.Error())
		}
	}
}

// walk walks x's fields: the parts of matches, then each field and tag, then tags to add, and checks the rule as a
// whole, going round again while it is refused. It returns the rule as walked, checked; errWalkEnd when the input
// ended first (nothing is kept).
func (w *walker) walk(ctx context.Context, x store.FilingRule) (store.FilingRule, error) {
	r := w.e.view
	for {
		var err error
		if x, err = w.parts(ctx, x); err != nil {
			return x, err
		}
		if x, err = w.fields(ctx, x); err != nil {
			return x, err
		}
		if x, err = w.tags(ctx, x); err != nil {
			return x, err
		}
		checked, err := w.s.CheckFilingRuleHere(ctx, x)
		if err == nil {
			checked.PolicyValue = ""
			if checked.Policy != "" && checked.Policy != store.Asked {
				if p, err := w.s.Policy(ctx, checked.Policy); err == nil {
					checked.PolicyValue = p.Value
				}
			}
			return checked, nil
		}
		r.Result(view.Refused, "the rule as walked: "+err.Error()+"; once more, from the values given")
	}
}

// parts asks which words of matches change each time and the name of each, and marks them.
func (w *walker) parts(ctx context.Context, x store.FilingRule) (store.FilingRule, error) {
	r := w.e.view
	for {
		sh, err := filetemplate.ParseShape(x.Matches)
		if err != nil {
			return x, err
		}
		words := sh.Words()
		if len(words) == 0 {
			return x, nil
		}
		var parts []view.NumberedPart
		for _, p := range sh.Pieces() {
			parts = append(parts, view.NumberedPart{Text: p.Text, N: p.Word + 1})
		}
		r.NumberedField(walkLabelWidth, "matches", parts)
		ans, err := w.ask(ctx, "Which parts change each time?", "numbers, a range like 2-3, commas between; Enter: none")
		if err != nil || ans == "" {
			return x, err
		}
		picks, err := parsePicks(ans, len(words))
		if err != nil {
			r.Result(view.Refused, err.Error())
			continue
		}
		var taken []string
		for i := range picks {
			if picks[i].Name, err = w.partName(ctx, x.Matches, picks[i].Text(words, sh), sh.Parts(), taken); err != nil {
				return x, err
			}
			taken = append(taken, picks[i].Name)
		}
		marked, err := filing.MarkParts(x, picks)
		if err != nil {
			r.Result(view.Refused, err.Error())
			continue
		}
		r.Fields(walkLabelWidth, []view.Field{{Label: "matches", Value: shownMatches(marked.Matches)}})
		return marked, nil
	}
}

// partName asks the name of the part marked on text, until it is one a part can have and no other part has.
func (w *walker) partName(ctx context.Context, matches, text string, parts, taken []string) (string, error) {
	def := filing.DefaultPartName(matches, taken)
	for {
		ans, err := w.ask(ctx, fmt.Sprintf("Name for %q", text), "Enter: "+def)
		if err != nil {
			return "", err
		}
		switch {
		case ans == "":
			return def, nil
		case !filetemplate.ValidPartName(ans):
			w.e.view.Result(view.Refused, ans+" cannot name a part: letters, digits and _, not date or a date's field")
		case slices.Contains(parts, ans) || slices.Contains(taken, ans):
			w.e.view.Result(view.Refused, "a part is named "+ans+" already")
		default:
			return ans, nil
		}
	}
}

// parsePicks reads the parts chosen: numbers and ranges (2-3) of the n words, separated by commas or spaces.
func parsePicks(s string, n int) ([]filetemplate.Pick, error) {
	var out []filetemplate.Pick
	num := func(t string) (int, error) {
		k, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil || k < 1 || k > n {
			return 0, fmt.Errorf("%q is not a part: a number from 1 to %d, or a range like 2-3", t, n)
		}
		return k - 1, nil
	}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		from, to, isRange := strings.Cut(t, "-")
		a, err := num(from)
		if err != nil {
			return nil, err
		}
		b := a
		if isRange {
			if b, err = num(to); err != nil {
				return nil, err
			}
		}
		if b < a {
			return nil, fmt.Errorf("%q is not a range: its first part comes first", t)
		}
		out = append(out, filetemplate.Pick{From: a, To: b})
	}
	return out, nil
}

// fieldQuestionWalk is the walk's question for a field: what it takes besides ? and -.
func fieldQuestionWalk(field string) string {
	switch field {
	case store.QuestionFileDate:
		return "Enter keeps it, or name for the date in the name"
	case store.QuestionCovers:
		return "Enter keeps it"
	case store.QuestionRetention:
		return "Enter keeps it, or a policy"
	case store.QuestionMoveTo:
		return "Enter keeps it, or a directory in the root (a template)"
	default:
		return "Enter keeps it, or a template"
	}
}

// fields shows each field in turn and asks for it: Enter keeps it; a value is checked as given, and asked again if
// refused.
func (w *walker) fields(ctx context.Context, x store.FilingRule) (store.FilingRule, error) {
	r := w.e.view
	for _, f := range filing.WalkFields {
		for {
			field := view.Field{Label: fieldLabel(f), Value: fieldShown(x, f)}
			if field.Value == "" {
				field.Note = "not set"
			}
			r.Fields(walkLabelWidth, []view.Field{field})
			ans, err := w.ask(ctx, fieldQuestionWalk(f), "? asks it for each file, - drops it")
			if err != nil {
				return x, err
			}
			if ans == "" {
				break
			}
			set, err := filing.SetField(x, f, ans)
			if err != nil {
				r.Result(view.Refused, err.Error())
				continue
			}
			x = set
			break
		}
	}
	return x, nil
}

// tags shows each tag in turn and asks for it, then asks for tags to add until Enter.
func (w *walker) tags(ctx context.Context, x store.FilingRule) (store.FilingRule, error) {
	r := w.e.view
	for i := 0; i < len(x.Tags); {
		r.Fields(walkLabelWidth, []view.Field{{Label: "tag", Value: x.Tags[i].String()}})
		ans, err := w.ask(ctx, "Enter keeps it, or a value", "? asks it for each file, - drops it")
		if err != nil {
			return x, err
		}
		if ans == "" {
			i++
			continue
		}
		set, err := filing.SetTag(x, i, ans)
		if err != nil {
			r.Result(view.Refused, err.Error())
			continue
		}
		if ans != filing.Drop {
			i++
		}
		x = set
	}
	for {
		ans, err := w.ask(ctx, "Add a tag", "KEY:VALUE or KEY:?; Enter: none")
		if err != nil || ans == "" {
			return x, err
		}
		added, err := filing.AddTag(x, ans)
		if err != nil {
			r.Result(view.Refused, err.Error())
			continue
		}
		x = added
	}
}
