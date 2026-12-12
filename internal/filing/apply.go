package filing

import (
	"context"
	"fmt"
	"path"
	"slices"
	"time"

	"github.com/alansav/filo/internal/dispose"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Filer files files and settles the questions left about them, in one run: it renames and moves them through
// internal/dispose (checked as filo update's are, never over a file, and only a file still as the last scan saw it),
// records each move straight after, then sets what the rule gives the file and records it filed.
type Filer struct {
	s     *store.Store
	run   *store.RenameRun
	mover *dispose.Mover
	now   func() time.Time
	today string
}

// NewFiler starts a filing run; Finish ends it. today is the local date, YYYY-MM-DD.
func NewFiler(s *store.Store, now func() time.Time, today string) *Filer {
	run := s.BeginRenameRun(now())
	return &Filer{s: s, run: run, mover: dispose.NewMover(run.Filing(), now), now: now, today: today}
}

// Finish finishes the run's record.
func (fl *Filer) Finish(ctx context.Context) error {
	return fl.run.Finish(context.WithoutCancel(ctx), fl.now())
}

// Outcome is what filing a file, or settling its questions, did.
type Outcome struct {
	RootPath string
	From, To string // its path before and after, relative to the root; the same when it stayed
	Made     []string
	// NotFiled says why nothing was done: its new path refused, or it changed since the last scan (Failed: something a
	// scan does not change).
	NotFiled next.Reason
	Failed   bool
	Set      bool           // its date, retention or cover was set
	Refused  next.Reason    // why they could not be set (then none was)
	Tagged   []tags.Tag     // the tags added
	Misfits  []store.Misfit // the tags not given, and why
	Waiting  []string       // the fields left waiting
	Dropped  bool           // a rename or move waiting for the date was dropped: the file was moved by hand
	Settled  []string       // a file filed before: the questions settled now
	Policies []string       // the policies created with no value
	Past     []store.Past   // now past its keep-until date
}

// Moved reports whether the file was renamed or moved.
func (o Outcome) Moved() bool { return o.To != o.From }

// File files f, or settles the questions left about it (f from Plan.Waiting): it moves it if its new place is known
// and differs, then sets its date, retention and cover, adds its tags, and records it filed with the questions left
// (or removes those settled, recording it filed again where it is now if that moved it). A move refused or not made does nothing else, and is the outcome's NotFiled. The error
// is for a cancelled run or a register that could not be written.
func (fl *Filer) File(ctx context.Context, f *File) (Outcome, error) {
	o := Outcome{RootPath: f.In.RootPath, From: f.In.Path, To: f.In.Path}
	if err := ctx.Err(); err != nil {
		return o, err
	}
	if dir, name, known := f.Place(); known && path.Join(dir, name) != f.In.Path {
		rn, why, err := fl.s.FilingMove(ctx, f.In.FileID, dir, name, dispose.CheckPath)
		if err != nil {
			return o, err
		}
		if why.Text != "" {
			o.NotFiled, o.Failed = why, true
			return o, nil
		}
		if rn != nil {
			mo, err := fl.mover.Move(ctx, *rn)
			o.Made = mo.Made
			if mo.Done {
				o.To = rn.NewPath()
				f.In.Path = o.To
			}
			if err != nil {
				return o, err
			}
			if !mo.Done {
				o.NotFiled, o.Failed = mo.Reason, mo.Failed
				return o, nil
			}
		}
	}
	// What follows is recorded whatever happens to ctx now: the file is filed, and its record must follow it.
	ctx = context.WithoutCancel(ctx)
	if err := fl.setValues(ctx, f, &o); err != nil {
		return o, err
	}
	if err := fl.addTags(ctx, f, &o); err != nil {
		return o, err
	}
	o.Waiting = f.Pending()
	if f.waiting == nil {
		if err := fl.run.Filed(ctx, f.In.FileID, f.In.RootID, f.Arrived, f.In.Path, f.Rule, o.Waiting,
			fl.now()); err != nil {
			return o, fmt.Errorf("record %s as filed: %w", f.In.Path, err)
		}
		return o, nil
	}
	for _, field := range f.waiting {
		if !slices.Contains(o.Waiting, field) {
			o.Settled = append(o.Settled, field)
		}
	}
	if o.Moved() {
		// Filed where it is now, so the next run does not take the move for one made by hand.
		if err := fl.run.Filed(ctx, f.In.FileID, f.In.RootID, f.Arrived, f.In.Path, f.Rule, nil,
			fl.now()); err != nil {
			return o, fmt.Errorf("record %s as filed: %w", f.In.Path, err)
		}
	}
	o.Dropped = f.moved && slices.ContainsFunc(o.Settled, func(field string) bool {
		return (field == store.QuestionRenameTo && f.Rule.RenameTo != store.Asked) ||
			(field == store.QuestionMoveTo && f.Rule.MoveTo != store.Asked)
	})
	if _, err := fl.s.RemoveFilingQuestions(ctx, f.In.FileID, o.Settled, fl.now()); err != nil {
		return o, err
	}
	return o, nil
}

// setValues sets the file's date, retention and cover, those filing gives it.
func (fl *Filer) setValues(ctx context.Context, f *File, o *Outcome) error {
	var v store.SetValues
	if f.SetsDate() {
		v.FileDate, v.SetFileDate = f.Date(), true
	}
	if r := f.Retention(); r != "" {
		v.Retention, v.SetRetention = r, true
	}
	if c := f.Covers(); !c.IsZero() {
		v.Covers, v.SetCovers = c, true
	}
	if !v.SetFileDate && !v.SetRetention && !v.SetCovers {
		return nil
	}
	res, err := fl.s.SetFiles(ctx, []int64{f.In.FileID}, v, fl.now(), fl.today, store.SetOptions{Command: setCommand})
	if err != nil {
		return fmt.Errorf("set what %s is filed with: %w", f.In.Path, err)
	}
	if len(res.Refusals) > 0 {
		o.Refused = res.Refusals[0].Reason
		return nil
	}
	o.Set, o.Policies, o.Past = res.Applied, res.NewPolicies, res.NowPast
	if res.Applied {
		f.In.FileDate = v.FileDate
		if v.SetRetention {
			f.In.Policy = v.Retention // has a retention now: not given again
		}
		f.In.Covered = f.In.Covered || v.SetCovers
	}
	return nil
}

// setCommand is the command filing's changes are recorded under (a review batch's command).
const setCommand = "filing"

// addTags adds the tags filing gives the file; one its key's definition will not take is left out, with why.
func (fl *Filer) addTags(ctx context.Context, f *File, o *Outcome) error {
	add, unfit := f.tags()
	for _, why := range unfit {
		o.Misfits = append(o.Misfits, store.Misfit{FileID: f.In.FileID, Why: why})
	}
	if len(add) == 0 {
		return nil
	}
	misfits, err := fl.s.CheckTags(ctx, []int64{f.In.FileID}, add)
	if err != nil {
		return err
	}
	if len(misfits) > 0 {
		var fit []tags.Tag
		for _, t := range add { // one at a time, to tell which do not fit
			ms, err := fl.s.CheckTags(ctx, []int64{f.In.FileID}, []tags.Tag{t})
			if err != nil {
				return err
			}
			if len(ms) == 0 {
				fit = append(fit, t)
			}
		}
		o.Misfits, add = append(o.Misfits, misfits...), fit
	}
	if len(add) == 0 {
		return nil
	}
	res, err := fl.s.TagFiles(ctx, []int64{f.In.FileID}, add, fl.now())
	if err != nil {
		return fmt.Errorf("tag %s: %w", f.In.Path, err)
	}
	if len(res.Misfits) > 0 {
		o.Misfits = append(o.Misfits, res.Misfits...)
		return nil
	}
	o.Tagged = add
	f.In.Tags = append(f.In.Tags, add...)
	return nil
}

// DropGone removes the questions about a file no longer present (q, from Plan.Gone): there is nothing to settle.
func (fl *Filer) DropGone(ctx context.Context, q store.FilingQuestion) error {
	qs, err := fl.s.FilingQuestions(ctx)
	if err != nil {
		return err
	}
	var fields []string
	for _, x := range qs {
		if x.FileID == q.FileID {
			fields = append(fields, x.Field)
		}
	}
	_, err = fl.s.RemoveFilingQuestions(ctx, q.FileID, fields, fl.now())
	return err
}
