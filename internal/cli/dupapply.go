package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/alansav/filo/internal/dispose"
	"github.com/alansav/filo/internal/duplicates"
	"github.com/alansav/filo/internal/export"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// applyDuplicates carries out a duplicates CSV (docs/design/duplicates.md, filo duplicates apply FILE.csv): it reads
// it, checks each decided group against the disk, lists what it will and will not do, asks, and carries it out a group
// at a time, each with the check at the moment of deleting.
func (e *env) applyDuplicates(ctx context.Context, s *store.Store, csvPath string, yes bool) error {
	data, err := sheet.ReadFile(csvPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", csvPath, err)
	}
	// A CSV from another device is refused as such first, whatever else is wrong with it.
	foreign, noDevice, err := export.CheckDevice(ctx, s, csvPath, data)
	if err != nil {
		return err
	}
	if foreign != nil {
		return foreign
	}
	parsed, err := duplicates.ParseCSV(data)
	if err != nil {
		return fmt.Errorf("%s: %w", csvPath, err)
	}
	if noDevice {
		return export.NotThisDevice(csvPath)
	}
	checked, err := duplicates.Check(ctx, s, parsed)
	if err != nil {
		return err
	}

	r := e.view
	l := &dupList{csv: filepath.Base(csvPath), Checked: checked}
	asking := !yes && !e.dryRun && e.canPrompt()
	max := 0
	if asking {
		max = r.Overview()
	}
	cut := l.draw(r, max)
	refused := l.Count(duplicates.JobRefused) > 0 || len(l.Problems) > 0
	nDel, nRec := l.ToDo()
	// Nothing done: still exit 1 if the CSV refused anything, however the run ends.
	nothing := func(line string) error {
		r.Next(line)
		if refused {
			return errReported
		}
		return nil
	}
	if nDel == 0 && nRec == 0 {
		return nothing("Nothing to do.")
	}

	if e.dryRun {
		return nothing("Dry run: nothing deleted or recorded.")
	}
	selecting := false
	var pr *prompter
	if !yes {
		if !asking {
			return nothing("Nothing deleted: there is no terminal to ask in (filo asks only when both the question " +
				"and your answer are in a terminal). Run filo duplicates apply in a terminal, or pass -y to do all of it.")
		}
		pr = newPrompter(e.stdin)
		pr.end, pr.check = r.Blank, e.outputErr
		defer pr.close()
		var parts []string
		if nDel > 0 {
			parts = append(parts, "Delete "+view.Plural(int64(nDel), "copy", "copies"))
		}
		if nRec > 0 {
			rec := view.Plural(int64(nRec), "decision", "decisions")
			if nDel > 0 {
				parts = append(parts, "record "+rec)
			} else {
				parts = append(parts, "Record "+rec)
			}
		}
		effect := strings.Join(parts, " and ")
	ask:
		for {
			// l only for a cut list: otherwise every group is on screen already (docs/design/duplicates.md).
			question := effect + ": %c, %c group by group, or %c?"
			choices := []view.Choice{{Key: "y", Word: "yes"}, {Key: "s", Word: "select"}, {Key: "n", Word: "no"}}
			if cut {
				question = effect + ": %c, %c group by group, %c every group, or %c?"
				choices = slices.Insert(choices, 2, view.Choice{Key: "l", Word: "list"})
			}
			key, err := e.askChoice(ctx, pr, question, choices, "n")
			if err != nil {
				return interrupted(err)
			}
			switch key {
			case "y":
				if !cut {
					break ask
				}
				// Everything deleted is on screen right before the last question (docs/design/terminal-output.md).
				r.Blank()
				l.draw(r, 0)
				sure, err := e.askConfirm(ctx, pr, effect+"?", []view.Choice{{Key: "y", Word: "yes"},
					{Key: "n", Word: "no"}})
				if err != nil {
					return interrupted(err)
				}
				if sure != "y" {
					return nothing("Nothing deleted.")
				}
				break ask
			case "s":
				selecting = true
				break ask
			case "l":
				r.Blank()
				cut = l.draw(r, 0)
			default:
				return nothing("Nothing deleted.")
			}
		}
		r.Blank()
	}

	run := s.BeginDeleteRun(now())
	d := dispose.New(run, now)
	var (
		deleted, recorded, left int
		freed                   int64
		skips                   []view.Problem
		failed                  bool
		runErr                  error
	)
	var todo []*duplicates.Job
	for _, j := range l.Jobs {
		if j.State == duplicates.JobDelete || j.State == duplicates.JobRecord {
			todo = append(todo, j)
		}
	}
	choices := []view.Choice{{Key: "d", Word: "do", Label: "do it"}, {Key: "s", Word: "skip", Label: "skip"},
		{Key: "q", Word: "quit", Label: "quit"}}
groups:
	for i, j := range todo {
		if selecting {
			if i > 0 {
				r.Blank()
			}
			r.Item(i+1, len(todo), j.Name, report.Size(j.Size)+" each")
			for _, c := range j.Keep {
				r.ItemPath("keep", c.RootPath, c.Path, duplicates.KeepNote(c.Candidate))
				r.ItemTakes(tagWords(j.Takes[c.FileID]))
			}
			for _, c := range j.Delete {
				r.ItemPath("delete", c.RootPath, c.Path, duplicates.KeepNote(c.Candidate))
			}
			if j.Always {
				r.ItemPath("always", j.Keep[0].RootPath, j.Keep[0].Path, view.Plural(int64(len(j.Keep)), "copy",
					"copies"))
			}
			key := ""
			for key == "" {
				ans, ok, err := pr.ask(ctx, func() { r.Choose(choices) })
				if err != nil {
					runErr = err
					left += len(todo) - i
					break groups
				}
				if !ok {
					key = "q"
					break
				}
				k, known := view.Pick(ans, choices, "")
				if !known || k == "" {
					r.Again(choices)
					continue
				}
				key = k
			}
			switch key {
			case "s":
				left++
				r.Result(view.Neutral, "skipped")
				continue
			case "q":
				left += len(todo) - i
				break groups
			}
		}
		if err := e.outputErr(); err != nil { // never act once output has failed: what is done must have been shown
			runErr = err
			left += len(todo) - i
			break
		}
		res, err := duplicates.CarryOut(ctx, s, d, j, now)
		deleted += res.Deleted
		freed += res.Freed
		if res.Recorded {
			recorded++
		}
		for _, sk := range res.Skips {
			skips = append(skips, view.Problem{Group: int(j.Key.Group), Root: sk.Root, Rel: sk.Rel, Reason: reasonOf(sk.Reason),
				Failed: sk.Failed})
			failed = failed || sk.Failed
		}
		if selecting && err == nil {
			showResult(res, r)
		}
		if err != nil {
			runErr = err
			left += len(todo) - i - 1
			break
		}
	}
	removed, prob := d.PruneDirs()
	finishErr := run.Finish(context.WithoutCancel(ctx), now())
	spent, spentErr := run.RemoveSpentTriggers(context.WithoutCancel(ctx), now())
	finishErr = errors.Join(finishErr, spentErr)

	if selecting {
		r.Blank()
	}
	facts := []string{"deleted " + view.Plural(int64(deleted), "copy", "copies"), "freed " + report.Size(freed)}
	if recorded > 0 {
		facts = append(facts, "recorded "+view.Plural(int64(recorded), "decision", "decisions"))
	}
	if took := run.TookTags(); took > 0 {
		facts = append(facts, view.Plural(int64(took), "copy kept took tags", "copies kept took tags"))
	}
	if len(removed) > 0 {
		facts = append(facts, "removed "+view.Plural(int64(len(removed)), "empty directory", "empty directories"))
	}
	r.Outcome("Done", facts...)
	showSpentTriggers(r, spent)
	if len(skips) > 0 {
		r.Blank()
		r.Problems(fmt.Sprintf("Skipped %s: nothing was changed", view.Count(int64(len(skips)))), view.Attention,
			skips)
	}
	if len(prob) > 0 {
		ps := make([]view.Problem, len(prob))
		for i, p := range prob {
			ps[i] = view.Problem{Reason: reasonOf(p), Failed: true}
		}
		r.Blank()
		r.Problems(fmt.Sprintf("Directories not removed: %s", view.Count(int64(len(prob)))), view.Attention, ps)
	}
	if left > 0 {
		r.Blank()
		r.Count(view.Neutral, view.Plural(int64(left), "group", "groups")+" left for later")
	}
	switch {
	case runErr != nil:
		return interrupted(runErr)
	case finishErr != nil:
		return finishErr
	case failed || len(prob) > 0 || refused:
		return errReported
	}
	return nil
}

// dupList is what filo duplicates apply FILE will and will not do, drawn as an overview, and again in full for l.
type dupList struct {
	csv string
	duplicates.Checked
}

// draw writes the list (docs/design/terminal-output.md: "Will delete", "Will record", "Won't touch"). max > 0 shows
// that many groups to delete and "… N more groups"; it reports whether any were left out.
func (l *dupList) draw(r *view.Renderer, max int) (cut bool) {
	var roots []string
	for _, j := range l.Jobs {
		roots = append(roots, j.Roots...)
	}
	ex := "export "
	if len(l.Exports) > 1 {
		ex = "exports "
	}
	var exs []string
	for _, id := range l.Exports {
		exs = append(exs, "#"+strconv.FormatInt(id, 10))
	}
	r.Heading("Duplicates", view.Where{Roots: roots}, l.csv, ex+strings.Join(exs, ", "),
		view.Plural(int64(len(l.Jobs)), "group", "groups"))

	var groups []view.DupGroup
	var delGroups, delCopies int
	var bytes int64
	for _, j := range l.Jobs {
		if j.State != duplicates.JobDelete {
			continue
		}
		g := view.DupGroup{Name: j.Name, Each: report.Size(j.Size)}
		for _, c := range j.Keep {
			g.Keep = append(g.Keep, view.Copy{Root: c.RootPath, Rel: c.Path, Note: duplicates.KeepNote(c.Candidate),
				Takes: tagWords(j.Takes[c.FileID])})
		}
		for _, c := range j.Delete {
			g.Delete = append(g.Delete, view.Copy{Root: c.RootPath, Rel: c.Path, Note: duplicates.KeepNote(c.Candidate),
				Symlinks: l.Links[c.AbsPath()]})
			bytes += c.Size
		}
		delGroups++
		delCopies += len(j.Delete)
		groups = append(groups, g)
	}
	if len(groups) > 0 {
		r.Blank()
		r.Section("Will delete", view.Plural(int64(delCopies), "copy", "copies")+" in "+
			view.Plural(int64(delGroups), "group", "groups"), report.Size(bytes))
		r.Dups(groups, max)
	}

	var records []string
	for _, j := range l.Jobs {
		switch {
		case j.State == duplicates.JobRecord && j.Always:
			records = append(records, "content marked always (never a duplicate): "+j.Name+" ("+
				view.Plural(int64(len(j.Keep)), "copy", "copies")+")")
		case (j.State == duplicates.JobRecord || j.State == duplicates.JobDelete) && j.Records:
			records = append(records, "kept as separate files: "+j.Name+" ("+
				view.Plural(int64(len(j.Keep)), "copy", "copies")+")")
		}
	}
	if len(records) > 0 {
		r.Blank()
		r.Section("Will record")
		for _, rec := range records {
			r.Count(view.Kept, rec)
		}
	}

	var ps []view.Problem
	for _, p := range l.Problems {
		ps = append(ps, view.Problem{Line: p.Line, Reason: view.Says(p.Msg), Failed: true})
	}
	prefix := func(j *duplicates.Job) string {
		if len(l.Exports) > 1 {
			return "export #" + strconv.FormatInt(j.Key.Export, 10) + ": "
		}
		return ""
	}
	for _, j := range l.Jobs {
		if j.State != duplicates.JobRefused && j.State != duplicates.JobSkipped {
			continue
		}
		p := view.Problem{Group: int(j.Key.Group), Line: j.Line, Reason: reasonOf(j.Reason.Prefix(prefix(j))),
			Failed: j.State == duplicates.JobRefused}
		if j.Rel != "" {
			p.Root, p.Rel = j.Root, j.Rel
		} else if j.Name != "" {
			p.Reason = reasonOf(j.Reason.Prefix(prefix(j) + j.Name + ": "))
		}
		ps = append(ps, p)
	}
	var notes []func()
	for _, j := range l.Jobs {
		if j.State == duplicates.JobDone {
			notes = append(notes, func() {
				r.Count(view.Neutral, "group "+strconv.FormatInt(j.Key.Group, 10)+"   "+prefix(j)+j.Name+": "+says(j.Reason))
			})
		}
		if j.State == duplicates.JobDelete || j.State == duplicates.JobRecord {
			for _, g := range j.Gone {
				notes = append(notes, func() {
					r.CountName(view.Neutral, "group "+strconv.FormatInt(j.Key.Group, 10)+"   "+prefix(j),
						r.Path(g.RootPath, g.Path), ": gone ("+g.Why+"); its row is ignored")
				})
			}
		}
	}
	if blank := l.Count(duplicates.JobBlank); blank > 0 {
		notes = append(notes, func() {
			r.Count(view.Neutral, view.Plural(int64(blank), "group", "groups")+" not decided (blank)")
		})
	}
	if len(ps) > 0 || len(notes) > 0 {
		r.Blank()
		if len(ps) > 0 {
			r.Problems("Won't touch", view.Attention, ps)
		} else {
			r.Section("Won't touch")
		}
		for _, n := range notes {
			n()
		}
	}
	r.Blank()
	return max > 0 && len(groups) > max
}

// show writes the result under a select-mode item.
func showResult(res duplicates.Result, r *view.Renderer) {
	switch {
	case res.Whole != (next.Reason{}):
		r.ResultWhy(view.Attention, "skipped", reasonOf(res.Whole))
		return
	case res.Deleted > 0:
		r.Result(view.Done, "deleted "+view.Plural(int64(res.Deleted), "copy", "copies"))
	}
	if res.Recorded {
		r.Result(view.Kept, "recorded")
	}
	for _, sk := range res.Skips {
		m := view.Attention
		if sk.Failed {
			m = view.Refused
		}
		r.ResultFile(m, "not deleted", sk.Root, sk.Rel, reasonOf(sk.Reason))
	}
}
