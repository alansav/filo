package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// triggers is filo triggers: the events files are kept until (docs/design/triggers.md). With no subcommand it lists
// them; add, set, rename, remove and info act on one. Each subcommand has its own flags, since the list's --fired is
// a state to list and set's --fired a date.
func (e *env) triggers(ctx context.Context, dbBefore string, args []string) error {
	sub, rest := triggersSub(args)
	fl := e.flags("triggers")
	db := dbFlag(fl, dbBefore)
	var filter store.TriggerFilter
	var description, review, next string
	switch sub {
	case "":
		fl.BoolVar(&filter.Waiting, "waiting", false, "")
		fl.BoolVar(&filter.Due, "due", false, "")
		fl.BoolVar(&filter.Fired, "fired", false, "")
	case "add":
		fl.StringVar(&description, "description", "", "")
		fl.StringVar(&review, "review", "", "")
		fl.StringVar(&next, "next", "", "")
	}
	pos, err := e.parse(fl, "triggers", rest)
	if err != nil {
		return err
	}
	given := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { given[f.Name] = true })
	want := map[string]int{"": 0, "add": 1, "info": 1}
	n, known := want[sub]
	switch {
	case !known:
		return usageError{fmt.Sprintf("unknown triggers command %q", sub)}
	case len(pos) != n:
		return usageError{"wrong number of arguments for filo triggers " + sub + "; see filo help triggers"}
	}
	today := today()
	var nt store.NewTrigger
	if sub == "add" {
		if nt, err = newTrigger(pos[0], description, review, next, given, today); err != nil {
			return err
		}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	switch sub {
	case "add":
		return e.triggerAdd(ctx, s, nt, today)
	case "info":
		return e.triggerInfo(ctx, s, pos[0], today)
	}
	return e.triggerList(ctx, s, filter, today)
}

// triggersSub finds filo triggers' subcommand among args: the first argument that is not a flag or a flag's value.
func triggersSub(args []string) (string, []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return "", args
		}
		if strings.HasPrefix(a, "-") {
			if triggerValueFlags[strings.TrimLeft(a, "-")] && i+1 < len(args) {
				i++ // its value, given as the next argument
			}
			continue
		}
		return a, append(args[:i:i], args[i+1:]...)
	}
	return "", args
}

// triggerValueFlags are the flags of filo triggers that take their value as the next argument. --fired is not one:
// on the list it takes none, and set's comes after set.
var triggerValueFlags = map[string]bool{"db": true, "description": true, "review": true, "next": true}

// newTrigger checks a trigger to add as typed: its name, and the review period and next review given.
func newTrigger(name, description, review, next string, given map[string]bool, today string) (store.NewTrigger,
	error) {
	nt := store.NewTrigger{Name: name, Description: description}
	n, err := store.TriggerName(name)
	if err != nil {
		return nt, err
	}
	nt.Name = n
	if given["review"] {
		if nt.Review, err = store.ReviewPeriod(review); err != nil {
			return nt, err
		}
	}
	if given["next"] {
		if nt.NextReview, err = store.NextReview(next, today); err != nil {
			return nt, err
		}
	}
	return nt, nil
}

// triggerState words a trigger's state for a list: "waiting" with its next review, or "fired" with its date.
func triggerState(t store.Trigger) (state, when string) {
	if t.Fired != "" {
		return "fired", "on " + t.Fired
	}
	return "waiting", "review on " + t.NextReview
}

// triggerAttention words what needs attention about a trigger, "" if nothing: due for review, no description.
func triggerAttention(r *view.Renderer, t store.Trigger, today string) string {
	var facts []string
	if t.Due(today) {
		facts = append(facts, "due: has it happened?")
	}
	if t.Description == "" {
		facts = append(facts, "no description")
	}
	return r.Join(facts...)
}

// filterWords words the states a filter lists: "due or fired"; "" for every trigger.
func filterWords(f store.TriggerFilter) string {
	var w []string
	if f.Waiting {
		w = append(w, "waiting")
	}
	if f.Due {
		w = append(w, "due")
	}
	if f.Fired {
		w = append(w, "fired")
	}
	return strings.Join(w, " or ")
}

// dueNext is the Next line for a trigger due for review: the two answers, the "not yet" with its own review period.
func dueNext(t store.Trigger) string {
	return "Next: has " + t.Name + " happened? filo triggers set " + t.Name + " --fired DATE, or if not yet, " +
		"filo triggers set " + t.Name + " --next " + t.Review
}

func (e *env) triggerList(ctx context.Context, s *store.Store, f store.TriggerFilter, today string) error {
	all, err := s.Triggers(ctx)
	if err != nil {
		return err
	}
	r := e.view
	if len(all) == 0 {
		r.Heading("Triggers", view.Where{}, "none yet")
		r.Blank()
		r.Next("Next: filo triggers add NAME, or type a trigger's name in the trigger column of a CSV from filo export")
		return nil
	}
	var ts []store.Trigger
	for _, t := range all {
		if f.Matches(t, today) {
			ts = append(ts, t)
		}
	}
	which := filterWords(f)
	if len(ts) == 0 {
		r.Heading("Triggers", view.Where{}, "none "+which, view.Count(int64(len(all)))+" in all")
		return nil
	}
	rows := make([]view.TableRow, len(ts))
	var due, bare *store.Trigger
	attention := int64(0)
	for i, t := range ts {
		state, when := triggerState(t)
		rows[i] = view.TableRow{Name: t.Name, Cells: []string{state, when, view.Plural(t.Files, "file", "files")},
			Attention: triggerAttention(r, t, today)}
		if rows[i].Attention != "" {
			attention++
		}
		if due == nil && t.Due(today) {
			due = &ts[i]
		}
		if bare == nil && t.Description == "" {
			bare = &ts[i]
		}
	}
	facts := []string{view.Count(int64(len(ts)))}
	if which != "" {
		facts = []string{view.Count(int64(len(ts))) + " " + which, view.Count(int64(len(all))) + " in all"}
	}
	if attention > 0 {
		facts = append(facts, view.Plural(attention, "needs attention", "need attention"))
	}
	r.Heading("Triggers", view.Where{}, facts...)
	r.Blank()
	r.Table(rows, false, false, true)
	r.Blank()
	switch {
	case due != nil:
		r.Next(dueNext(*due))
	case bare != nil:
		r.Next("Next: filo triggers set " + bare.Name + " --description TEXT, to say what it waits for")
	default:
		r.Next("Next: filo triggers info NAME for a trigger's files")
	}
	return nil
}

func (e *env) triggerAdd(ctx context.Context, s *store.Store, nt store.NewTrigger, today string) error {
	t, err := s.AddTrigger(ctx, nt, today, now())
	if errors.Is(err, store.ErrTriggerExists) {
		return fmt.Errorf("%s: a trigger of that name exists already (filo triggers set %s changes it)", nt.Name,
			nt.Name)
	}
	if err != nil {
		return err
	}
	r := e.view
	r.Outcome("Added", t.Name, "waiting", "review every "+t.Review, "next on "+t.NextReview)
	if t.Description == "" {
		r.Blank()
		r.Next("Next: filo triggers set " + t.Name + " --description TEXT, to say what it waits for")
	}
	return nil
}

// triggerUntil words a file's keep_until under its trigger: after NAME while it waits with no date of its own.
func triggerUntil(f store.FileItem) string {
	switch k := f.KeepUntilCell(); {
	case k != "":
		return k
	case f.NeedsFileDate():
		return "needs a file_date"
	default:
		return "needs a retention"
	}
}

func (e *env) triggerInfo(ctx context.Context, s *store.Store, name, today string) error {
	t, err := s.Trigger(ctx, name)
	if err != nil {
		return err
	}
	files, err := s.TriggerFiles(ctx, t.Name, today)
	if err != nil {
		return err
	}
	var rows []view.FileRow
	var roots []string
	for _, f := range files {
		roots = append(roots, f.RootPath)
		rows = append(rows, view.FileRow{Root: f.RootPath, Rel: f.Path,
			Cells: []string{store.TriggerCell(f.Trigger, f.TriggerAfter), f.Retention, triggerUntil(f)}})
	}
	r := e.view
	state, _ := triggerState(t)
	r.Heading("Trigger "+t.Name, view.Where{Roots: roots}, state, view.Plural(t.Files, "file", "files"))
	r.Blank()
	fields := []view.Field{{Label: "description", Value: t.Description}}
	if t.Description == "" {
		fields[0].Attention = "no description"
	}
	if t.Fired != "" {
		fields = append(fields, view.Field{Label: "fired", Value: t.Fired})
	} else {
		next := view.Field{Label: "next review", Value: t.NextReview, Note: "every " + t.Review}
		if t.Due(today) {
			next.Attention = "due: has it happened?"
		}
		fields = append(fields, next)
	}
	r.Fields(0, fields)
	if len(rows) > 0 {
		r.Blank()
		r.Files(view.FileList{Columns: []view.Column{{Header: "trigger"}, {Header: "retention"}, {Header: "until"}},
			Rows: rows, Max: r.Overview(), More: "files", MoreOne: "file"})
	}
	r.Blank()
	switch {
	case t.Due(today):
		r.Next(dueNext(t))
	case t.Fired != "" && t.Files > 0:
		r.Next("Next: filo dispose, when its files are past their date")
	case t.Fired != "":
		r.Next("Next: filo triggers remove " + t.Name + ", now it has no files")
	default:
		r.Next("Next: filo triggers set " + t.Name + " --fired DATE when it happens")
	}
	return nil
}
