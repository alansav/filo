package cli

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/opener"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// Filing by filo rules apply (docs/design/file-rules.md, "Filing"): the files waiting in the inboxes, one at a time,
// then the questions left about files filed before.

// fileWaiting files the plan's files: asking each rule's questions and whether to file it on pr; with -y (yes) each
// is filed without asking, its questions left waiting; with --dry-run or no terminal, each is shown and nothing is
// done. stopped says the end of input stopped the run; failed, a file could not be filed for a reason a scan does
// not change.
func (e *env) fileWaiting(ctx context.Context, s *store.Store, pr *prompter, fl *filing.Filer, p filing.Plan,
	yes bool) (stopped, failed bool, err error) {
	r := e.view
	if len(p.Files) == 0 && len(p.NotFiled) == 0 {
		return false, false, nil
	}
	ids, err := s.RuleIDs(ctx)
	if err != nil {
		return false, false, err
	}
	short := ruleid.Short(ids)
	r.Blank()
	r.Section("Filing", view.Plural(int64(len(p.Files)), "file to file", "files to file"))
	op := opener.New(e.getenv)
	filed, waiting, left, notFiled := 0, 0, 0, 0
	for i, f := range p.Files {
		r.Blank()
		e.showFiling(i+1, len(p.Files), f, short)
		if e.dryRun || pr == nil && !yes { // --dry-run wins over -y

			continue
		}
		if pr != nil {
			end, err := e.askFields(ctx, s, pr, f)
			if err != nil || end {
				return end, failed, err
			}
			key, err := e.askFileIt(ctx, pr, op, f)
			if err != nil {
				return false, failed, err
			}
			switch key {
			case "":
				r.Blank()
				r.Next("Stopped: the files left are filed next time.")
				return true, failed, nil
			case "n":
				r.Result(view.Neutral, "left in the inbox: asked again next time")
				left++
				continue
			}
		}
		o, err := fl.File(ctx, f)
		if err != nil {
			return false, failed, err
		}
		switch e.showFiled(o) {
		case filedDone:
			filed++
		case filedWaiting:
			waiting++
		default:
			notFiled++
			failed = failed || o.Failed
		}
	}
	if len(p.NotFiled) > 0 {
		r.Blank()
		var ps []view.Problem
		for _, n := range p.NotFiled {
			ps = append(ps, view.Problem{Root: n.In.RootPath, Rel: n.In.Path, Reason: reasonOf(n.Reason)})
		}
		r.Problems("Not filed: rename them, or change the rule (filo rules)", view.Attention, ps)
	}
	if len(p.Files) == 0 {
		return false, failed, nil
	}
	r.Blank()
	switch {
	case e.dryRun:
		r.Next("Dry run: nothing changed. Each file would be asked about, then filed if you say so.")
	case pr == nil && !yes:
		r.Next("Nothing filed: there is no terminal to ask in. Run filo rules apply in a terminal, or with -y.")
	default:
		facts := []string{view.Plural(int64(filed), "file filed", "files filed")}
		if waiting > 0 {
			facts = append(facts, view.Count(int64(waiting))+" waiting for an answer")
		}
		if left > 0 {
			facts = append(facts, view.Count(int64(left))+" left in the inbox")
		}
		if notFiled > 0 {
			facts = append(facts, view.Count(int64(notFiled))+" not filed")
		}
		r.Outcome("Done", facts...)
	}
	return false, failed, nil
}

// askWaiting asks the questions left about files filed before, one file at a time on pr, settling what the answers
// let it; a file no longer present has its questions dropped (not in a dry run). With -y, --dry-run or no terminal,
// nothing is asked.
func (e *env) askWaiting(ctx context.Context, s *store.Store, pr *prompter, fl *filing.Filer, p filing.Plan,
	yes bool) (stopped bool, err error) {
	r := e.view
	if len(p.Waiting) == 0 && len(p.Gone) == 0 {
		return false, nil
	}
	ids, err := s.RuleIDs(ctx)
	if err != nil {
		return false, err
	}
	short := ruleid.Short(ids)
	r.Blank()
	r.Section("Questions", view.Plural(int64(len(p.Waiting)), "file waiting for an answer",
		"files waiting for an answer"))
	if len(p.Gone) > 0 && !e.dryRun {
		for _, q := range p.Gone {
			if err := fl.DropGone(ctx, q); err != nil {
				return false, err
			}
		}
		r.Count(view.Neutral, view.Plural(int64(len(p.Gone)), "file no longer present: its questions dropped",
			"files no longer present: their questions dropped"))
	}
	if pr == nil {
		if len(p.Waiting) > 0 {
			r.Blank()
			r.Next("Nothing asked: questions are asked only in a terminal. Run filo rules apply in a terminal.")
		}
		return false, nil
	}
	settled := 0
	for i, f := range p.Waiting {
		r.Blank()
		e.showFiling(i+1, len(p.Waiting), f, short)
		end, err := e.askFields(ctx, s, pr, f)
		if err != nil || end {
			return end, err
		}
		o, err := fl.File(ctx, f)
		if err != nil {
			return false, err
		}
		if e.showFiled(o) == filedDone {
			settled++
		}
	}
	r.Blank()
	r.Outcome("Done", view.Plural(int64(settled), "file settled", "files settled"))
	return false, nil
}

// askFields asks each field f's rule asks, in order, until each is answered or left waiting (Enter); an answer
// that is not a value of its field says why and asks again. end says the end of input came.
func (e *env) askFields(ctx context.Context, s *store.Store, pr *prompter, f *filing.File) (end bool, err error) {
	for {
		asks := f.Asks()
		if len(asks) == 0 {
			return false, nil
		}
		field := asks[0]
		ans, got, err := pr.ask(ctx, func() { e.view.AskText(fieldQuestion(field)) })
		if err != nil {
			return false, err
		}
		if !got {
			e.view.Blank()
			e.view.Next("Stopped: the files left are filed next time, and the questions left asked again.")
			return true, nil
		}
		if strings.TrimSpace(ans) == "" {
			f.Skip(field)
			continue
		}
		if err := f.Answer(ctx, s, field, ans); err != nil {
			if !errors.Is(err, filing.ErrAnswer) {
				return false, err
			}
			e.view.Result(view.Refused, strings.TrimPrefix(err.Error(), filing.ErrAnswer.Error()+": "))
		}
	}
}

// askFileIt asks whether to file f: y files it, o opens it (where it can be) and asks again, Enter or n leaves it.
// The end of input is "".
func (e *env) askFileIt(ctx context.Context, pr *prompter, op opener.Opener, f *filing.File) (string, error) {
	r := e.view
	choices := []view.Choice{{Key: "y", Word: "yes"}, {Key: "n", Word: "no"}}
	template := "File it? %c or %c"
	if op.Available() {
		choices = []view.Choice{{Key: "y", Word: "yes"}, {Key: "o", Word: "open"}, {Key: "n", Word: "no"}}
		template = "File it? %c, %c or %c"
	}
	abs := r.Full(f.In.RootPath, f.In.Path)
	for {
		ans, ok, err := pr.ask(ctx, func() { r.Ask(template, choices, "n") })
		if err != nil || !ok {
			return "", err
		}
		key, known := view.Pick(ans, choices, "n")
		switch {
		case !known:
			r.Again(choices)
		case key == "o":
			if err := op.Open(abs); err != nil {
				r.Result(view.Refused, "could not open it: "+err.Error())
			}
		default:
			return key, nil
		}
	}
}

// fieldQuestion is the question asking a field's value for one file, with what it takes.
func fieldQuestion(field string) string {
	var q string
	switch {
	case field == store.QuestionFileDate:
		q = "file_date, YYYY-MM-DD"
	case field == store.QuestionCovers:
		q = "covers, as 2026-10 or 2026-04-06..2027-04-05"
	case field == store.QuestionRetention:
		q = "retention: a period (7y), forever, a date or a policy"
	case strings.HasPrefix(field, store.QuestionTag):
		q = "tag " + strings.TrimPrefix(field, store.QuestionTag) + ": its value"
	case field == store.QuestionRenameTo:
		q = "rename to: the new name"
	default:
		q = "move to: a directory in the root, . for the root itself"
	}
	return q + " (Enter leaves it waiting)"
}

// fieldLabel names a field as filo rules labels it.
func fieldLabel(field string) string {
	switch {
	case field == store.QuestionRenameTo:
		return "rename to"
	case field == store.QuestionMoveTo:
		return "move to"
	case strings.HasPrefix(field, store.QuestionTag):
		return "tag " + strings.TrimPrefix(field, store.QuestionTag)
	}
	return field
}

// showFiling writes a file to file, or one with questions waiting: where it is and its rule, then where it goes and
// what it gets, as far as known, and what waits.
func (e *env) showFiling(n, total int, f *filing.File, short map[string]string) {
	r := e.view
	r.Item(n, total, r.Path(f.In.RootPath, f.In.Path), "rule "+short[f.Rule.RID])
	var fields []view.Field
	if dir, name, known := f.Place(); known && path.Join(dir, name) != f.In.Path {
		fields = append(fields, view.Field{Label: "to", Value: r.Path(f.In.RootPath, path.Join(dir, name))})
	}
	if f.SetsDate() {
		fields = append(fields, view.Field{Label: "file_date", Value: f.Date()})
	}
	if c := f.Covers(); !c.IsZero() {
		fields = append(fields, view.Field{Label: "covers", Value: c.String()})
	}
	if ret := f.Retention(); ret != "" {
		if ret == f.Rule.Policy {
			ret += " (" + valueWord(f.Rule.PolicyValue) + ")"
		}
		fields = append(fields, view.Field{Label: "retention", Value: ret})
	}
	var ts []string
	for _, t := range f.Tags() {
		ts = append(ts, t.String())
	}
	if len(ts) > 0 {
		fields = append(fields, view.Field{Label: "tags", Value: strings.Join(ts, ", ")})
	}
	asks := f.Asks()
	var asked, waits []string
	for _, p := range f.Pending() {
		if slices.Contains(asks, p) {
			asked = append(asked, fieldLabel(p))
		} else {
			waits = append(waits, fieldLabel(p))
		}
	}
	if len(asked) > 0 {
		fields = append(fields, view.Field{Label: "asks", Value: strings.Join(asked, ", ")})
	}
	if len(waits) > 0 {
		fields = append(fields, view.Field{Label: "waits", Value: strings.Join(waits, ", ")})
	}
	if f.MovedByHand() {
		fields = append(fields, view.Field{Label: "note", Value: "moved by hand since it was filed: it stays there"})
	}
	if len(fields) > 0 {
		r.Fields(0, fields)
	}
}

// filedState is what filing a file came to: filed (or a question settled), only left waiting, or not filed.
type filedState int

const (
	filedDone filedState = iota
	filedWaiting
	filedNot
)

// showFiled writes what filing a file did, and says what it came to.
func (e *env) showFiled(o filing.Outcome) filedState {
	r := e.view
	if o.NotFiled.Text != "" {
		m := view.Attention
		if o.Failed {
			m = view.Refused
		}
		r.ResultWhy(m, "not filed", reasonOf(o.NotFiled))
		return filedNot
	}
	state := filedDone
	switch {
	case o.Moved():
		r.ResultFile(view.Done, "filed as", o.RootPath, o.To, view.Reason{})
	case len(o.Settled) > 0 || o.Set || len(o.Tagged) > 0:
		r.Result(view.Done, "filed where it is")
	default:
		state = filedWaiting
	}
	if o.Dropped {
		r.Result(view.Neutral, "its move was dropped: it was moved by hand")
	}
	if o.Refused.Text != "" {
		r.ResultWhy(view.Attention, "its date, retention and cover not set", reasonOf(o.Refused))
	}
	for _, m := range o.Misfits {
		r.Result(view.Attention, "a tag not given: "+m.Why)
	}
	if len(o.Policies) > 0 {
		r.Result(view.Attention, "policy "+strings.Join(o.Policies, ", ")+" created with no value: give it one "+
			"(filo retention set)")
	}
	if len(o.Waiting) > 0 {
		var ws []string
		for _, w := range o.Waiting {
			ws = append(ws, fieldLabel(w))
		}
		r.Result(view.Neutral, "waiting: "+strings.Join(ws, ", "))
	}
	return state
}

// interruptedFiling words an interrupted filing: what was filed is recorded.
func interruptedFiling(err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.New("interrupted; the files filed and the answers given so far are recorded")
	}
	return err
}
