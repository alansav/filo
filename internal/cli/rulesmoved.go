package cli

import (
	"context"

	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// movedRule is a filing rule whose filed files were all moved to one new place, and the move to offered for it.
type movedRule struct {
	rule   store.FilingRule
	moveTo string
}

// movedRules is each filing rule at dir or below in a root (rootID 0: every root) whose filed files were all moved to
// one new place (docs/design/file-rules.md, "A destination moved afterwards").
func movedRules(ctx context.Context, s *store.Store, rootID int64, dir string) ([]movedRule, error) {
	rules, err := s.FilingRules(ctx, rootID, dir)
	if err != nil {
		return nil, err
	}
	var ms []movedRule
	for _, x := range rules {
		to, ok, err := filing.MovedTo(ctx, s, x)
		if err != nil {
			return nil, err
		}
		if ok {
			ms = append(ms, movedRule{x, to})
		}
	}
	return ms, nil
}

// offerMoved offers, for each of ms, to change the rule's move to, asking on pr (nil: shown only); N is not kept.
// stopped says the end of input stopped the run.
func (e *env) offerMoved(ctx context.Context, s *store.Store, pr *prompter, ms []movedRule,
	yes bool) (stopped bool, err error) {
	r := e.view
	choices := []view.Choice{{Key: "y", Word: "yes"}, {Key: "n", Word: "no"}}
	for i, m := range ms {
		short, err := shortID(ctx, s, m.rule.RID)
		if err != nil {
			return false, err
		}
		r.Blank()
		r.Item(i+1, len(ms), "Moved", "rule "+short, "the files it filed were all moved")
		r.Fields(0, []view.Field{{Label: "move to", Value: m.rule.MoveTo + "/"},
			{Label: "now at", Value: m.moveTo + "/"}})
		if pr == nil {
			continue
		}
		ans := ""
		for {
			a, ok, err := pr.ask(ctx, func() { r.Ask("Change move to? %c or %c", choices, "n") })
			if err != nil {
				return false, interruptedApply(err)
			}
			if !ok {
				r.Blank()
				r.Next("Stopped: nothing more is changed or filed.")
				return true, nil
			}
			key, known := view.Pick(a, choices, "n")
			if known {
				ans = key
				break
			}
			r.Again(choices)
		}
		if ans != "y" {
			r.Result(view.Neutral, "left as it is: asked again while its files stay moved")
			continue
		}
		x := m.rule
		x.MoveTo = m.moveTo
		if _, _, _, err := s.SetFilingRule(ctx, x, now()); err != nil {
			r.Result(view.Refused, "not changed: "+err.Error())
			continue
		}
		r.Result(view.Done, "rule "+short+" changed: move to "+m.moveTo+"/, for the files filed from now on")
	}
	if len(ms) > 0 && pr == nil {
		r.Blank()
		switch {
		case e.dryRun:
			r.Next("Dry run: nothing changed. Each would be asked: change move to?")
		case yes:
			r.Next("Nothing changed: a rule's move to is changed only when asked. Run filo rules apply in a terminal.")
		default:
			r.Next("Nothing changed: there is no terminal to ask in. Run filo rules apply in a terminal.")
		}
	}
	return false, nil
}
