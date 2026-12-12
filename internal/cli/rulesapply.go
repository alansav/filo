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
	moved, err := movedRules(ctx, s, rootID, dir)
	if err != nil {
		return err
	}
	quiet := len(before.Files)+len(before.NotFiled)+len(before.Waiting)+len(before.Gone)+len(moved) > 0
	stopped, err := e.applyOffers(ctx, s, pr, offers, yes, quiet)
	if err != nil || stopped {
		return err
	}
	if stopped, err = e.offerMoved(ctx, s, pr, moved, yes); err != nil || stopped {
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
	var n offerCounts
	for i, o := range offers {
		stopped, err := e.askAboutOffer(ctx, s, pr, i+1, len(offers), o, &n)
		if err != nil {
			return false, interruptedApply(err)
		}
		if stopped {
			r.Blank()
			r.Next("Stopped: the offers left are made again next time.")
			return true, nil
		}
	}
	r.Blank()
	facts := []string{view.Plural(int64(n.added), "rule added", "rules added")}
	if n.amended > 0 {
		facts = append(facts, view.Plural(int64(n.amended), "rule amended", "rules amended"))
	}
	r.Outcome("Done", append(facts, view.Plural(int64(n.declined), "offer declined", "offers declined"))...)
	if n.added+n.amended > 0 {
		r.Next("Next: filo rules lists them")
	}
	return false, nil
}

// offerCounts is what the offers' answers did.
type offerCounts struct{ added, amended, declined int }

// askAboutOffer shows an offer and asks about it until it is answered: a adds the rule, e walks its fields first
// (then it is asked again), o opens the most recent example, d (or Enter) declines it. An offer similar to a rule
// asks first whether to amend that rule (a) or make a new rule (n: the offer, asked as any). stopped says the input
// ended.
func (e *env) askAboutOffer(ctx context.Context, s *store.Store, pr *prompter, n, total int, o filing.Offer,
	counts *offerCounts) (stopped bool, err error) {
	r := e.view
	op := opener.New(e.getenv)
	open := ""
	if op.Available() {
		open = o.Open()
	}
	openIt := func() {
		if err := op.Open(open); err != nil {
			r.Result(view.Refused, "could not open it: "+err.Error())
		}
	}
	similar, named := o.Similar, false // named: the amended rule's part has its name (from the walk)
	for {
		r.Blank()
		var choices []view.Choice
		var template string
		if similar != nil {
			short, err := e.showSimilar(ctx, s, n, total, o, similar.Amended)
			if err != nil {
				return false, err
			}
			choices = []view.Choice{{Key: "a", Word: "amend"}, {Key: "n", Word: "new"}, {Key: "e", Word: "edit"}}
			template = "%c rule " + short + " to take this file too, make a %c rule for its name, %c"
		} else {
			e.showOffer(n, total, o)
			choices = []view.Choice{{Key: "a", Word: "accept"}, {Key: "e", Word: "edit"}}
			template = "%c, %c"
		}
		if open != "" {
			choices = append(choices, view.Choice{Key: "o", Word: "open"})
			template += ", %c"
		}
		choices = append(choices, view.Choice{Key: "d", Word: "decline"})
		template += " or %c?"
		key, err := e.askOffer(ctx, pr, template, choices, openIt)
		if err != nil {
			return false, err
		}
		switch key {
		case "":
			return true, nil
		case "n":
			similar = nil
		case "e":
			w := e.newWalker(s, pr, open)
			if similar != nil {
				walked, err := w.walk(ctx, similar.Amended)
				if errors.Is(err, errWalkEnd) {
					return true, nil
				}
				if err != nil {
					return false, err
				}
				similar = &filing.Similar{Rule: similar.Rule, Amended: walked}
				named = true
				continue
			}
			walked, err := w.walk(ctx, o.Rule)
			if errors.Is(err, errWalkEnd) {
				return true, nil
			}
			if err != nil {
				return false, err
			}
			o.Rule = walked
		case "a":
			if similar != nil {
				return e.amendRule(ctx, s, pr, open, o, similar, named, counts)
			}
			rule, _, err := s.AddFilingRule(ctx, o.Rule, now())
			if err != nil {
				return false, fmt.Errorf("add the rule: %w", err)
			}
			ids, err := s.RuleIDs(ctx)
			if err != nil {
				return false, err
			}
			r.Result(view.Done, "added as rule "+ruleid.Short(ids)[rule.RID])
			counts.added++
			return false, nil
		default:
			if err := s.DeclineOffer(ctx, o.Rule.RootID, o.Rule.Inbox, o.Rule.Matches, now()); err != nil {
				return false, fmt.Errorf("record the decline: %w", err)
			}
			r.Result(view.Neutral, "declined: not offered again")
			counts.declined++
			return false, nil
		}
	}
}

// amendRule amends the rule an offer is similar to: its part named first, unless the walk has (named).
func (e *env) amendRule(ctx context.Context, s *store.Store, pr *prompter, open string, o filing.Offer,
	similar *filing.Similar, named bool, counts *offerCounts) (bool, error) {
	amended := similar.Amended
	if !named {
		var stop bool
		var err error
		if amended, stop, err = e.nameAmendedPart(ctx, s, pr, open, similar.Rule, o); err != nil || stop {
			return stop, err
		}
	}
	rule, _, _, err := s.SetFilingRule(ctx, amended, now())
	if err != nil {
		return false, fmt.Errorf("amend the rule: %w", err)
	}
	short, err := shortID(ctx, s, rule.RID)
	if err != nil {
		return false, err
	}
	e.view.Result(view.Done, "rule "+short+" amended: for the files filed from now on")
	counts.amended++
	return false, nil
}

// nameAmendedPart asks the name of the part amending rule makes, until it is one the rule can take (Enter keeps the
// number shown), and returns rule amended; stop says the input ended.
func (e *env) nameAmendedPart(ctx context.Context, s *store.Store, pr *prompter, open string, rule store.FilingRule,
	o filing.Offer) (store.FilingRule, bool, error) {
	w := e.newWalker(s, pr, open)
	def := filing.DefaultPartName(rule.Matches, nil)
	for {
		ans, err := w.ask(ctx, "Name for the part that changes", "Enter: "+def)
		if errors.Is(err, errWalkEnd) {
			return rule, true, nil
		}
		if err != nil {
			return rule, false, err
		}
		if ans == "" {
			ans = def
		}
		if amended, ok := filing.Amend(rule, o, ans); ok {
			return amended, false, nil
		}
		e.view.Result(view.Refused, ans+" cannot name the part: letters, digits and _, not date, a date's field or "+
			"another part's name")
	}
}

// showSimilar writes an offer similar to a rule: the file, the rule as it is and as amended; it returns the rule's
// short ID.
func (e *env) showSimilar(ctx context.Context, s *store.Store, n, total int, o filing.Offer,
	amended store.FilingRule) (string, error) {
	r := e.view
	short, err := shortID(ctx, s, o.Similar.Rule.RID)
	if err != nil {
		return "", err
	}
	x := o.Rule
	inbox := r.Tilde(x.RootPath)
	if x.Inbox != "" {
		inbox = r.Path(x.RootPath, x.Inbox) + "/"
	}
	name := o.Examples[len(o.Examples)-1].Name
	r.Item(n, total, "Similar rule", "a file arriving in "+inbox, name)
	row := func(x store.FilingRule) view.TableRow {
		return view.TableRow{Name: short, Cells: []string{shownMatches(x.Matches)}, Notes: filingFields(x)}
	}
	r.Groups([]view.TableGroup{
		{Name: "You have a similar rule for this file:", Rows: []view.TableRow{row(o.Similar.Rule)}},
		{Name: "Amended to take this file too:", Rows: []view.TableRow{row(amended)}},
	})
	return short, nil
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
	e.showFilingRule(x)
}
