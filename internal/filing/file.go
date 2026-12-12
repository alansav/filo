package filing

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Filing a file by its rule (docs/design/file-rules.md, "Filing"): what a rule gives a file waiting in an inbox, or
// what is still to settle about one filed with questions left; the questions it asks, and their answers.

// File is a file a rule files, or one it filed with questions left: what the rule gives it, the answers given, and
// what is still to ask.
type File struct {
	In   store.InboxFile  // the file as it is now
	Rule store.FilingRule // the rule that files it
	// Arrived is the file's path in the inbox, relative to its root: its name is the one the rule matched.
	Arrived string
	values  filetemplate.Values // read from the name it arrived with
	// waiting is nil for a file being filed, or the fields left waiting about one filed before: only they are
	// settled now.
	waiting []string
	// moved: a file filed before that is no longer where filing left it, so a rename or move waiting on its date is
	// not made.
	moved   bool
	answers map[string]string // each field answered, as checked
	skipped map[string]bool   // each field left waiting this run
}

// Fields asked, in the order they are asked: the date first, as a new name, a directory and a period may need it.
func fieldOrder(field string) int {
	switch {
	case field == store.QuestionFileDate:
		return 0
	case field == store.QuestionCovers:
		return 1
	case field == store.QuestionRetention:
		return 2
	case strings.HasPrefix(field, store.QuestionTag):
		return 3
	case field == store.QuestionRenameTo:
		return 4
	}
	return 5 // move to
}

func sortFields(fs []string) {
	slices.SortStableFunc(fs, func(a, b string) int {
		if c := fieldOrder(a) - fieldOrder(b); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
}

// considered reports whether field is one this filing settles: any for a file being filed, else one left waiting.
func (f *File) considered(field string) bool {
	return f.waiting == nil || slices.Contains(f.waiting, field)
}

// answered returns the answer to field, if it was answered.
func (f *File) answered(field string) (string, bool) {
	a, ok := f.answers[field]
	return a, ok
}

// Date is the date the file has once filed, YYYY-MM-DD: its own, from its name, or answered; "" while not known.
func (f *File) Date() string {
	switch {
	case f.In.FileDate != "":
		return f.In.FileDate
	case !f.considered(store.QuestionFileDate):
	case f.Rule.FileDate == store.FileDateFromName && f.values.HasDate:
		return f.values.Date.Format(time.DateOnly)
	case f.Rule.FileDate == store.Asked:
		a, _ := f.answered(store.QuestionFileDate)
		return a
	}
	return ""
}

// SetsDate reports whether filing sets the file's date: it has none, and the rule gives one.
func (f *File) SetsDate() bool { return f.In.FileDate == "" && f.Date() != "" }

// Covers is the cover filing gives the file: answered, when the rule asks it and the file has none.
func (f *File) Covers() covers.Cover {
	if f.In.Covered || f.Rule.Covers != store.Asked || !f.considered(store.QuestionCovers) {
		return covers.Cover{}
	}
	a, _ := f.answered(store.QuestionCovers)
	c, _ := covers.Parse(a) // checked when answered
	return c
}

// Retention is the retention filing gives the file (a policy's name, or one answered): "" when it has one already,
// the rule gives none, it waits for an answer, or it is a period with nothing to count from yet.
func (f *File) Retention() string {
	r, _ := f.retention()
	return r
}

// retention is Retention, and whether it waits: asked and not answered, or a period with no date and no cover.
func (f *File) retention() (string, bool) {
	if f.In.Policy != "" || f.In.OwnRetention || !f.considered(store.QuestionRetention) {
		return "", false
	}
	r, value := f.Rule.Policy, f.Rule.PolicyValue
	if r == store.Asked {
		a, ok := f.answered(store.QuestionRetention)
		if !ok {
			return "", true
		}
		r, value = a, f.answers[answeredValue]
	}
	if r != "" && store.IsPeriod(value) && f.Date() == "" && f.Covers().IsZero() {
		return "", true // a period counts from the date or the cover
	}
	return r, false
}

// answeredValue keeps, among the answers, the value of the policy answered for the retention (its own value when
// not a policy), so a period can be told.
const answeredValue = "\x00retention value"

// Tags is the tags filing adds: the rule's, each value filled from the name and the date, and each key asked that was
// answered; not one the file has already.
func (f *File) Tags() []tags.Tag {
	out, _ := f.tags()
	return out
}

// tags is Tags, and why each tag of the rule whose value cannot be filled, or is no tag once filled, is not given.
func (f *File) tags() ([]tags.Tag, []string) {
	var out []tags.Tag
	var unfit []string
	has := func(t tags.Tag) bool {
		return slices.ContainsFunc(f.In.Tags, func(o tags.Tag) bool {
			return o.Key == t.Key && tags.Fold(o.Value) == tags.Fold(t.Value)
		})
	}
	for _, rt := range f.Rule.Tags {
		field := store.QuestionTag + rt.Key
		v := rt.Value
		if v == store.Asked {
			a, ok := f.answered(field)
			if !ok || !f.considered(field) || f.hasKey(rt.Key) {
				continue
			}
			v = a
		} else if f.waiting != nil {
			continue // given when it was filed
		} else if filled, err := f.fill(v, filetemplate.ParseValue); err != nil {
			unfit = append(unfit, fmt.Sprintf("%s: %v", rt, err))
			continue
		} else {
			v = filled
		}
		t, err := tags.Parse(store.FilingTag{Key: rt.Key, Value: v}.String())
		switch {
		case err != nil:
			unfit = append(unfit, err.Error())
		case !has(t):
			out = append(out, t)
		}
	}
	return out, unfit
}

// hasKey reports whether the file has a tag with key.
func (f *File) hasKey(key string) bool {
	return slices.ContainsFunc(f.In.Tags, func(t tags.Tag) bool { return t.Key == key })
}

// Place is where the file goes: a directory relative to its root and a name; known false while either waits for an
// answer or the date.
func (f *File) Place() (dir, name string, known bool) {
	dir, dirKnown := f.part(store.QuestionMoveTo, f.Rule.MoveTo, relDir(f.In.Path), filetemplate.ParseDir)
	name, nameKnown := f.part(store.QuestionRenameTo, f.Rule.RenameTo, path.Base(f.In.Path), filetemplate.ParseName)
	return dir, name, dirKnown && nameKnown
}

// part works out the directory or the name: kept (now) when the rule leaves it or this filing does not settle it;
// answered when asked; else the rule's template filled from the name and the date.
func (f *File) part(field, rule, now string, parse func(string, filetemplate.Shape) (filetemplate.Template,
	error)) (string, bool) {
	if rule == "" || !f.considered(field) {
		return now, true
	}
	if rule == store.Asked {
		a, ok := f.answered(field)
		if !ok {
			return now, false
		}
		return a, true
	}
	if f.moved {
		return now, true // moved by hand since: its rename or move is dropped
	}
	out, err := f.fill(rule, parse)
	if err != nil {
		return now, false
	}
	return out, true
}

// fill fills a template of the rule from the name the file arrived with and its date.
func (f *File) fill(tpl string, parse func(string, filetemplate.Shape) (filetemplate.Template, error)) (string,
	error) {
	shape, err := filetemplate.ParseShape(f.Rule.Matches)
	if err != nil {
		return "", err
	}
	t, err := parse(tpl, shape)
	if err != nil {
		return "", err
	}
	v := f.values
	if d := f.Date(); d != "" {
		v.Date, _ = time.Parse(time.DateOnly, d)
		v.HasDate = true
	}
	return t.Fill(v)
}

// Asks is the fields the person is asked, in order: those the rule asks that the file has no value for and that are
// neither answered nor left waiting this run.
func (f *File) Asks() []string {
	var out []string
	for _, field := range f.Pending() {
		if !f.skipped[field] && f.asked(field) {
			out = append(out, field)
		}
	}
	return out
}

// asked reports whether the rule asks field for each file (it is not only waiting for the date).
func (f *File) asked(field string) bool {
	switch {
	case field == store.QuestionFileDate:
		return f.Rule.FileDate == store.Asked
	case field == store.QuestionCovers:
		return f.Rule.Covers == store.Asked
	case field == store.QuestionRetention:
		return f.Rule.Policy == store.Asked
	case field == store.QuestionRenameTo:
		return f.Rule.RenameTo == store.Asked
	case field == store.QuestionMoveTo:
		return f.Rule.MoveTo == store.Asked
	}
	return true // a tag's key, only ever asked
}

// Pending is the fields still to settle, in order: those asked and not answered, and those waiting for the date (a
// new name or directory filled from it, a period counted from it), and the new name and directory both while
// either waits. They are what waits as questions once filed.
func (f *File) Pending() []string {
	var out []string
	add := func(field string, waits bool) {
		if waits && f.considered(field) {
			out = append(out, field)
		}
	}
	_, dated := f.answered(store.QuestionFileDate)
	add(store.QuestionFileDate, f.Rule.FileDate == store.Asked && f.In.FileDate == "" && !dated)
	_, covered := f.answered(store.QuestionCovers)
	add(store.QuestionCovers, f.Rule.Covers == store.Asked && !f.In.Covered && !covered)
	_, waits := f.retention()
	add(store.QuestionRetention, waits)
	for _, rt := range f.Rule.Tags {
		field := store.QuestionTag + rt.Key
		_, ok := f.answered(field)
		add(field, rt.Value == store.Asked && !f.hasKey(rt.Key) && !ok)
	}
	// The file moves only once its new name and directory are both known, so either waiting keeps both waiting.
	if _, _, known := f.Place(); !known {
		add(store.QuestionRenameTo, f.Rule.RenameTo != "")
		add(store.QuestionMoveTo, f.Rule.MoveTo != "")
	}
	return out
}

// Skip leaves field waiting: it is not asked again this run.
func (f *File) Skip(field string) {
	if f.skipped == nil {
		f.skipped = map[string]bool{}
	}
	f.skipped[field] = true
}

// MovedByHand reports whether a file filed before is no longer where filing left it, so a rename or move waiting
// for its date is dropped.
func (f *File) MovedByHand() bool { return f.moved }

// Waiting is the fields that were left waiting about a file filed before; nil for a file being filed.
func (f *File) Waiting() []string { return f.waiting }

var (
	// ErrAnswer means an answer that is not a value of its field: each says what the field takes.
	ErrAnswer = errors.New("not an answer to this question")
)

// Answer checks text as the answer to field and keeps it: a date YYYY-MM-DD; a cover as covers.Parse reads one; a
// retention (a period, forever, a date or a policy's name, its value read from s); a tag's value; a name; a directory
// relative to the root, "." for the root itself.
func (f *File) Answer(ctx context.Context, s *store.Store, field, text string) error {
	text = strings.TrimSpace(text)
	refuse := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrAnswer, fmt.Sprintf(format, args...))
	}
	var value string
	switch {
	case field == store.QuestionFileDate:
		d, err := time.Parse(time.DateOnly, text)
		if err != nil {
			return refuse("%q is not a date: use YYYY-MM-DD, for example 2026-10-03", text)
		}
		value = d.Format(time.DateOnly)
	case field == store.QuestionCovers:
		c, err := covers.Parse(text)
		if err != nil || c.IsZero() {
			return refuse("%q is not a cover: use a day 2026-10-03, a month 2026-10, a year 2026, or two of them "+
				"joined by ..", text)
		}
		value = c.String()
	case field == store.QuestionRetention:
		r, retValue, err := readRetention(ctx, s, text)
		if err != nil {
			return refuse("%s", err)
		}
		if store.IsPeriod(retValue) && f.Date() == "" && f.Covers().IsZero() {
			return refuse("%s is a period, counted from the file's date or cover: it has neither", text)
		}
		value = r
		f.keep(answeredValue, retValue)
	case strings.HasPrefix(field, store.QuestionTag):
		key := strings.TrimPrefix(field, store.QuestionTag)
		t, err := tags.Parse(key + ":" + text)
		if err != nil || t.Key != key || t.Value == "" {
			return refuse("%q is not a value of %s", text, key)
		}
		value = t.Value
	case field == store.QuestionRenameTo:
		if text == "" || text == "." || text == ".." || strings.ContainsAny(text, "/\x00") {
			return refuse("%q is not a file name", text)
		}
		value = text
	case field == store.QuestionMoveTo:
		dir := strings.Trim(text, "/")
		if text == "." || text == "/" {
			dir = ""
		} else {
			for _, part := range strings.Split(dir, "/") {
				if part == "" || part == "." || part == ".." || strings.Contains(part, "\x00") {
					return refuse("%q is not a directory in the root: use a path such as received/2026, or . for "+
						"the root itself", text)
				}
			}
		}
		dirs, err := s.SyncedDirs(ctx)
		if err != nil {
			return err
		}
		if reach, sd := f.Rule.ReachTo(dirs, dir); reach == store.ReachLeaves {
			return refuse("%q is outside the synced directory %s, and its inbox is in it: on the other devices a "+
				"move out is a delete", text, sd.Abs())
		}
		value = dir
	default:
		return refuse("%s is not a field", field)
	}
	f.keep(field, value)
	return nil
}

func (f *File) keep(field, value string) {
	if f.answers == nil {
		f.answers = map[string]string{}
	}
	f.answers[field] = value
}

// readRetention reads a typed retention: a period, forever, a date or a policy's name; the retention as stored and
// its value (a policy's, "" for one with none yet or not there).
func readRetention(ctx context.Context, s *store.Store, text string) (string, string, error) {
	switch {
	case strings.EqualFold(text, store.Forever):
		return store.Forever, store.Forever, nil
	}
	if p, ok := store.NormalPeriod(text); ok {
		return p, p, nil
	}
	if d, err := time.Parse(time.DateOnly, text); err == nil {
		return d.Format(time.DateOnly), d.Format(time.DateOnly), nil
	}
	name, err := store.PolicyName(text)
	if err != nil {
		return "", "", fmt.Errorf("%q is not a retention: use a period such as 7y, 18m, 6w or 30d, forever, a "+
			"date YYYY-MM-DD, or a policy's name", text)
	}
	p, err := s.Policy(ctx, name)
	switch {
	case errors.Is(err, store.ErrNoPolicy):
		return name, "", nil // created with no value when it is set
	case err != nil:
		return "", "", err
	}
	return name, p.Value, nil
}

// relDir is the directory of rel ('/'-separated), "" for the root.
func relDir(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}

// NotFiled is a file a rule matches that is not filed, and why.
type NotFiled struct {
	In     store.InboxFile
	Rules  []store.FilingRule // the rules that match it
	Reason next.Reason
}

// fileFor matches a file's name against a rule: the File to file it, or why it is not filed (its date cannot be
// read, or it matches in more than one way).
func fileFor(in store.InboxFile, rule store.FilingRule, arrived string) (*File, next.Reason) {
	shape, err := filetemplate.ParseShape(rule.Matches)
	if err != nil {
		return nil, next.Because("the rule's matches cannot be read: ", err)
	}
	v, err := shape.Match(path.Base(arrived))
	switch {
	case errors.Is(err, filetemplate.ErrSplit):
		return nil, next.Text("its name matches the rule in more than one way, so where a part ends would be a guess")
	case errors.Is(err, filetemplate.ErrDate), errors.Is(err, filetemplate.ErrDateReadings):
		return nil, next.Text(err.Error())
	case err != nil:
		return nil, next.Because("its name no longer matches the rule: ", err)
	}
	return &File{In: in, Rule: rule, Arrived: arrived, values: v}, next.Reason{}
}
