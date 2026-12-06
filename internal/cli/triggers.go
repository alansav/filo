package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/alansav/filo/internal/share"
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
	var description, review, next, fired string
	yes, dry := new(bool), new(bool)
	switch sub {
	case "":
		fl.BoolVar(&filter.Waiting, "waiting", false, "")
		fl.BoolVar(&filter.Due, "due", false, "")
		fl.BoolVar(&filter.Fired, "fired", false, "")
	case "add", "set":
		fl.StringVar(&description, "description", "", "")
		fl.StringVar(&review, "review", "", "")
		fl.StringVar(&next, "next", "", "")
		if sub == "set" {
			fl.StringVar(&fired, "fired", "", "")
			yes, dry = yesFlag(fl), dryRunFlag(fl)
		}
	case "rename", "remove":
		yes, dry = yesFlag(fl), dryRunFlag(fl)
	}
	pos, err := e.parse(fl, "triggers", rest)
	if err != nil {
		return err
	}
	given := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { given[f.Name] = true })
	e.dryRun = *dry
	want := map[string]int{"": 0, "add": 1, "set": 1, "rename": 2, "remove": 1, "info": 1}
	n, known := want[sub]
	switch {
	case !known:
		return usageError{fmt.Sprintf("unknown triggers command %q", sub)}
	case len(pos) != n:
		return usageError{"wrong number of arguments for filo triggers " + sub + "; see filo help triggers"}
	}
	today := today()
	var nt store.NewTrigger
	var change triggerChange
	switch sub {
	case "add":
		if nt, err = newTrigger(pos[0], description, review, next, given, today); err != nil {
			return err
		}
	case "set":
		values := map[string]string{"fired": fired, "next": next, "description": description, "review": review}
		if change, err = setChange(values, given, today); err != nil {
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
	case "set":
		return e.triggerSet(ctx, s, pos[0], change, *yes, today)
	case "rename":
		return e.triggerRename(ctx, s, pos[0], pos[1], *yes, today)
	case "remove":
		return e.triggerRemove(ctx, s, pos[0], *yes, today)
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

// triggerChange is what filo triggers set changes: one field, and its new value as stored.
type triggerChange struct {
	field string // fired, next, description or review
	value string
}

// setChange reads the one change filo triggers set is given, checked: a fired date, a next review, a description
// or a review period.
func setChange(values map[string]string, given map[string]bool, today string) (triggerChange, error) {
	var c triggerChange
	for _, f := range []string{"fired", "next", "description", "review"} {
		if !given[f] {
			continue
		}
		if c.field != "" {
			return c, usageError{"--" + c.field + " and --" + f + " cannot be given together: one change at a time"}
		}
		c.field, c.value = f, values[f]
	}
	var err error
	switch c.field {
	case "":
		return c, usageError{"triggers set needs --fired DATE, --next DATE|PERIOD, --description TEXT or " +
			"--review PERIOD"}
	case "fired":
		c.value, err = store.FiredDate(c.value, today)
	case "next":
		c.value, err = store.NextReview(c.value, today)
	case "review":
		c.value, err = store.ReviewPeriod(c.value)
	case "description":
		c.value = strings.TrimSpace(c.value)
	}
	return c, err
}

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

// dueTriggersNext is the Next line for the triggers due for review: one's own (dueNext), or for several, where to
// see them and the two answers.
func dueTriggersNext(due []store.Trigger) string {
	if len(due) == 1 {
		return dueNext(due[0])
	}
	return "Next: filo triggers --due; for each, filo triggers set NAME --fired DATE, or if not yet, " +
		"filo triggers set NAME --next PERIOD"
}

// flagDueTriggers writes the triggers due for review, if any, at the end of a run (filo dispose): the one due, or how
// many and which, then what to answer.
func (e *env) flagDueTriggers(ctx context.Context, s *store.Store) error {
	due, err := s.DueTriggers(ctx, today())
	if err != nil || len(due) == 0 {
		return err
	}
	r := e.view
	r.Blank()
	if len(due) == 1 {
		r.Note(view.Attention, due[0].Name+" is due for review: has it happened?")
	} else {
		names := make([]string, len(due))
		for i, t := range due {
			names[i] = t.Name
		}
		r.Note(view.Attention, view.Count(int64(len(due)))+" triggers are due for review: "+strings.Join(names, ", "))
	}
	r.Next(dueTriggersNext(due))
	return nil
}

// showSpentTriggers writes a line for each fired trigger a run removed because it deleted its last file
// (docs/design/triggers.md, "A fired trigger is removed when its last file goes").
func showSpentTriggers(r *view.Renderer, spent []store.Trigger) {
	for _, t := range spent {
		r.Count(view.Done, t.Name+" fired on "+t.Fired+" and its last file is gone: removed")
	}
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
	// Devices that disagree on a description or a review period each keep their own (docs/design/triggers.md).
	sides, err := share.TriggerDisagreement(ctx, s, t.Name)
	if err != nil {
		return err
	}
	for _, f := range []struct{ field, flag string }{{"description", "--description TEXT"},
		{"review", "--review PERIOD"}} {
		if len(sides[f.field]) == 0 {
			continue
		}
		var each []string
		for _, side := range sides[f.field] {
			each = append(each, side.Device+" "+strconv.Quote(side.Value))
		}
		r.Count(view.Attention, "devices disagree on the "+f.field+" ("+strings.Join(each, ", ")+"); each keeps "+
			"its own until it is set again (filo triggers set "+t.Name+" "+f.flag+")")
	}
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

// noneWord is a trigger's field as shown, "none" when blank.
func noneWord(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

func (e *env) triggerSet(ctx context.Context, s *store.Store, name string, c triggerChange, yes bool,
	today string) error {
	switch c.field {
	case "fired":
		return e.triggerFire(ctx, s, name, c.value, yes, today)
	case "next":
		return e.triggerNext(ctx, s, name, c.value, yes, today)
	}
	t, err := s.Trigger(ctx, name)
	if err != nil {
		return err
	}
	old := t.Description
	if c.field == "review" {
		old = t.Review
	}
	r := e.view
	if old == c.value {
		r.Outcome("Unchanged", t.Name+"'s "+c.field+" is "+noneWord(c.value)+" already")
		return nil
	}
	change := c.field + ": " + noneWord(old) + " -> " + noneWord(c.value)
	if e.dryRun {
		r.Heading("Change "+t.Name, view.Where{}, change)
		r.Blank()
		r.Next("Dry run: nothing changed.")
		return nil
	}
	if c.field == "review" {
		_, err = s.SetTriggerReview(ctx, t.Name, c.value, now())
	} else {
		_, err = s.SetTriggerDescription(ctx, t.Name, c.value, now())
	}
	if err != nil {
		return err
	}
	r.Outcome("Done", t.Name, change)
	return nil
}

// triggerRows are the files of a preview as file rows: their trigger cell, their keep_until before and after.
func triggerRows(fs []store.TriggerFile, after func(store.TriggerFile) string) []view.FileRow {
	rows := make([]view.FileRow, len(fs))
	for i, f := range fs {
		was := f.FileItem
		was.KeepUntil = f.OldKeepUntil
		rows[i] = view.FileRow{Root: f.RootPath, Rel: f.Path, Cells: []string{store.TriggerCell(f.Trigger,
			f.TriggerAfter), triggerUntil(was), after(f)}}
	}
	return rows
}

// showTriggerPreview writes the files a change of trigger gives a new end, each list cut to max entries (0: all):
// those it puts past their date, the others it brings forward, and those it puts back or takes a date from. after
// words a file's new keep_until. It reports whether a list was cut, so the question offers l.
func (e *env) showTriggerPreview(p store.TriggerPreview, after func(store.TriggerFile) string, max int) (cut bool) {
	r := e.view
	cols := []view.Column{{Header: "trigger"}, {Header: "was"}, {Header: "until"}}
	list := func(m view.Mark, text string, fs []store.TriggerFile) {
		if len(fs) == 0 {
			return
		}
		r.Blank()
		r.Note(m, text)
		r.Files(view.FileList{Columns: cols, Rows: triggerRows(fs, after), Max: max, More: "files", MoreOne: "file"})
		cut = cut || (max > 0 && len(fs) > max)
	}
	past := map[int64]bool{}
	for _, f := range p.Past {
		past[f.FileID] = true
	}
	var sooner []store.TriggerFile
	for _, f := range p.Sooner {
		if !past[f.FileID] {
			sooner = append(sooner, f)
		}
	}
	list(view.Attention, view.Plural(int64(len(p.Past)), "file would be past its", "files would be past their")+
		" retention:", p.Past)
	list(view.Neutral, view.Plural(int64(len(sooner)), "file would end sooner:", "files would end sooner:"),
		sooner)
	list(view.Neutral, view.Plural(int64(len(p.Later)), "file would end later, or not by this trigger:",
		"files would end later, or not by this trigger:"), p.Later)
	return cut
}

// askTriggerChange shows what a change of trigger would do and asks question, offering l when a list was cut.
func (e *env) askTriggerChange(ctx context.Context, p store.TriggerPreview, after func(store.TriggerFile) string,
	question string, yes bool) (bool, error) {
	var relist func()
	max := e.view.Overview()
	if e.dryRun { // no question follows to offer l: the whole list
		max = 0
	}
	if e.showTriggerPreview(p, after, max) {
		relist = func() { e.showTriggerPreview(p, after, 0); e.view.Blank() }
	}
	return e.confirmChange(ctx, question, yes, relist)
}

// triggerPreviewRoots are the roots of the files a preview lists, so the heading names them and paths show relative.
func triggerPreviewRoots(p store.TriggerPreview) []string {
	var roots []string
	for _, fs := range [][]store.TriggerFile{p.Sooner, p.Later} {
		for _, f := range fs {
			roots = append(roots, f.RootPath)
		}
	}
	return roots
}

// untilAfter words a file's new keep_until (the preview's) after a change that leaves it the trigger to, or none
// when gone: after NAME while to waits and the file has no date of its own, needs a retention when it has none at all.
func untilAfter(to store.Trigger, gone bool) func(store.TriggerFile) string {
	return func(f store.TriggerFile) string {
		it := f.FileItem
		if gone {
			it.Trigger, it.TriggerAfter = "", ""
		} else {
			it.Trigger, it.TriggerFired = to.Name, to.Fired
		}
		return triggerUntil(it)
	}
}

// pastFacts are the facts of a change's outcome about the files it put past their retention.
func pastFacts(p store.TriggerPreview) []string {
	if len(p.Past) == 0 {
		return nil
	}
	return []string{view.Count(int64(len(p.Past))) + " past " + pluralWord(len(p.Past), "its", "their") +
		" retention"}
}

func (e *env) triggerFire(ctx context.Context, s *store.Store, name, date string, yes bool, today string) error {
	p, err := s.PreviewFire(ctx, name, date, today)
	if err != nil {
		return err
	}
	r := e.view
	t := p.From
	if t.Fired == date {
		r.Outcome("Unchanged", t.Name+" fired on "+date+" already")
		return nil
	}
	files := view.Plural(int64(p.Files), "file", "files")
	verb, what, question := "Fire", "on "+date, fmt.Sprintf("Fire %s on %s, for %s", t.Name, date, files)
	if t.Fired != "" {
		verb, what = "Change", "fired on "+t.Fired+" -> "+date
		question = fmt.Sprintf("Change the date %s fired to %s, for %s", t.Name, date, files)
	}
	if len(p.Past) > 0 {
		question += fmt.Sprintf(", putting %s past %s retention", view.Count(int64(len(p.Past))),
			pluralWord(len(p.Past), "its", "their"))
	}
	if p.NeedsAsking() {
		r.Heading(verb+" "+t.Name, view.Where{Roots: triggerPreviewRoots(p)}, what, files)
		ok, err := e.askTriggerChange(ctx, p, untilAfter(p.To, false), question+"?", yes)
		if err != nil || !ok {
			return err
		}
	} else if e.dryRun {
		r.Heading(verb+" "+t.Name, view.Where{}, what, files)
		r.Blank()
		r.Next("Dry run: nothing changed.")
		return nil
	}
	if _, err := s.FireTrigger(ctx, t.Name, date, now()); err != nil {
		return err
	}
	facts := append([]string{t.Name + " fired on " + date,
		view.Plural(int64(len(p.Sooner)+len(p.Later)), "file", "files") + " with a new date"}, pastFacts(p)...)
	r.Outcome("Done", facts...)
	if err := e.showTriggerShared(ctx, s, t.Name, "fires"); err != nil {
		return err
	}
	if len(p.Past) > 0 {
		r.Blank()
		r.Next("Nothing has been deleted. Next: filo dispose")
	}
	return nil
}

func (e *env) triggerNext(ctx context.Context, s *store.Store, name, next string, yes bool, today string) error {
	p, err := s.PreviewNext(ctx, name, next, today)
	if err != nil {
		return err
	}
	r := e.view
	t := p.From
	if t.Fired == "" { // not yet: only the next review moves, so nothing is asked
		if t.NextReview == next {
			r.Outcome("Unchanged", t.Name+"'s next review is "+next+" already")
			return nil
		}
		change := "next review: " + t.NextReview + " -> " + next
		if e.dryRun {
			r.Heading("Change "+t.Name, view.Where{}, change)
			r.Blank()
			r.Next("Dry run: nothing changed.")
			return nil
		}
		if _, err := s.SetTriggerNext(ctx, t.Name, next, now()); err != nil {
			return err
		}
		r.Outcome("Done", t.Name, change)
		return nil
	}
	// A fired trigger waits again: the fire was recorded in error.
	files := view.Plural(int64(p.Files), "file", "files")
	r.Heading("Take back "+t.Name, view.Where{Roots: triggerPreviewRoots(p)}, "fired on "+t.Fired+" -> waiting",
		files)
	ok, err := e.askTriggerChange(ctx, p, untilAfter(p.To, false),
		fmt.Sprintf("Take back %s's fire on %s, for %s, and review it on %s?", t.Name, t.Fired, files, next), yes)
	if err != nil || !ok {
		return err
	}
	if _, err := s.SetTriggerNext(ctx, t.Name, next, now()); err != nil {
		return err
	}
	r.Outcome("Done", t.Name+" is waiting again", "next review "+next,
		view.Plural(int64(len(p.Sooner)+len(p.Later)), "file", "files")+" with a new date")
	return e.showTriggerShared(ctx, s, t.Name, "waits again")
}

// showTriggerShared says where else a change to trigger name applies (docs/design/triggers.md, Sharing): on the
// devices sharing the synced directories it goes through, their files outside those included.
func (e *env) showTriggerShared(ctx context.Context, s *store.Store, name, verb string) error {
	sds, err := share.TriggerShared(ctx, s, name)
	if err != nil || len(sds) == 0 {
		return err
	}
	r := e.view
	var dirs []string
	for _, sd := range sds {
		dirs = append(dirs, r.Tilde(sd.Abs()))
	}
	r.Detail(2, "It "+verb+" on the devices sharing "+strings.Join(dirs, ", ")+" too, for all their files.")
	return nil
}

// stateWord words a trigger's state in a sentence: "waiting", or "fired on 2026-03-01".
func stateWord(t store.Trigger) string {
	if t.Fired != "" {
		return "fired on " + t.Fired
	}
	return "waiting"
}

func (e *env) triggerRename(ctx context.Context, s *store.Store, from, to string, yes bool, today string) error {
	p, err := s.PreviewMoveTrigger(ctx, from, to, today)
	if err != nil {
		return err
	}
	if p.To.ID == p.From.ID {
		return fmt.Errorf("%s and %s are the same trigger (names are compared in any case)", from, to)
	}
	r := e.view
	rename := p.To.ID == 0
	files := view.Plural(int64(p.Files), "file", "files")
	var ok bool
	if rename {
		r.Heading("Rename "+p.From.Name, view.Where{}, "to "+p.To.Name, files)
		ok, err = e.confirmChange(ctx, fmt.Sprintf("Rename %s to %s (%s)?", p.From.Name, p.To.Name, files), yes, nil)
	} else {
		r.Heading("Move "+p.From.Name, view.Where{Roots: triggerPreviewRoots(p)},
			"to "+p.To.Name+" ("+stateWord(p.To)+")", files)
		ok, err = e.askTriggerChange(ctx, p, untilAfter(p.To, false), fmt.Sprintf("Move %s from %s to %s (%s), "+
			"removing %s?", files, p.From.Name, p.To.Name, stateWord(p.To), p.From.Name), yes)
	}
	if err != nil || !ok {
		return err
	}
	n, err := s.MoveTrigger(ctx, from, to, now())
	if err != nil {
		return err
	}
	if rename {
		r.Outcome("Done", "renamed "+p.From.Name+" to "+p.To.Name)
		return nil
	}
	r.Outcome("Done", "moved "+view.Plural(n, "file", "files")+" to "+p.To.Name, p.From.Name+" removed")
	if len(p.Past) > 0 {
		r.Blank()
		r.Next("Nothing has been deleted. Next: filo dispose")
	}
	return nil
}

// removeRows are the files a trigger's removal leaves to their retention: each file using it, with its keep_until
// before and after (the preview's, for those it changes). It returns how many would need a retention again.
func removeRows(files []store.FileItem, p store.TriggerPreview) ([]view.FileRow, int) {
	changed := map[int64]store.TriggerFile{}
	for _, f := range append(slices.Clone(p.Sooner), p.Later...) {
		changed[f.FileID] = f
	}
	all := make([]store.TriggerFile, len(files))
	for i, f := range files {
		tf, ok := changed[f.FileID]
		if !ok {
			tf = store.TriggerFile{FileItem: f, OldKeepUntil: f.KeepUntil}
		}
		all[i] = tf
	}
	after := untilAfter(store.Trigger{}, true)
	needs := 0
	for _, f := range all {
		if after(f) == "needs a retention" {
			needs++
		}
	}
	return triggerRows(all, after), needs
}

func (e *env) triggerRemove(ctx context.Context, s *store.Store, name string, yes bool, today string) error {
	p, err := s.PreviewRemoveTrigger(ctx, name, today)
	if err != nil {
		return err
	}
	r := e.view
	t := p.From
	files := view.Plural(int64(p.Files), "file", "files")
	if p.Files > 0 {
		fs, err := s.TriggerFiles(ctx, t.Name, today)
		if err != nil {
			return err
		}
		rows, needs := removeRows(fs, p)
		var roots []string
		for _, f := range fs {
			roots = append(roots, f.RootPath)
		}
		r.Heading("Remove "+t.Name, view.Where{Roots: roots}, stateWord(t), files)
		list := func(max int) bool {
			r.Blank()
			m, text := view.Neutral, view.Plural(int64(len(rows)), "file would forget it:", "files would forget it:")
			if needs > 0 {
				m = view.Attention
				text = view.Plural(int64(len(rows)), "file would forget it,", "files would forget it,") + " " +
					view.Plural(int64(needs), "needing a retention again:", "needing a retention again:")
			}
			r.Note(m, text)
			r.Files(view.FileList{Columns: []view.Column{{Header: "trigger"}, {Header: "was"}, {Header: "until"}},
				Rows: rows, Max: max, More: "files", MoreOne: "file"})
			return max > 0 && len(rows) > max
		}
		max := r.Overview()
		if e.dryRun {
			max = 0
		}
		var relist func()
		if list(max) {
			relist = func() { list(0); r.Blank() }
		}
		question := fmt.Sprintf("Remove %s from %s", t.Name, files)
		if needs > 0 {
			question += fmt.Sprintf(", leaving %s without a retention", view.Count(int64(needs)))
		}
		ok, err := e.confirmChange(ctx, question+"?", yes, relist)
		if err != nil || !ok {
			return err
		}
	} else if e.dryRun {
		r.Heading("Remove "+t.Name, view.Where{}, stateWord(t), files)
		r.Blank()
		r.Next("Dry run: nothing changed.")
		return nil
	}
	if _, err := s.RemoveTrigger(ctx, t.Name, now()); err != nil {
		return err
	}
	if p.Files == 0 {
		r.Outcome("Removed", t.Name)
		return nil
	}
	r.Outcome("Done", "removed "+t.Name, files+" back to their retention")
	return nil
}
