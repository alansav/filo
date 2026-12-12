package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// Managing rules by their ID (docs/design/file-rules.md, "Managing rules"): set, remove, disable and enable a rule
// of either kind, and add and copy a filing rule. None asks: nothing on disk changes, and the run's snapshot keeps
// the register as it was.

// resolveRule finds the rule an ID prefix names. With all, a refusal says that --all DIR acts on the rules under a
// directory (for disable and enable, where a directory typed without --all is read as an ID).
func resolveRule(ctx context.Context, s *store.Store, prefix, all string) (store.RuleRef, error) {
	ref, err := s.ResolveRule(ctx, prefix)
	if err != nil && all != "" && (errors.Is(err, store.ErrNoRuleID) || errors.Is(err, ruleid.ErrPrefix)) {
		return ref, fmt.Errorf("%w; filo rules %s --all DIR %ss the rules under a directory", err, all, all)
	}
	return ref, err
}

// shortID is a rule's short ID, as filo rules lists it.
func shortID(ctx context.Context, s *store.Store, rid string) (string, error) {
	ids, err := s.RuleIDs(ctx)
	if err != nil {
		return "", err
	}
	return ruleid.Short(ids)[rid], nil
}

// inboxWhere names a filing rule's inbox in a line: relative to its root, or the root itself.
func (e *env) inboxWhere(x store.FilingRule) string { return e.ruleWhere(x.RootPath, x.Inbox) }

// filingRuleErr turns the store's refusal of a second rule of one matches into one clear line.
func filingRuleErr(err error, where string) error {
	if errors.Is(err, store.ErrFilingRuleExists) {
		return fmt.Errorf("%s: already has a filing rule of that matches (filo rules set ID changes it)", where)
	}
	return err
}

// showFilingRule writes a filing rule's fields under its result line, labelled as filo rules shows them.
func (e *env) showFilingRule(x store.FilingRule) {
	fields := []view.Field{{Label: "matches", Value: shownMatches(x.Matches)}}
	for _, f := range filingFieldPairs(x) {
		fields = append(fields, view.Field{Label: f[0], Value: f[1]})
	}
	e.view.Fields(0, fields)
}

// policyCreated says a policy a filing rule names was created with no value, and the next step.
func (e *env) policyCreated(name string) {
	r := e.view
	r.Count(view.Neutral, "policy "+name+" was created with no value: its files need a retention until it has one")
	r.Blank()
	r.Next("Next: filo retention set " + name + " VALUE")
}

// filingRuleAdd is filo rules add --directory DIR --matches TEMPLATE: a filing rule added by hand, checked as an
// accepted offer is.
func (e *env) filingRuleAdd(ctx context.Context, s *store.Store, inbox string, ch filing.Change) error {
	root, dir, err := ruleDir(ctx, s, inbox, false)
	if err != nil {
		return err
	}
	x, err := ch.Apply(store.FilingRule{RootID: root.ID, Inbox: dir})
	if err != nil {
		return err
	}
	return e.addFilingRule(ctx, s, x, e.ruleWhere(root.Path, dir), "added")
}

// filingRuleCopy is filo rules copy ID --directory DIR: a copy of a filing rule, with a new ID, in that inbox, with the
// fields given changed on the copy.
func (e *env) filingRuleCopy(ctx context.Context, s *store.Store, prefix, inbox string, ch filing.Change) error {
	ref, err := resolveRule(ctx, s, prefix, "")
	if err != nil {
		return err
	}
	if ref.Kind != store.FilingRuleKind {
		return usageError{"rules copy ID is for a filing rule; a directory's rules are copied with filo rules " +
			"copy OLD NEW"}
	}
	from, err := s.FilingRule(ctx, ref.ID)
	if err != nil {
		return err
	}
	root, dir, err := ruleDir(ctx, s, inbox, false)
	if err != nil {
		return err
	}
	x := from
	x.ID, x.RID, x.RootID, x.Inbox, x.Disabled = 0, "", root.ID, dir, false
	if x, err = ch.Apply(x); err != nil {
		return err
	}
	old, err := shortID(ctx, s, from.RID)
	if err != nil {
		return err
	}
	return e.addFilingRule(ctx, s, x, e.ruleWhere(root.Path, dir), "copied from "+old)
}

// addFilingRule adds x and says so: its short ID, its inbox, what was done, then its fields.
func (e *env) addFilingRule(ctx context.Context, s *store.Store, x store.FilingRule, where, done string) error {
	rule, created, err := s.AddFilingRule(ctx, x, now())
	if err != nil {
		return filingRuleErr(err, where)
	}
	id, err := shortID(ctx, s, rule.RID)
	if err != nil {
		return err
	}
	e.view.Outcome("Done", id, where, done)
	e.showFilingRule(rule)
	if created {
		e.policyCreated(rule.Policy)
	}
	return nil
}

// ruleSetByID is filo rules set ID: the fields given changed on a filing rule, or the policy of a directory rule.
func (e *env) ruleSetByID(ctx context.Context, s *store.Store, prefix string, ch filing.Change, retention bool) error {
	ref, err := resolveRule(ctx, s, prefix, "")
	if err != nil {
		return err
	}
	if ref.Kind == store.DirectoryRule {
		x := ch
		x.Retention = nil
		if !x.Empty() || !retention {
			return usageError{"rules set ID of a directory rule takes only --retention POLICY"}
		}
		d, err := s.DirectoryRule(ctx, ref.ID)
		if err != nil {
			return err
		}
		return e.ruleSetAt(ctx, s, store.Root{ID: d.RootID, Path: d.RootPath}, d.Dir, d.Pattern, *ch.Retention)
	}
	if ch.Empty() && !e.canPrompt() {
		return usageError{"rules set ID walks the rule's fields in a terminal; or give a field to change: --matches, " +
			"--rename-to, --move-to, --file-date, --covers, --retention, --tag or --untag"}
	}
	old, err := s.FilingRule(ctx, ref.ID)
	if err != nil {
		return err
	}
	var x store.FilingRule
	if ch.Empty() {
		walked, stopped, err := e.walkSet(ctx, s, old)
		if err != nil || stopped {
			return err
		}
		x = walked
	} else if x, err = ch.Apply(old); err != nil {
		return err
	}
	rule, created, changed, err := s.SetFilingRule(ctx, x, now())
	if err != nil {
		return filingRuleErr(err, e.inboxWhere(old))
	}
	id, err := shortID(ctx, s, rule.RID)
	if err != nil {
		return err
	}
	settled, err := share.SettleFilingRule(ctx, s, rule.RID)
	if err != nil {
		return err
	}
	r := e.view
	switch {
	case !changed && len(settled) == 0:
		r.Outcome("Unchanged", id, e.inboxWhere(rule), "it has those fields already")
		e.showFilingRule(rule)
		return nil
	case !changed:
		r.Outcome("Done", id, e.inboxWhere(rule), "written as this device has it")
	default:
		r.Outcome("Done", id, e.inboxWhere(rule), "changed: for the files filed from now on")
	}
	if len(settled) > 0 {
		r.Count(view.Neutral, "settles the devices' disagreement on its "+filing.ConflictFields(settled)+
			", on every device")
	}
	e.showFilingRule(rule)
	if created {
		e.policyCreated(rule.Policy)
	}
	return nil
}

// walkSet walks a filing rule's fields for filo rules set ID without flags, o opening the most recent file it filed
// that is still there; stopped says the input ended first, and nothing changes.
func (e *env) walkSet(ctx context.Context, s *store.Store, x store.FilingRule) (store.FilingRule, bool, error) {
	root, rel, err := s.LastFiled(ctx, x.RID)
	if err != nil {
		return x, false, err
	}
	open := ""
	if rel != "" {
		open = e.view.Full(root, rel)
	}
	pr := newPrompter(e.stdin)
	pr.end, pr.check = e.view.Blank, e.outputErr
	defer pr.close()
	id, err := shortID(ctx, s, x.RID)
	if err != nil {
		return x, false, err
	}
	e.view.Outcome("Rule", id, e.inboxWhere(x))
	walked, err := e.newWalker(s, pr, open).walk(ctx, x)
	if errors.Is(err, errWalkEnd) {
		e.view.Blank()
		e.view.Next("Stopped: nothing changed.")
		return x, true, nil
	}
	if errors.Is(err, context.Canceled) {
		return x, false, errors.New("interrupted; nothing changed")
	}
	return walked, false, err
}

// ruleRemoveByID is filo rules remove ID, of either kind.
func (e *env) ruleRemoveByID(ctx context.Context, s *store.Store, prefix string) error {
	ref, err := resolveRule(ctx, s, prefix, "")
	if err != nil {
		return err
	}
	if ref.Kind == store.DirectoryRule {
		d, err := s.DirectoryRule(ctx, ref.ID)
		if err != nil {
			return err
		}
		return e.ruleRemoveAt(ctx, s, store.Root{ID: d.RootID, Path: d.RootPath}, d.Dir, d.Pattern)
	}
	id, err := shortID(ctx, s, ref.RID) // before it goes: the short ID it was listed by
	if err != nil {
		return err
	}
	x, dropped, err := s.RemoveFilingRule(ctx, ref.ID, now())
	if err != nil {
		return err
	}
	r := e.view
	r.Outcome("Removed", id, e.inboxWhere(x), shownMatches(x.Matches))
	r.Count(view.Neutral, "the files it filed keep what they got")
	if dropped > 0 {
		r.Count(view.Neutral, "the questions waiting about "+view.Plural(dropped, "file", "files")+" it filed "+
			"went with it")
	}
	return nil
}

// ruleDisable is filo rules disable ID and filo rules enable ID, of either kind.
func (e *env) ruleDisable(ctx context.Context, s *store.Store, prefix string, disable bool) error {
	cmd, state := "enable", "enabled"
	if disable {
		cmd, state = "disable", "disabled"
	}
	ref, err := resolveRule(ctx, s, prefix, cmd)
	if err != nil {
		return err
	}
	var where, what string
	if ref.Kind == store.DirectoryRule {
		d, err := s.DirectoryRule(ctx, ref.ID)
		if err != nil {
			return err
		}
		where, what = e.ruleWhere(d.RootPath, d.Dir), ruleTo(d.Pattern, d.Policy, "")
	} else {
		x, err := s.FilingRule(ctx, ref.ID)
		if err != nil {
			return err
		}
		where, what = e.inboxWhere(x), shownMatches(x.Matches)
	}
	changed, err := s.SetRuleDisabled(ctx, ref, disable, now())
	if err != nil {
		return err
	}
	id, err := shortID(ctx, s, ref.RID)
	if err != nil {
		return err
	}
	if !changed {
		e.view.Outcome("Unchanged", id, where, what, state+" already")
		return nil
	}
	e.view.Outcome("Done", id, where, what, state)
	return nil
}

// rulesDisableAll is filo rules disable --all [DIR] and filo rules enable --all [DIR]: every rule at DIR and below,
// or every rule.
func (e *env) rulesDisableAll(ctx context.Context, s *store.Store, pos []string, disable bool) error {
	var rootID int64
	dir := ""
	var where view.Where
	if len(pos) == 1 {
		root, d, err := ruleDir(ctx, s, pos[0], true)
		if err != nil {
			return err
		}
		rootID, dir = root.ID, d
		where = view.Where{Roots: []string{root.Path}, Under: d}
	} else {
		roots, err := s.Roots(ctx)
		if err != nil {
			return err
		}
		for _, ro := range roots {
			where.Roots = append(where.Roots, ro.Path)
		}
	}
	n, err := s.SetRulesDisabled(ctx, rootID, dir, disable, now())
	if err != nil {
		return err
	}
	state := "enabled"
	if disable {
		state = "disabled"
	}
	r := e.view
	changed := n.Directory + n.Filing
	if changed == 0 && n.Already == 0 {
		r.Heading("Unchanged", where, "no rules here")
		return nil
	}
	title := "Done"
	if changed == 0 {
		title = "Unchanged"
	}
	facts := []string{state + " " + view.Plural(changed, "rule", "rules")}
	if n.Directory > 0 && n.Filing > 0 {
		facts[0] += " (" + view.Count(n.Directory) + " directory, " + view.Count(n.Filing) + " filing)"
	} else if changed > 0 && n.Directory > 0 {
		facts[0] = state + " " + view.Plural(changed, "directory rule", "directory rules")
	} else if changed > 0 {
		facts[0] = state + " " + view.Plural(changed, "filing rule", "filing rules")
	}
	if n.Already > 0 {
		facts = append(facts, view.Count(n.Already)+" "+state+" already")
	}
	r.Heading(title, where, facts...)
	return nil
}
