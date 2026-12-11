package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/dispose"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// dispose is filo dispose [DIR]: it lists the deletion candidates, asks, and deletes the ones chosen, each after the
// check at the moment of deleting (docs/design/disposal.md).
func (e *env) dispose(ctx context.Context, dbBefore string, args []string) (retErr error) {
	fl := e.flags("dispose")
	db := dbFlag(fl, dbBefore)
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "dispose", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) > 1 {
		return usageError{"dispose takes at most one DIR"}
	}
	if err := checkTildes("DIR", pos...); err != nil {
		return err
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	// However the run ends, unless it failed, it ends by flagging the triggers due for review (docs/design/triggers.md,
	// "Reviewing a waiting trigger").
	defer func() {
		if retErr == nil || errors.Is(retErr, errReported) {
			if err := e.flagDueTriggers(context.WithoutCancel(ctx), s); err != nil {
				retErr = err
			}
		}
	}()
	f, where, err := filterFor(ctx, s, pos)
	if err != nil {
		return err
	}
	cands, err := s.Candidates(ctx, today(), f)
	if err != nil {
		return err
	}
	r := e.view
	if len(cands) == 0 {
		under := ""
		if f.RootID != 0 { // a DIR was given
			under = " under " + r.Tilde(filepath.Join(where.Roots[0], filepath.FromSlash(where.Under)))
		}
		r.Next("No files" + under + " are past their retention.")
		return nil
	}
	list := buildDeleteList(f, cands)
	if err := e.deleteOrigins(ctx, s, list, cands); err != nil {
		return err
	}
	// Ask only if both the question can be seen (stdout) and answered (stdin): with stdout in a file, the list and the
	// question would go there while filo waited on the keyboard.
	asking := !*yes && !e.dryRun && e.canPrompt()
	// The full list unless a question follows: with -y, or with no terminal to ask in, the output is the record.
	max := 0
	if asking {
		max = r.Overview()
	}
	cut := list.draw(r, max)

	if e.dryRun {
		r.Next("Dry run: nothing deleted.")
		return nil
	}
	selecting := false
	var pr *prompter
	if !*yes {
		if !asking {
			r.Next("Nothing deleted: there is no terminal to ask in (filo asks only when both the question and your " +
				"answer are in a terminal). Run filo dispose in a terminal, or pass -y to delete them all.")
			return nil
		}
		pr = newPrompter(e.stdin)
		pr.end, pr.check = r.Blank, e.outputErr
		defer pr.close()
		total := len(cands)
		if total == 1 {
			deleteIt, err := e.askOneFile(ctx, pr, s, cands[0])
			if err != nil || !deleteIt {
				return err
			}
		}
		yesNo := []view.Choice{{Key: "y", Word: "yes"}, {Key: "n", Word: "no"}}
	ask:
		for total > 1 {
			// l only for a cut list: otherwise every file is on screen already (docs/design/disposal.md).
			choices := []view.Choice{{Key: "a", Word: "all"}, {Key: "s", Word: "select"}, {Key: "n", Word: "none"}}
			question := "Delete %c " + view.Count(int64(total)) + ", %c one by one, or %c?"
			if cut {
				choices = slices.Insert(choices, 2, view.Choice{Key: "l", Word: "list"})
				question = "Delete %c " + view.Count(int64(total)) + ", %c one by one, %c every file, or %c?"
			}
			key, err := e.askChoice(ctx, pr, question, choices, "n")
			if err != nil {
				return interrupted(err)
			}
			switch key {
			case "a":
				if !cut {
					break ask
				}
				// Everything deleted is on screen right before the last question (docs/design/terminal-output.md).
				r.Blank()
				list.draw(r, 0)
				sure, err := e.askConfirm(ctx, pr, fmt.Sprintf("Delete these %s?", view.Plural(int64(total), "file",
					"files")), yesNo)
				if err != nil {
					return interrupted(err)
				}
				if sure != "y" {
					r.Next("Nothing deleted.")
					return nil
				}
				break ask
			case "s":
				selecting = true
				break ask
			case "l":
				r.Blank()
				cut = list.draw(r, 0)
			default:
				r.Next("Nothing deleted.")
				return nil
			}
		}
		r.Blank()
	}

	run := s.BeginDeleteRun(now())
	d := dispose.New(run, now)
	type skipped struct {
		root, rel string
		reason    view.Reason
		failed    bool // could not be read or deleted: a failure, not a skip
	}
	var (
		deleted, renewed, left int
		freed                  int64
		skips                  []skipped
		failed                 bool
		runErr                 error
	)
	total := len(cands)
	n := 0 // files gone through, for (n/total)

files:
	for i, c := range cands {
		n++
		if selecting {
			if n > 1 {
				r.Blank()
			}
			r.Item(n, total, "past its retention", "until "+c.KeepUntil, report.Size(c.Size))
			r.ItemPath("", c.RootPath, c.Path, "")
			act, err := e.choose(ctx, pr, choice{view.Choice{Key: "r", Word: "retention", Label: "new retention"},
				actRetention,
				func() (bool, error) { return e.askRetention(ctx, pr, s, c) }})
			if err != nil {
				runErr = err
				left += len(cands) - i
				break
			}
			switch act {
			case actRetention:
				renewed++
				continue
			case actSkip:
				left++
				r.Result(view.Neutral, "skipped")
				continue
			case actQuit:
				left += len(cands) - i
				break files
			}
		}
		var o dispose.Outcome
		err := e.outputErr() // never delete once output has failed: what is deleted must have been shown
		if err == nil {
			o, err = d.Delete(ctx, c)
		}
		if o.Deleted {
			deleted++
			freed += fileBytes(c)
		} else if err == nil {
			skips = append(skips, skipped{c.RootPath, c.Path, reasonOf(o.Reason), o.Failed})
			failed = failed || o.Failed
		}
		if selecting && err == nil {
			switch {
			case o.Deleted:
				r.Result(view.Done, "deleted")
			case o.Failed:
				r.ResultWhy(view.Refused, "not deleted", reasonOf(o.Reason))
			default:
				r.ResultWhy(view.Attention, "not deleted", reasonOf(o.Reason))
			}
		}
		if err != nil {
			runErr = err
			left += len(cands) - i // this file and the rest
			if o.Deleted {
				left--
			}
			break
		}
	}
	removed, problems := d.PruneDirs()
	finishErr := run.Finish(context.WithoutCancel(ctx), now())
	spent, spentErr := run.RemoveSpentTriggers(context.WithoutCancel(ctx), now())
	finishErr = errors.Join(finishErr, spentErr)

	if selecting {
		r.Blank()
	}
	facts := []string{"deleted " + view.Plural(int64(deleted), "file", "files"), "freed " + report.Size(freed)}
	if len(removed) > 0 {
		facts = append(facts, "removed "+view.Plural(int64(len(removed)), "empty directory", "empty directories"))
	}
	r.Outcome("Done", facts...)
	showSpentTriggers(r, spent)
	if len(skips) > 0 {
		ps := make([]view.Problem, len(skips))
		for i, sk := range skips {
			ps[i] = view.Problem{Root: sk.root, Rel: sk.rel, Reason: sk.reason, Failed: sk.failed}
		}
		r.Blank()
		r.Problems(fmt.Sprintf("Skipped %s: nothing was changed", view.Count(int64(len(skips)))), view.Attention,
			ps)
	}
	if len(problems) > 0 {
		ps := make([]view.Problem, len(problems))
		for i, p := range problems {
			ps[i] = view.Problem{Reason: reasonOf(p), Failed: true}
		}
		r.Blank()
		r.Problems(fmt.Sprintf("Directories not removed: %s", view.Count(int64(len(problems)))), view.Attention, ps)
	}
	if renewed > 0 || left > 0 {
		r.Blank()
	}
	if renewed > 0 {
		r.Count(view.Neutral, view.Plural(int64(renewed), "file", "files")+" given a new retention")
	}
	if left > 0 {
		r.Count(view.Neutral, view.Plural(int64(left), "file", "files")+" left for later")
	}

	switch {
	case runErr != nil:
		return interrupted(runErr)
	case finishErr != nil:
		return finishErr
	case failed || len(problems) > 0:
		return errReported
	}
	return nil
}

// askOneFile asks what to do with the one file past its retention: delete it (true), give it a new retention at
// once, as select mode does, or leave it (docs/design/disposal.md). A blank retention asks the question again.
func (e *env) askOneFile(ctx context.Context, pr *prompter, s *store.Store, c store.Candidate) (bool, error) {
	r := e.view
	choices := []view.Choice{{Key: "d", Word: "delete"}, {Key: "r", Word: "retention"}, {Key: "n", Word: "neither"}}
	for {
		key, err := e.askChoice(ctx, pr, "%c it, give it a new %c, or %c?", choices, "n")
		if err != nil {
			return false, interrupted(err)
		}
		switch key {
		case "d":
			return true, nil
		case "r":
			done, err := e.askRetention(ctx, pr, s, c)
			if err != nil {
				return false, interrupted(err)
			}
			if done {
				r.Blank()
				r.Count(view.Neutral, "1 file given a new retention")
				return false, nil
			}
		default:
			r.Next("Nothing deleted.")
			return false, nil
		}
	}
}

// fileBytes is the space a candidate takes: its size if it is a regular file.
func fileBytes(c store.Candidate) int64 {
	if c.Kind == "file" {
		return c.Size
	}
	return 0
}

// interrupted words a cancelled run; other errors pass through.
func interrupted(err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.New("interrupted; everything deleted so far is recorded")
	}
	return err
}

type action int

const (
	actDelete action = iota
	actRetention
	actSkip
	actQuit
)

// choice is select mode's answer besides delete, skip and quit: a new retention for a file past its retention. do
// carries it out at once; false (no error) asks again.
type choice struct {
	view.Choice
	act action
	do  func() (bool, error)
}

// choose asks what to do with one item in select mode, until the answer is one of delete, extra, skip or quit. The
// end of input is quit.
func (e *env) choose(ctx context.Context, pr *prompter, extra choice) (action, error) {
	choices := []view.Choice{{Key: "d", Word: "delete", Label: "delete"}, extra.Choice,
		{Key: "s", Word: "skip", Label: "skip"}, {Key: "q", Word: "quit", Label: "quit"}}
	for {
		ans, ok, err := pr.ask(ctx, func() { e.view.Choose(choices) })
		if err != nil {
			return actQuit, err
		}
		if !ok {
			return actQuit, nil
		}
		key, known := view.Pick(ans, choices, "")
		switch {
		case !known || key == "":
			e.view.Again(choices)
		case key == "d":
			return actDelete, nil
		case key == "s":
			return actSkip, nil
		case key == "q":
			return actQuit, nil
		default:
			done, err := extra.do()
			if err != nil || done {
				return extra.act, err
			}
		}
	}
}

// askRetention asks for a new retention until one is valid, and saves it. A blank answer goes back.
func (e *env) askRetention(ctx context.Context, pr *prompter, s *store.Store, c store.Candidate) (bool, error) {
	r := e.view
	question := "new retention: a period from file_date " + c.FileDate + " (such as 7y), forever, YYYY-MM-DD, or a " +
		"policy; blank to go back"
	switch from := c.CoversTo; {
	case from == covers.OpenEnd: // a period gives no date while the cover has no end: the file would have no end
		question = "new retention: forever, YYYY-MM-DD, a policy, or a period (such as 7y) from the end of its " +
			"cover " + c.Cover().String() + ", which has none yet; blank to go back"
	case from != "" && from > c.FileDate:
		question = "new retention: a period from the end of its cover " + c.Cover().String() + " (such as 7y), " +
			"forever, YYYY-MM-DD, or a policy; blank to go back"
	case c.FileDate == "":
		question = "new retention: forever, YYYY-MM-DD or a policy (a period needs a file_date, which this file has " +
			"not got); blank to go back"
	}
	for {
		ans, ok, err := pr.ask(ctx, func() { r.AskText(question) })
		if err != nil || !ok || ans == "" {
			return false, err
		}
		rt, err := retention.ParseRetention(ans)
		if err != nil {
			r.Result(view.Refused, fmt.Sprintf("%q is not a retention: use a period such as 7y, 18m, 6w or 30d, "+
				"forever, a date YYYY-MM-DD, or a policy name (letters, digits, - and _)", ans))
			continue
		}
		if !store.IsPolicyRef(rt) {
			if _, err := store.KeepUntilCovered(c.FileDate, c.CoversTo, rt); err != nil {
				r.Result(view.Refused, errText(err))
				continue
			}
		}
		set, err := s.SetRetention(ctx, c.FileID, rt, now())
		var needs store.NeedsFileDateError
		if errors.Is(err, store.ErrNoPolicy) || errors.As(err, &needs) {
			// An unknown policy (this prompt does not create one), or a period policy with no file_date. Any other
			// error is the register's, and ends the command.
			r.Result(view.Refused, errText(err))
			continue
		}
		if err != nil {
			return false, err
		}
		keep := set.KeepUntil
		switch {
		case set.NoEnd():
			r.Result(view.Done, "no end: its cover is still open, so its "+set.Value+" counts from when it is "+
				"closed")
		case keep == "":
			r.Result(view.Attention, "on policy "+rt+", which has no value yet: the file needs a retention until it "+
				"gets one (filo retention set "+rt+" VALUE)")
		case keep != store.Forever && keep <= today():
			r.Result(view.Attention, "kept until "+keep+"; that is still past, so it will be listed again")
		default:
			r.Result(view.Done, "kept until "+keep)
		}
		return true, nil
	}
}

// deleteList is what filo dispose is about to delete, worked out once and drawn as often as needed: first as an
// overview, again in full for l or before a cut list's a.
type deleteList struct {
	f       store.Filter
	roots   []string       // the root of each file (Heading shows each once)
	expired []view.FileRow // past their retention
	exBytes int64
	// devices says, for the synced directories the files are in, when each other device was last seen there: what
	// it decided since is not known here (docs/design/sharing.md, Timing).
	devices []string
}

// buildDeleteList gathers the candidates past their retention.
func buildDeleteList(f store.Filter, cands []store.Candidate) *deleteList {
	l := &deleteList{f: f}
	for _, c := range cands {
		l.roots = append(l.roots, c.RootPath)
		l.exBytes += fileBytes(c)
		l.expired = append(l.expired, view.FileRow{Root: c.RootPath, Rel: c.Path,
			Cells: []string{c.KeepUntil, report.Size(c.Size)}})
	}
	return l
}

// draw writes the list. max > 0 shows that many entries and "… N more"; it reports whether anything was left out.
func (l *deleteList) draw(r *view.Renderer, max int) (cut bool) {
	r.Heading("Ready to delete", view.Where{Roots: l.roots, Under: l.f.Scope},
		view.Plural(int64(len(l.expired)), "file", "files"), report.Size(l.exBytes))
	r.Blank()
	r.Section("Past their retention", view.Plural(int64(len(l.expired)), "file", "files"), report.Size(l.exBytes))
	r.Files(view.FileList{Columns: []view.Column{{Header: "until"}, {Header: "size", Right: true}},
		Rows: l.expired, ByRoot: true, Max: max, More: "files", MoreOne: "file"})
	for _, d := range l.devices {
		r.Count(view.Neutral, d)
	}
	r.Blank()
	return max > 0 && len(l.expired) > max
}

// prompter asks questions on standard input. Each read runs in a goroutine, so Ctrl-C (a cancelled context) ends a
// wait for an answer.
type prompter struct {
	req   chan struct{}
	res   chan answer
	end   func()       // ends the question's line when no answer will be written after it
	check func() error // the output's first write error: a question that could not be shown is not asked
}

type answer struct {
	text string
	ok   bool // false at end of input
}

func newPrompter(in io.Reader) *prompter {
	p := &prompter{req: make(chan struct{}), res: make(chan answer, 1)}
	go func() {
		br := bufio.NewReader(in)
		for range p.req {
			line, err := br.ReadString('\n')
			if err != nil && line == "" {
				p.res <- answer{}
				continue
			}
			p.res <- answer{strings.TrimSpace(line), true}
		}
	}()
	return p
}

// close stops the reader once its current read, if any, returns.
func (p *prompter) close() { close(p.req) }

// ask shows the question (with show) and returns the answer, trimmed. ok is false at end of input. If the question
// could not be written (check reports an output error), it is not asked: the error is returned, so nothing is done
// on an answer to a question nobody saw.
func (p *prompter) ask(ctx context.Context, show func()) (string, bool, error) {
	show()
	if p.check != nil {
		if err := p.check(); err != nil {
			return "", false, err
		}
	}
	select {
	case p.req <- struct{}{}:
	case <-ctx.Done():
		p.newline()
		return "", false, ctx.Err()
	}
	select {
	case a := <-p.res:
		if !a.ok {
			p.newline()
		}
		return a.text, a.ok, nil
	case <-ctx.Done():
		p.newline()
		return "", false, ctx.Err()
	}
}

func (p *prompter) newline() {
	if p.end != nil {
		p.end()
	}
}

// deleteOrigins notes on the list where a retention came from when another device sharing the file's synced
// directory decided it, and when each other device was last seen in the synced directories the files are in (see
// share.Origins, from the import at open).
func (e *env) deleteOrigins(ctx context.Context, s *store.Store, l *deleteList, cands []store.Candidate) error {
	from, unknown, err := share.Origins(ctx, s, e.imported, cands)
	if err != nil {
		return err
	}
	for i, f := range from {
		if f.Dev != "" {
			l.expired[i].Note = "retention from " + f.Device + ", " + shortTime(f.Decided)
		}
	}
	now := now()
	for _, u := range unknown {
		when := "never seen there"
		if u.Known {
			when = "last seen there " + ago(now.Sub(u.Seen))
		}
		l.devices = append(l.devices, fmt.Sprintf("%s %s in %s: what it decided since is not known here",
			u.Device, when, e.view.Tilde(u.Dir.Abs())))
	}
	return nil
}

// ago says how long ago a duration was, roughly: "within the hour", "3 hours ago", "12 days ago".
func ago(d time.Duration) string {
	if d < time.Hour {
		return "within the hour"
	}
	return howLong(d) + " ago"
}

// howLong is a duration, roughly: "3 hours", "12 days".
func howLong(d time.Duration) string {
	if d < 48*time.Hour {
		return view.Plural(int64(d/time.Hour), "hour", "hours")
	}
	return view.Plural(int64(d/(24*time.Hour)), "day", "days")
}
