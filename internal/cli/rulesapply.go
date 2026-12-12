package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/opener"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// ruleApply is filo rules apply [DIR] (docs/design/file-rules.md): it offers the filing rules learned from how the
// files that arrived in an inbox were filed, one at a time; then it files the files waiting in the inboxes, and asks
// the questions left about files filed before. Unattended (yes), no offer is accepted and nothing is asked: each file
// is filed as far as its rule says, the rest left waiting.
func (e *env) ruleApply(ctx context.Context, s *store.Store, pos []string, yes bool) (err error) {
	r := e.view
	var rootID int64
	dir := ""
	var where view.Where
	if len(pos) == 1 {
		root, d, err := ruleDir(ctx, s, pos[0], false)
		if err != nil {
			return err
		}
		rootID, dir = root.ID, d
		where = view.Where{Roots: []string{root.Path}, Under: d}
	} else {
		roots, err := registeredRoots(ctx, s)
		if err != nil {
			return err
		}
		where.Roots = roots
	}
	offers, err := filing.Learn(ctx, s, rootID, dir)
	if err != nil {
		return err
	}
	r.Heading("Filing rules", where, view.Plural(int64(len(offers)), "offer", "offers"))
	asking := !e.dryRun && !yes && e.canPrompt()
	var pr *prompter
	if asking {
		pr = newPrompter(e.stdin)
		pr.end, pr.check = r.Blank, e.outputErr
		defer pr.close()
	}
	before, err := filing.PlanFiling(ctx, s, rootID, dir)
	if err != nil {
		return err
	}
	quiet := len(before.Files)+len(before.NotFiled)+len(before.Waiting)+len(before.Gone) > 0
	stopped, err := e.applyOffers(ctx, s, pr, offers, yes, quiet)
	if err != nil || stopped {
		return err
	}
	// The files are filed after the offers, so a rule just accepted files them too.
	plan, err := filing.PlanFiling(ctx, s, rootID, dir)
	if err != nil {
		return err
	}
	fl := filing.NewFiler(s, now, today())
	failed := false
	defer func() {
		if ferr := fl.Finish(ctx); ferr != nil && err == nil {
			err = ferr
		}
	}()
	if stopped, failed, err = e.fileWaiting(ctx, s, pr, fl, plan, yes); err != nil || stopped {
		return interruptedFiling(err)
	}
	stopped, err = e.askWaiting(ctx, s, pr, fl, plan, yes)
	if err != nil {
		return interruptedFiling(err)
	}
	if !stopped && !e.dryRun {
		after, err := filing.PlanFiling(ctx, s, rootID, dir)
		if err != nil {
			return err
		}
		if lines := waitingLines(after, ""); len(lines) > 0 {
			r.Blank()
			r.Inboxes(lines)
		}
	}
	if failed {
		return errReported
	}
	return nil
}

// applyOffers makes each offer (docs/design/file-rules.md, "The offer"), asking on pr (nil: shown only, as with
// --dry-run, -y or no terminal); stopped says the end of input stopped the run. With none, it says so unless quiet
// (filing follows).
func (e *env) applyOffers(ctx context.Context, s *store.Store, pr *prompter, offers []filing.Offer,
	yes, quiet bool) (stopped bool, err error) {
	r := e.view
	if len(offers) == 0 && quiet {
		return false, nil
	}
	if len(offers) == 0 {
		r.Blank()
		r.Next("Nothing to offer: no file that arrived in a directory and was filed since is of a shape to learn a " +
			"rule from.")
		return false, nil
	}
	if pr == nil {
		for i, o := range offers {
			r.Blank()
			e.showOffer(i+1, len(offers), o)
		}
		r.Blank()
		switch {
		case e.dryRun:
			r.Next("Dry run: nothing changed. Each offer would be asked: accept, open or decline?")
		case yes:
			r.Next("Nothing changed: an offer is accepted only when asked. Run filo rules apply in a terminal.")
		default:
			r.Next("Nothing changed: there is no terminal to ask in. Run filo rules apply in a terminal.")
		}
		return false, nil
	}
	op := opener.New(e.getenv)
	canOpen := op.Available()
	added, declined := 0, 0
	for i, o := range offers {
		r.Blank()
		e.showOffer(i+1, len(offers), o)
		choices := []view.Choice{{Key: "a", Word: "accept"}}
		template := "%c"
		if canOpen && o.Open() != "" {
			choices = append(choices, view.Choice{Key: "o", Word: "open"})
			template += ", %c"
		}
		choices = append(choices, view.Choice{Key: "d", Word: "decline"})
		template += " or %c?"
		key, err := e.askOffer(ctx, pr, template, choices, func() {
			if err := op.Open(o.Open()); err != nil {
				r.Result(view.Refused, "could not open it: "+err.Error())
			}
		})
		if err != nil {
			return false, interruptedApply(err)
		}
		switch key {
		case "":
			r.Blank()
			r.Next("Stopped: the offers left are made again next time.")
			return true, nil
		case "a":
			rule, _, err := s.AddFilingRule(ctx, o.Rule, now()) // its policy is the examples': it exists
			if err != nil {
				return false, fmt.Errorf("add the rule: %w", err)
			}
			ids, err := s.RuleIDs(ctx)
			if err != nil {
				return false, err
			}
			r.Result(view.Done, "added as rule "+ruleid.Short(ids)[rule.RID])
			added++
		default:
			if err := s.DeclineOffer(ctx, o.Rule.RootID, o.Rule.Inbox, o.Rule.Matches, now()); err != nil {
				return false, fmt.Errorf("record the decline: %w", err)
			}
			r.Result(view.Neutral, "declined: not offered again")
			declined++
		}
	}
	r.Blank()
	r.Outcome("Done", view.Plural(int64(added), "rule added", "rules added"),
		view.Plural(int64(declined), "offer declined", "offers declined"))
	if added > 0 {
		r.Next("Next: filo rules lists them")
	}
	return false, nil
}

// askOffer asks about an offer until the answer is one of choices, opening the example (open) at o; Enter is d. The
// end of input is "": the run stops, and the offers left are not declined.
func (e *env) askOffer(ctx context.Context, pr *prompter, template string, choices []view.Choice,
	open func()) (string, error) {
	for {
		ans, ok, err := pr.ask(ctx, func() { e.view.Ask(template, choices, "d") })
		if err != nil || !ok {
			return "", err
		}
		key, known := view.Pick(ans, choices, "d")
		switch {
		case !known:
			e.view.Again(choices)
		case key == "o":
			open()
		default:
			return key, nil
		}
	}
}

// interruptedApply words an interrupted rules apply: what was answered is kept.
func interruptedApply(err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.New("interrupted; the offers answered so far are recorded")
	}
	return err
}

// showOffer writes an offer: where it files from and how many files it was learned from, then its fields labelled
// as filo rules shows them.
func (e *env) showOffer(n, total int, o filing.Offer) {
	r := e.view
	x := o.Rule
	inbox := r.Tilde(x.RootPath)
	if x.Inbox != "" {
		inbox = r.Path(x.RootPath, x.Inbox) + "/"
	}
	r.Item(n, total, "New rule", "files arriving in "+inbox,
		"learned from "+view.Plural(int64(len(o.Examples)), "file", "files"))
	fields := []view.Field{{Label: "matches", Value: shownMatches(x.Matches)}}
	for _, f := range filingFieldPairs(x) {
		fields = append(fields, view.Field{Label: f[0], Value: f[1]})
	}
	r.Fields(0, fields)
}
