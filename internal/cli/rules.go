package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/locate"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/rules"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// filo rules (docs/design/lifespan.md, docs/design/directory-rules.md): a policy for the files under a directory. With
// no subcommand it lists the rules, at DIR and below if a directory is given; add, set and remove act on one; move and
// copy put a directory's rules under another. No command asks: add, move and copy say how many files they set a
// policy on, and --dry-run shows them first.

// rulesUsage is the one line the wrong arguments get.
const rulesUsage = "filo rules [DIR] | add --directory DIR [--name PATTERN] --retention POLICY [--dry-run] | " +
	"add --directory DIR --matches TEMPLATE [FIELDS] | set ID [FIELDS] | set --directory DIR [--name PATTERN] " +
	"--retention POLICY | remove ID | remove --directory DIR [--name PATTERN] | disable|enable ID | " +
	"disable|enable --all [DIR] | move OLD NEW [--dry-run] | copy OLD NEW [--dry-run] | copy ID --directory DIR " +
	"[FIELDS] | apply [DIR] [-y] [--dry-run]; quote a pattern with * or spaces ('*Statement*')"

// filingFlags are the flags of a filing rule's fields (docs/design/file-rules.md, "Managing rules").
var filingFlags = []string{"matches", "rename-to", "move-to", "file-date", "covers", "tag", "untag"}

func (e *env) rules(ctx context.Context, dbBefore string, args []string) error {
	sub, rest := rootsSub(args)
	fl := e.flags("rules")
	db := dbFlag(fl, dbBefore)
	dry := dryRunFlag(fl)
	yes := yesFlag(fl)
	dir := fl.String("directory", "", "")
	pattern := fl.String("name", "", "")
	policy := fl.String("retention", "", "")
	all := fl.Bool("all", false, "")
	var ch filing.Change
	var fields [5]string
	for i, name := range filingFlags[:5] {
		fl.StringVar(&fields[i], name, "", "")
	}
	tagList, untagList := &stringList{}, &stringList{}
	fl.Var(tagList, "tag", "")
	fl.Var(untagList, "untag", "")
	pos, err := e.parse(fl, "rules", rest)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	given := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for i, p := range []**string{&ch.Matches, &ch.RenameTo, &ch.MoveTo, &ch.FileDate, &ch.Covers} {
		if given[filingFlags[i]] {
			*p = &fields[i]
		}
	}
	if given["retention"] {
		ch.Retention = policy
	}
	ch.Tags, ch.Untags = *tagList, *untagList
	want := map[string][2]int{"": {0, 1}, "add": {0, 0}, "set": {0, 1}, "remove": {0, 1}, "move": {2, 2},
		"copy": {1, 2}, "apply": {0, 1}, "disable": {0, 1}, "enable": {0, 1}}
	if _, known := want[sub]; !known {
		if len(pos) > 0 {
			return usageError{fmt.Sprintf("unknown rules command %q; see filo help rules", sub)}
		}
		sub, pos = "", []string{sub} // filo rules DIR
	}
	// The form each subcommand is given in: by --directory and --name (a directory rule), by --directory and the
	// fields only a filing rule has (one added), by ID, or by directories as arguments.
	anyFiling := slices.ContainsFunc(filingFlags, func(n string) bool { return given[n] })
	byID := len(pos) == 1 && (sub == "set" || sub == "remove" || sub == "copy" ||
		((sub == "disable" || sub == "enable") && !*all))
	filingAdd := sub == "add" && anyFiling
	copyID := sub == "copy" && byID
	byFlags := (sub == "add" && !filingAdd) || ((sub == "set" || sub == "remove") && !byID)
	n := want[sub]
	switch {
	case len(pos) < n[0] || len(pos) > n[1]:
		if sub == "add" {
			return usageError{"rules add takes no arguments, only flags: " + rulesUsage}
		}
		return usageError{"wrong number of arguments: " + rulesUsage}
	case copyID && !given["directory"]:
		return usageError{"rules copy ID needs --directory DIR, the directory the copy files from"}
	case (sub == "disable" || sub == "enable") && !*all && len(pos) == 0:
		return usageError{"rules " + sub + " needs a rule's ID, or --all [DIR]"}
	case *all && sub != "disable" && sub != "enable":
		return usageError{"--all is for rules disable and enable"}
	case *dry && sub != "add" && sub != "move" && sub != "copy" && sub != "apply":
		return usageError{"--dry-run is for rules add, move, copy and apply"}
	case *dry && (filingAdd || byID):
		return usageError{"--dry-run is for a directory rule's add, move and copy, and for apply: a filing rule " +
			"files nothing until filo rules apply"}
	case *yes && sub != "apply":
		return usageError{"-y is for rules apply"}
	case given["name"] && !byFlags:
		return usageError{"--name is a directory rule's pattern, for its add, and for set and remove without an " +
			"ID (a filing rule's names are --matches)"}
	case given["directory"] && !byFlags && !filingAdd && !copyID:
		return usageError{"--directory is for rules add, copy ID, and set and remove without an ID"}
	case anyFiling && !filingAdd && !(byID && (sub == "set" || sub == "copy")):
		return usageError{"--matches, --rename-to, --move-to, --file-date, --covers, --tag and --untag are for a " +
			"filing rule's add, set ID and copy ID"}
	case sub == "remove" && given["retention"] && byFlags:
		return usageError{"rules remove takes no --retention: --directory and --name name the rule"}
	case sub == "remove" && given["retention"]:
		return usageError{"rules remove takes no --retention: the ID names the rule"}
	case given["retention"] && !(sub == "add" || sub == "set" || (sub == "copy" && byID)):
		return usageError{"--retention is for rules add, set and copy ID"}
	case filingAdd && !given["matches"]:
		return usageError{"a filing rule's add needs --matches TEMPLATE, the shape of the names it files"}
	case filingAdd && *dir == "":
		return usageError{"rules add needs --directory DIR"}
	case filingAdd && given["untag"]:
		return usageError{"rules add takes no --untag: a new rule has no tags to remove"}
	case byFlags && *dir == "":
		return usageError{"rules " + sub + " needs --directory DIR, or a rule's ID"}
	case byFlags && (sub == "add" || sub == "set") && *policy == "":
		return usageError{"rules " + sub + " needs --retention POLICY"}
	}
	switch {
	case sub == "move" || (sub == "copy" && !byID):
		for i, what := range []string{"OLD", "NEW"} {
			if err := checkTilde(what, pos[i]); err != nil {
				return err
			}
		}
	case byFlags || filingAdd || copyID:
		if err := checkTilde("--directory", *dir); err != nil {
			return err
		}
	case len(pos) > 0 && !byID:
		if err := checkTilde("DIR", pos[0]); err != nil {
			return err
		}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	switch {
	case filingAdd:
		return e.filingRuleAdd(ctx, s, *dir, ch)
	case sub == "add":
		return e.ruleAdd(ctx, s, *dir, *pattern, *policy, *dry)
	case sub == "set" && byID:
		return e.ruleSetByID(ctx, s, pos[0], ch, given["retention"])
	case sub == "set":
		return e.ruleSet(ctx, s, *dir, *pattern, *policy)
	case sub == "remove" && byID:
		return e.ruleRemoveByID(ctx, s, pos[0])
	case sub == "remove":
		return e.ruleRemove(ctx, s, *dir, *pattern)
	case sub == "copy" && byID:
		return e.filingRuleCopy(ctx, s, pos[0], *dir, ch)
	case sub == "move" || sub == "copy":
		return e.ruleMove(ctx, s, pos[0], pos[1], sub == "copy", *dry)
	case sub == "disable" || sub == "enable":
		if *all {
			return e.rulesDisableAll(ctx, s, pos, sub == "disable")
		}
		return e.ruleDisable(ctx, s, pos[0], sub == "disable")
	case sub == "apply":
		return e.ruleApply(ctx, s, pos, *yes)
	}
	return e.ruleList(ctx, s, pos)
}

// ruleDir finds the root and the directory relative to it that DIR names. A directory on disk goes through
// store.Resolve, which also refuses a root that cannot be reached (not mounted): rules are not applied while its files
// cannot be checked. With gone, a directory no longer on disk is found by its path alone (store.Locate), so a rule
// whose directory went can still be changed, removed or listed.
func ruleDir(ctx context.Context, s *store.Store, arg string, gone bool) (store.Root, string, error) {
	p, err := filepath.Abs(arg)
	if err != nil {
		return store.Root{}, "", err
	}
	return locate.RuleDir(ctx, s, p, gone)
}

// ruleWhere names a rule's directory in a line: relative to its root, or the root itself for "".
func (e *env) ruleWhere(root, dir string) string { return ruleWhere(e.view, root, dir) }

func ruleWhere(v *view.Renderer, root, dir string) string {
	if dir == "" {
		return v.Tilde(root)
	}
	return dir
}

// ruleTo is a rule's pattern and policy as a line shows them: "*Statement* -> statements (7y)".
func ruleTo(pattern, policy, value string) string {
	s := pattern + " -> " + policy
	if value != "" {
		s += " (" + value + ")"
	}
	return s
}

// ruleErr turns the store's refusals into one clear line naming the directory and the pattern as typed.
func ruleErr(err error, where, pattern string) error {
	p, perr := rules.Pattern(pattern)
	if perr != nil {
		p = pattern
	}
	switch {
	case errors.Is(err, store.ErrRuleExists):
		return fmt.Errorf("%s: already has the rule %s (filo rules set changes its policy)", where, p)
	case errors.Is(err, store.ErrNoRule):
		return fmt.Errorf("%s: no rule %s there (filo rules lists them)", where, p)
	case errors.Is(err, rules.ErrPattern):
		// Quoted, not %q: the error line escapes it once, and %q would escape it again (a\b shown as "a\\\\b").
		return fmt.Errorf(`"%s": %w`, pattern, err)
	}
	return err
}

func (e *env) ruleAdd(ctx context.Context, s *store.Store, arg, pattern, policy string, dry bool) error {
	root, dir, err := ruleDir(ctx, s, arg, false)
	if err != nil {
		return err
	}
	add := s.AddRule
	if dry {
		add = s.PreviewAddRule
	}
	rule, created, run, err := add(ctx, root.ID, dir, pattern, policy, today(), now())
	where := e.ruleWhere(root.Path, dir)
	if err != nil {
		return ruleErr(err, where, pattern)
	}
	r := e.view
	needs := run.NeedFileDate()
	title, set := "Done", "policy set on "
	if dry {
		title, set = "Dry run", "policy would be set on "
	}
	facts := []string{where, ruleTo(rule.Pattern, rule.Policy, rule.PolicyValue),
		set + view.Plural(int64(len(run.Dated)), "file", "files")}
	if needs > 0 {
		facts = append(facts, view.Plural(int64(needs), "needs a file_date", "need a file_date"))
	}
	r.Heading(title, view.Where{Roots: []string{root.Path}}, facts...)
	if created {
		was := "was"
		if dry {
			was = "would be"
		}
		r.Count(view.Neutral, "policy "+rule.Policy+" "+was+" created with no value: its files need a retention "+
			"until it has one")
	}
	next := ""
	if created && !dry {
		next = "Next: filo retention set " + rule.Policy + " VALUE"
	}
	e.ruleRunEnd(run, dry, needs, next, store.AbsPath(root.Path, dir))
	if dry {
		return nil
	}
	under, err := share.SyncedUnder(ctx, s, root.ID, dir)
	if err != nil {
		return err
	}
	for _, sd := range under {
		if err := e.askRulesAbove(ctx, s, sd, []store.Rule{rule}, false); err != nil {
			return err
		}
	}
	return nil
}

// ruleRunEnd ends the output of add, move and copy: a dry run's files, the ties, and the next step (next, if given;
// else filling in the file_dates under dir, the directory's absolute path, when needs files need one).
func (e *env) ruleRunEnd(run store.RuleRun, dry bool, needs int, next, dir string) {
	r := e.view
	if dry && len(run.Dated) > 0 {
		r.Blank()
		r.Files(view.FileList{Columns: []view.Column{{Header: "file_date"}, {Header: "until"}},
			Rows: datedRows(run.Dated), Max: r.Overview(), More: "files", MoreOne: "file"})
	}
	e.ruleTies(run.Ties)
	switch {
	case dry:
		next = "Dry run: nothing was changed."
	case next == "" && needs > 0:
		next = "Next: filo export " + shellQuote(dir) + " -o FILE, fill in file_date, then filo update FILE"
	}
	if next != "" {
		r.Blank()
		r.Next(next)
	}
}

// ruleMove is filo rules move OLD NEW and filo rules copy OLD NEW: the rules at OLD and below it put in the same
// places under NEW, and the files with no retention under NEW they now decide given their policy. OLD may be gone
// from disk (the rename that calls for a move); NEW must be there, in a root that can be reached.
func (e *env) ruleMove(ctx context.Context, s *store.Store, oldArg, newArg string, cp, dry bool) error {
	from, fromDir, err := ruleDir(ctx, s, oldArg, true)
	if err != nil {
		return err
	}
	to, toDir, err := ruleDir(ctx, s, newArg, false)
	if err != nil {
		return err
	}
	r := e.view
	// Each directory relative to its root, as every rules line names one; in full when the roots differ.
	oldWhere, newWhere := e.ruleWhere(from.Path, fromDir), e.ruleWhere(to.Path, toDir)
	if from.ID != to.ID {
		oldWhere, newWhere = r.Tilde(store.AbsPath(from.Path, fromDir)), r.Tilde(store.AbsPath(to.Path, toDir))
	}
	if cp && from.ID == to.ID && fromDir != toDir && (toDir == "" || strings.HasPrefix(fromDir, toDir+"/")) {
		// Always refused as rules there already (its own, which a copy keeps): said as what it is.
		return fmt.Errorf("%s is above %s: a copy there would sit next to the rules it copies (copy to another "+
			"directory)", newWhere, oldWhere)
	}
	m := store.RuleMove{FromRoot: from.ID, FromDir: fromDir, ToRoot: to.ID, ToDir: toDir, Copy: cp}
	move := s.MoveRules
	if dry {
		move = s.PreviewMoveRules
	}
	moved, run, err := move(ctx, m, today(), now())
	var there store.RulesThereError
	switch {
	case errors.As(err, &there):
		// Listed, so the person sees what is in the way: never merged.
		r.Note(view.Attention, newWhere+" has rules already")
		ids, err := s.RuleIDs(ctx)
		if err != nil {
			return err
		}
		short := ruleid.Short(ids)
		var groups []view.TableGroup
		for _, x := range there.Rules {
			name := e.ruleGroupName(x.Dir) // as filo rules names it
			if from.ID != to.ID {
				name = r.Tilde(store.AbsPath(to.Path, x.Dir))
			}
			if n := len(groups); n == 0 || groups[n-1].Name != name {
				groups = append(groups, view.TableGroup{Name: name})
			}
			g := &groups[len(groups)-1]
			g.Rows = append(g.Rows, view.TableRow{Name: short[x.RID], Cells: []string{x.Pattern, x.Policy}})
		}
		r.Groups(groups)
		n := int64(len(there.Rules))
		return fmt.Errorf("%s: %s at or below it already: remove %s first, or add the rules by hand", newWhere,
			view.Plural(n, "rule", "rules"), verb(n, "it", "them"))
	case errors.Is(err, store.ErrNoRulesToMove):
		return fmt.Errorf("%s: no rules at or below it (filo rules lists them)", oldWhere)
	case errors.Is(err, store.ErrRuleInside):
		return fmt.Errorf("%s is %s or inside it: the rules go to another directory", newWhere, oldWhere)
	case err != nil:
		return err
	}
	verbDone, title, set := "moved", "Done", "policy set on "
	if cp {
		verbDone = "copied"
	}
	if dry {
		verbDone, title, set = "would move", "Dry run", "policy would be set on "
		if cp {
			verbDone = "would copy"
		}
	}
	n := int64(len(moved))
	facts := []string{verbDone + " " + view.Plural(n, "rule", "rules") + " from " + oldWhere + " to " + newWhere,
		set + view.Plural(int64(len(run.Dated)), "file", "files")}
	needs := run.NeedFileDate()
	if needs > 0 {
		facts = append(facts, view.Plural(int64(needs), "needs a file_date", "need a file_date"))
	}
	r.Heading(title, view.Where{Roots: []string{from.Path, to.Path}}, facts...)
	// A policy with no value set on files: they need a retention until it has one, as add says of a policy it
	// creates.
	next := ""
	noValue := map[string]bool{}
	for _, d := range run.Dated {
		if p := d.Rule.Policy; d.Rule.PolicyValue == "" && !noValue[p] {
			noValue[p] = true
			r.Count(view.Neutral, "policy "+p+" has no value: its files need a retention until it has one")
			if next == "" && !dry {
				next = "Next: filo retention set " + p + " VALUE"
			}
		}
	}
	e.ruleRunEnd(run, dry, needs, next, store.AbsPath(to.Path, toDir))
	return nil
}

// datedRows are files a rule dated as file rows: their file_date and their keep_until now.
func datedRows(ds []store.RuleDated) []view.FileRow {
	rows := make([]view.FileRow, len(ds))
	for i, d := range ds {
		until := d.KeepUntil
		switch {
		case d.NeedsFileDate():
			until = "needs a file_date"
		case d.PolicyValue == "":
			until = "no value yet"
		}
		rows[i] = view.FileRow{Root: d.RootPath, Rel: d.Path, Cells: []string{d.FileDate, until}}
	}
	return rows
}

// ruleTies says which files no rule dates because two or more rules of one directory match them equally, grouped by
// the rules involved (in any order) and listing each file once.
func (e *env) ruleTies(ties []store.RuleTie) { showRuleTies(e.view, ties) }

// showRuleTies is ruleTies on a renderer, for the scan's output too.
func showRuleTies(r *view.Renderer, ties []store.RuleTie) {
	type group struct {
		rules []store.Rule
		files []view.FileRow
	}
	var groups []*group
	byKey := map[string]*group{}
	seen := map[int64]bool{}
	for _, t := range ties {
		if seen[t.FileID] {
			continue
		}
		seen[t.FileID] = true
		var ids []int64
		for _, r := range t.Rules {
			ids = append(ids, r.ID)
		}
		slices.Sort(ids)
		key := fmt.Sprint(ids)
		g, ok := byKey[key]
		if !ok {
			g = &group{rules: t.Rules}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.files = append(g.files, view.FileRow{Root: t.RootPath, Rel: t.Path})
	}
	for _, g := range groups {
		var patterns []string
		for _, x := range g.rules {
			patterns = append(patterns, x.Pattern)
		}
		first := g.rules[0]
		r.Blank()
		r.Note(view.Attention, "Not applied   "+view.Plural(int64(len(g.files)), "file matches", "files match")+" "+
			view.Count(int64(len(patterns)))+" rules of "+ruleWhere(r, first.RootPath, first.Dir)+" equally ("+
			strings.Join(patterns, ", ")+")")
		r.Files(view.FileList{Rows: g.files, Max: r.Overview(), More: "files", MoreOne: "file"})
	}
}

func (e *env) ruleSet(ctx context.Context, s *store.Store, arg, pattern, policy string) error {
	root, dir, err := ruleDir(ctx, s, arg, true)
	if err != nil {
		return err
	}
	return e.ruleSetAt(ctx, s, root, dir, pattern, policy)
}

// ruleSetAt changes the policy of the directory rule with exactly pattern at dir in root, and says so with its short
// ID.
func (e *env) ruleSetAt(ctx context.Context, s *store.Store, root store.Root, dir, pattern, policy string) error {
	where := e.ruleWhere(root.Path, dir)
	old, created, err := s.SetRule(ctx, root.ID, dir, pattern, policy, now())
	if err != nil {
		return ruleErr(err, where, pattern)
	}
	id, err := shortID(ctx, s, old.RID)
	if err != nil {
		return err
	}
	name, _ := store.PolicyName(policy)
	r := e.view
	if name == old.Policy {
		r.Outcome("Unchanged", id, where, ruleTo(old.Pattern, old.Policy, "")+" already")
		return nil
	}
	r.Outcome("Done", id, where, ruleTo(old.Pattern, name, "")+" (was "+old.Policy+")")
	if old.Dated > 0 {
		// Not the rule's policy by name: a rule set before may have dated them with another.
		r.Count(view.Neutral, view.Plural(old.Dated, "file", "files")+" "+verb(old.Dated, "keeps", "keep")+
			" the policy it set: the change is for new files")
	}
	if created {
		e.policyCreated(name)
	}
	return nil
}

func (e *env) ruleRemove(ctx context.Context, s *store.Store, arg, pattern string) error {
	root, dir, err := ruleDir(ctx, s, arg, true)
	if err != nil {
		return err
	}
	return e.ruleRemoveAt(ctx, s, root, dir, pattern)
}

// ruleRemoveAt removes the directory rule with exactly pattern at dir in root, and says so with the short ID it was
// listed by.
func (e *env) ruleRemoveAt(ctx context.Context, s *store.Store, root store.Root, dir, pattern string) error {
	where := e.ruleWhere(root.Path, dir)
	ids, err := s.RuleIDs(ctx)
	if err != nil {
		return err
	}
	short := ruleid.Short(ids) // before it goes
	old, err := s.RemoveRule(ctx, root.ID, dir, pattern)
	if err != nil {
		return ruleErr(err, where, pattern)
	}
	r := e.view
	r.Outcome("Removed", short[old.RID], where, ruleTo(old.Pattern, old.Policy, ""))
	if old.Dated > 0 {
		r.Count(view.Neutral, view.Plural(old.Dated, "file", "files")+" "+verb(old.Dated, "keeps", "keep")+
			" the policy it set")
	}
	return nil
}

func (e *env) ruleList(ctx context.Context, s *store.Store, pos []string) error {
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
	}
	rs, err := s.Rules(ctx, rootID, dir)
	if err != nil {
		return err
	}
	frs, err := s.FilingRules(ctx, rootID, dir)
	if err != nil {
		return err
	}
	r := e.view
	if len(rs) == 0 && len(frs) == 0 {
		none := "none yet"
		if len(pos) == 1 {
			none = "none at or below it (the rules above it are listed by filo rules)"
		}
		r.Heading("Rules", where, none)
		r.Blank()
		r.Next("Next: filo rules add --directory DIR [--name PATTERN] --retention POLICY")
		return nil
	}
	ids, err := s.RuleIDs(ctx)
	if err != nil {
		return err
	}
	short := ruleid.Short(ids) // unique among every rule, not only those listed
	roots, err := s.Roots(ctx)
	if err != nil {
		return err
	}
	byID := map[int64]store.Root{}
	for _, ro := range roots {
		byID[ro.ID] = ro
	}
	// The rules come ordered by root, then directory: a group per directory, a section per root, its filing rules
	// after its directory rules, a group per inbox.
	type section struct {
		root   store.Root
		groups []view.TableGroup
		inbox  []view.TableGroup
	}
	var sections []*section
	sectionOf := func(rootID int64) *section {
		for _, sec := range sections {
			if sec.root.ID == rootID {
				return sec
			}
		}
		sections = append(sections, &section{root: byID[rootID]})
		return sections[len(sections)-1]
	}
	reach := map[int64]error{} // each root checked once
	dirs, inboxes, attention := 0, 0, 0
	for _, x := range rs {
		sec := sectionOf(x.RootID)
		if n := len(sec.groups); n == 0 || sec.groups[n-1].Name != e.ruleGroupName(x.Dir) {
			if _, ok := reach[x.RootID]; !ok {
				reach[x.RootID] = store.CheckRoot(sec.root)
			}
			g := view.TableGroup{Name: e.ruleGroupName(x.Dir), Attention: ruleDirAttention(sec.root, x.Dir,
				reach[x.RootID])}
			if g.Attention != "" {
				attention++
			}
			sec.groups = append(sec.groups, g)
			dirs++
		}
		row := view.TableRow{Name: short[x.RID], Cells: []string{x.Pattern, x.Policy, valueWord(x.PolicyValue),
			view.Plural(x.Dated, "file", "files")}}
		if x.PolicyValue == "" {
			row.Attention = "needs a retention"
			attention++
		}
		if x.Disabled {
			row.State = "disabled"
		}
		if under, err := share.SyncedUnder(ctx, s, x.RootID, x.Dir); err != nil {
			return err
		} else {
			for _, sd := range under {
				row.Below = append(row.Below, "covers synced directory "+r.Tilde(sd.Abs())+": not shared (what it "+
					"sets there is, file by file)")
			}
		}
		g := &sec.groups[len(sec.groups)-1]
		g.Rows = append(g.Rows, row)
	}
	synced, err := s.SyncedDirs(ctx)
	if err != nil {
		return err
	}
	conflicts, err := s.FilingConflicts(ctx)
	if err != nil {
		return err
	}
	for _, x := range frs {
		sec := sectionOf(x.RootID)
		if n := len(sec.inbox); n == 0 || sec.inbox[n-1].Name != e.ruleGroupName(x.Inbox) {
			if _, ok := reach[x.RootID]; !ok {
				reach[x.RootID] = store.CheckRoot(sec.root)
			}
			g := view.TableGroup{Name: e.ruleGroupName(x.Inbox), Attention: ruleDirAttention(sec.root, x.Inbox,
				reach[x.RootID])}
			if g.Attention != "" {
				attention++
			}
			sec.inbox = append(sec.inbox, g)
			inboxes++
		}
		row := view.TableRow{Name: short[x.RID], Cells: []string{shownMatches(x.Matches)}, Notes: filingFields(x)}
		if x.Policy != "" && x.Policy != store.Asked && x.PolicyValue == "" {
			row.Attention = "needs a retention"
			attention++
		}
		var states []string
		if x.Disabled {
			states = append(states, "disabled")
		}
		switch reach, sd := x.Reach(synced); reach {
		case store.ReachThisDevice:
			states = append(states, "this device")
		case store.ReachLeaves:
			row.Attention = "files nothing"
			attention++
			row.Below = append(row.Below, "its inbox is in synced directory "+r.Tilde(sd.Abs())+" and move to is "+
				"not: a rule there files only inside it")
		}
		if fields := conflicts[x.RID]; len(fields) > 0 && row.Attention == "" {
			row.Attention = "in conflict"
			attention++
			row.Below = append(row.Below, "devices sharing it disagree on its "+filing.ConflictFields(fields)+": it "+
				"files nothing until filo rules set "+short[x.RID]+" writes it as this device has it, or filo rules "+
				"remove "+short[x.RID]+" removes it")
		}
		row.State = strings.Join(states, ", ")
		g := &sec.inbox[len(sec.inbox)-1]
		g.Rows = append(g.Rows, row)
	}
	slices.SortStableFunc(sections, func(a, b *section) int { return strings.Compare(a.root.Path, b.root.Path) })
	if len(pos) == 0 {
		for _, sec := range sections {
			where.Roots = append(where.Roots, sec.root.Path)
		}
	}
	facts := []string{view.Count(int64(len(rs) + len(frs)))}
	if dirs > 0 {
		facts = append(facts, view.Plural(int64(dirs), "directory", "directories"))
	}
	if inboxes > 0 {
		facts = append(facts, view.Plural(int64(inboxes), "inbox", "inboxes"))
	}
	if attention > 0 {
		facts = append(facts, view.Plural(int64(attention), "needs attention", "need attention"))
	}
	r.Heading("Rules", where, facts...)
	day := today()
	var ties []store.RuleTie
	for _, sec := range sections {
		r.Blank()
		if len(sections) > 1 {
			r.Entry(0, sec.root.Path)
		}
		if len(sec.groups) > 0 {
			r.Groups(sec.groups, false, false, false, true)
		}
		if len(sec.inbox) > 0 {
			if len(sec.groups) > 0 {
				r.Blank()
			}
			r.Section("Filing rules")
			r.Groups(sec.inbox)
		}
		ts, err := s.RuleTies(ctx, sec.root.ID, day, now())
		if err != nil {
			return err
		}
		for _, t := range ts {
			if dir == "" || t.Path == dir || strings.HasPrefix(t.Path, dir+"/") {
				ties = append(ties, t)
			}
		}
	}
	e.ruleTies(ties)
	r.Blank()
	r.Next("Next: filo rules add --directory DIR [--name PATTERN] --retention POLICY, filo rules remove " +
		"--directory DIR [--name PATTERN]")
	return nil
}

// shownMatches is a rule's matches as shown, its date as {date}; as stored if it is not a template.
func shownMatches(m string) string {
	if shape, err := filetemplate.ParseShape(m); err == nil {
		return shape.Show()
	}
	return m
}

// filingFields words each field of a filing rule that is set, past its matches, as the list shows it under the
// rule: labelled as in the offer (filingFieldPairs).
func filingFields(x store.FilingRule) []string {
	var out []string
	for _, f := range filingFieldPairs(x) {
		out = append(out, f[0]+" "+f[1])
	}
	return out
}

// filingFieldPairs is each field of a filing rule that is set, past its matches, and its label: ? for one asked
// for each file, the move to with the / of a directory, a policy with its value.
func filingFieldPairs(x store.FilingRule) [][2]string {
	var out [][2]string
	add := func(label, v string) {
		if v != "" {
			out = append(out, [2]string{label, v})
		}
	}
	for _, f := range filing.WalkFields {
		add(fieldLabel(f), fieldShown(x, f))
	}
	var tags []string
	for _, t := range x.Tags {
		tags = append(tags, t.String())
	}
	add("tags", strings.Join(tags, ", "))
	return out
}

// fieldShown is a field of filing.WalkFields as filo rules shows it ("" when not set): ? for one asked for each file,
// the move to with the / of a directory, file_date from the name in words, a policy with its value.
func fieldShown(x store.FilingRule, field string) string {
	v := filing.Field(x, field)
	if v == "" || v == store.Asked {
		return v
	}
	switch field {
	case store.QuestionMoveTo:
		return v + "/"
	case store.QuestionFileDate:
		if v == store.FileDateFromName {
			return "from the date in the name"
		}
	case store.QuestionRetention:
		return v + " (" + valueWord(x.PolicyValue) + ")"
	}
	return v
}

// ruleGroupName names a rule's directory in the list: relative to its root, "." for the root itself.
func (e *env) ruleGroupName(dir string) string {
	if dir == "" {
		return "."
	}
	return dir
}

// ruleDirAttention is what is wrong with a rule's directory on the disk (store.CheckDir), or "". A root that cannot
// be reached (reach, from store.CheckRoot) cannot be checked.
func ruleDirAttention(root store.Root, dir string, reach error) string {
	if reach != nil {
		return "cannot be checked: its root is not reachable"
	}
	switch err := store.CheckDir(root, dir); {
	case errors.Is(err, store.ErrNoDir):
		return "no such directory"
	case err != nil:
		return "cannot be checked: " + errText(err)
	}
	return ""
}
