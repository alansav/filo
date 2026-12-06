package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/locate"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// fileSet is filo file set FILE... (docs/design/showing-and-setting.md): a file_date, a retention, a trigger
// (docs/design/triggers.md) and a cover (docs/design/covers.md) set by command, by the combined CSV's retention rules,
// all or nothing. It asks only when a stored value would be replaced (-y answers yes; with no terminal nothing
// changes); --dry-run shows what it would do.
func (e *env) fileSet(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("file set")
	db := dbFlag(fs, dbBefore)
	fileDate := fs.String("file-date", "", "")
	noFileDate := fs.Bool("no-file-date", false, "")
	ret := fs.String("retention", "", "")
	noRetention := fs.Bool("no-retention", false, "")
	trigger := fs.String("trigger", "", "")
	noTrigger := fs.Bool("no-trigger", false, "")
	cover := fs.String("covers", "", "")
	noCovers := fs.Bool("no-covers", false, "")
	dups := fs.String("duplicates", "", "")
	dry := dryRunFlag(fs)
	yes := yesFlag(fs)
	pos, err := e.parse(fs, "file", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	v, err := setValues(fs, setFlags{fileDate: *fileDate, noFileDate: *noFileDate, retention: *ret,
		noRetention: *noRetention, trigger: *trigger, noTrigger: *noTrigger, covers: *cover, noCovers: *noCovers,
		dups: *dups})
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usageError{"set takes one FILE or more"}
	}
	if err := checkTildes("FILE", pos...); err != nil {
		return err
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)

	// The files, by their paths in the register; a path that names none is refused like a file that cannot be set.
	var ids []int64
	var refused []setRefusal
	seenPath := map[string]bool{}
	for _, arg := range pos {
		if abs, err := filepath.Abs(arg); err == nil {
			if seenPath[abs] {
				continue // a path given twice is one file
			}
			seenPath[abs] = true
		}
		id, why, err := e.fileID(ctx, s, arg)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if why != nil {
			refused = append(refused, *why)
			continue
		}
		ids = append(ids, id)
	}
	day := today()
	r := e.view
	asked := false
	opt := store.SetOptions{DryRun: *dry || len(refused) > 0}
	var askErr error
	opt.Confirm = func(res store.SetResult) bool {
		asked = true
		ok, err := e.confirmSet(ctx, v, res, *yes)
		askErr = err
		return ok
	}
	res, err := s.SetFiles(ctx, ids, v, now(), day, opt)
	if err == nil {
		err = askErr
	}
	if err != nil {
		return err
	}
	for _, rf := range res.Refusals {
		refused = append(refused, setRefusal{path: store.AbsPath(rf.RootPath, rf.Path), reason: says(rf.Reason)})
	}
	if len(refused) > 0 {
		total := len(refused) - len(res.Refusals) + len(ids) // the files given: those found, and paths refused
		r.Note(view.Refused, "Nothing was changed: "+strconv.Itoa(len(refused))+" of "+
			view.Plural(int64(total), "file was refused", "files were refused"))
		for _, rf := range refused {
			r.CountName(view.Refused, "", rf.path, "   "+rf.reason)
		}
		r.Blank()
		r.Next("Next: fix the files above, or leave them out, and run filo file set again")
		return errReported
	}

	retFlags := v.SetFileDate || v.SetRetention || v.SetTrigger || v.SetCovers
	changed, dupChanged := res.Changed(), res.DupsChanged()
	unchanged := len(res.Rows) - changed
	facts := setFacts(v)
	roots := rowRoots(res.Rows)
	switch {
	case *dry:
		var counts []string
		if retFlags {
			counts = append(counts, view.Plural(int64(changed), "file", "files")+" would change")
		}
		if v.Duplicates != "" {
			counts = append(counts, view.Plural(int64(dupChanged), "content", "contents")+" would change")
		}
		r.Heading("Dry run", view.Where{Roots: roots}, append(facts, counts...)...)
		if changed > 0 {
			e.setTable(v, changedRows(res.Rows))
		}
		e.dupLists(res.Dups, roots, true, true)
		e.dupLists(res.Dups, roots, false, true)
	case changed+dupChanged == 0:
		var what []string
		if retFlags {
			what = append(what, view.Plural(int64(len(res.Rows)), "file has", "files have")+" these values already")
		}
		if v.Duplicates != "" {
			what = append(what, view.Plural(int64(len(res.Dups)), "content has", "contents have")+
				" this decision already")
		}
		r.Heading("Unchanged", view.Where{Roots: roots}, append(facts, what...)...)
		return nil
	case !res.Applied:
		return nil // declined, or no terminal to ask in: confirmSet said so
	default:
		done := facts
		if retFlags {
			done = append(done, view.Plural(int64(changed), "file", "files")+" changed")
			if unchanged > 0 {
				done = append(done, strconv.Itoa(unchanged)+" unchanged")
			}
		}
		if dupChanged > 0 {
			done = append(done, view.Plural(int64(dupChanged), "content", "contents"),
				"applies to "+view.Plural(int64(dupCopies(res.Dups)), "copy", "copies"))
		}
		if asked {
			r.Blank()
			r.Outcome("Done", done...)
		} else {
			r.Heading("Done", view.Where{Roots: roots}, done...)
			if changed > 0 {
				e.setTable(v, changedRows(res.Rows))
			}
			e.dupLists(res.Dups, roots, false, false)
		}
	}
	for _, name := range res.NewPolicies {
		if *dry {
			r.Count(view.Attention, "policy "+name+" would be created with no value: its files would need a "+
				"retention until it has one")
		} else {
			r.Count(view.Attention, "policy "+name+" was created with no value: its files need a retention until "+
				"it has one")
		}
	}
	for _, name := range res.NewTriggers {
		if *dry {
			r.Count(view.Attention, "trigger "+name+" would be created, waiting, with no description")
		} else {
			r.Count(view.Attention, "trigger "+name+" was created, waiting, with no description")
		}
	}
	nowPast(r, roots, res.NowPast, *dry, 0) // every one: a command shows every file it affected, unlike the CSV update
	switch {
	case *dry:
		r.Blank()
		r.Next("Dry run: nothing was changed.")
	case len(res.NewPolicies) > 0:
		r.Blank()
		next := "Next: filo retention set " + res.NewPolicies[0] + " VALUE"
		if len(res.NewPolicies) > 1 {
			next = "Next: filo retention set NAME VALUE for each"
		}
		if len(res.NowPast) > 0 {
			next = "Nothing has been deleted. " + next
		}
		r.Next(next)
	case len(res.NewTriggers) > 0:
		r.Blank()
		next := "Next: filo triggers set " + res.NewTriggers[0] + " --description TEXT, to say what it waits for"
		if len(res.NewTriggers) > 1 {
			next = "Next: filo triggers set NAME --description TEXT for each, to say what it waits for"
		}
		if len(res.NowPast) > 0 {
			next = "Nothing has been deleted. " + next
		}
		r.Next(next)
	case len(res.NowPast) > 0:
		r.Blank()
		r.Next("Nothing has been deleted. Next: filo dispose")
	}
	return nil
}

// setFlags are filo file set's value flags as given.
type setFlags struct {
	fileDate, retention, trigger, covers, dups   string
	noFileDate, noRetention, noTrigger, noCovers bool
}

// setValues checks set's flags: at least one, no flag with its opposite, and each value as the CSV takes it.
func setValues(fs *flag.FlagSet, f setFlags) (store.SetValues, error) {
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	fileDate, noFileDate, ret, noRetention, dups := f.fileDate, f.noFileDate, f.retention, f.noRetention, f.dups
	var v store.SetValues
	switch {
	case given["file-date"] && noFileDate:
		return v, usageError{"--file-date and --no-file-date cannot be given together"}
	case given["retention"] && noRetention:
		return v, usageError{"--retention and --no-retention cannot be given together"}
	case given["trigger"] && f.noTrigger:
		return v, usageError{"--trigger and --no-trigger cannot be given together"}
	case given["covers"] && f.noCovers:
		return v, usageError{"--covers and --no-covers cannot be given together"}
	case !given["file-date"] && !noFileDate && !given["retention"] && !noRetention && !given["trigger"] &&
		!f.noTrigger && !given["covers"] && !f.noCovers && !given["duplicates"]:
		return v, usageError{"set needs --file-date DATE, --no-file-date, --retention R, --no-retention, " +
			"--trigger CELL, --no-trigger, --covers WHEN, --no-covers or --duplicates always|records|counted"}
	}
	if given["covers"] {
		c, err := covers.Parse(f.covers)
		switch {
		case err != nil:
			return v, usageError{fmt.Sprintf("--covers: %v", err)}
		case c.IsZero():
			return v, usageError{"--covers needs the dates the file covers, such as 2026-10 or 2026-04-06..2027-04-05 " +
				"(--no-covers clears it)"}
		}
		v.Covers = c
	}
	v.SetCovers = given["covers"] || f.noCovers
	if given["trigger"] {
		name, after, err := store.ParseTriggerCell(f.trigger)
		switch {
		case err != nil:
			return v, usageError{fmt.Sprintf("--trigger: %v", err)}
		case name == "":
			return v, usageError{"--trigger needs a trigger's name, or a period after it, such as 1y after " +
				"prius-sold (--no-trigger removes it)"}
		}
		v.Trigger, v.TriggerAfter, v.SetTrigger = name, after, true
	}
	v.SetTrigger = v.SetTrigger || f.noTrigger
	if given["duplicates"] {
		switch d := strings.ToLower(strings.TrimSpace(dups)); d {
		case store.DupAlways, store.DupRecords, store.DupCounted:
			v.Duplicates = d
		default:
			return v, usageError{fmt.Sprintf("--duplicates %q: use always (the content belongs everywhere), records "+
				"(the files named are each a record) or counted (count them as duplicates again)", dups)}
		}
	}
	if given["file-date"] {
		d, err := retention.ParseDate(fileDate)
		if err != nil || d == "" {
			return v, usageError{fmt.Sprintf("--file-date %q is not a date: use YYYY-MM-DD, for example 2023-03-14 "+
				"(--no-file-date clears it)", fileDate)}
		}
		v.FileDate, v.SetFileDate = d, true
	}
	v.SetFileDate = v.SetFileDate || noFileDate
	if given["retention"] {
		rt, err := retention.ParseRetention(ret)
		if err != nil || rt == "" {
			return v, usageError{fmt.Sprintf("--retention %q is not a retention: use a period such as 7y, 18m, 6w "+
				"or 30d (counted from file_date), forever, a date YYYY-MM-DD, or a policy name (--no-retention "+
				"clears it)", ret)}
		}
		v.Retention, v.SetRetention = rt, true
	}
	v.SetRetention = v.SetRetention || noRetention
	return v, nil
}

// setRefusal is a file filo file set refused: its path in full, and why.
type setRefusal struct{ path, reason string }

// fileID finds the file a typed path names in the register: its ID, or why it cannot be set (a directory, a path
// no file was registered at).
func (e *env) fileID(ctx context.Context, s *store.Store, arg string) (int64, *setRefusal, error) {
	p, err := filepath.Abs(arg)
	if err != nil {
		return 0, nil, err
	}
	refuse := func(why string) (int64, *setRefusal, error) {
		return 0, &setRefusal{path: p, reason: why}, nil
	}
	f, err := locate.File(ctx, s, p, today())
	switch {
	case errors.As(err, new(locate.OutsideError)):
		return refuse("outside every root")
	case errors.Is(err, locate.ErrDirectory):
		return refuse("a directory: filo file set takes files (filo rules gives a directory's files a policy)")
	case errors.Is(err, locate.ErrSkipped):
		return refuse("not in the register: its root's settings skip it")
	case errors.Is(err, locate.ErrNotScanned):
		return refuse("not in the register yet: run filo scan")
	case err != nil:
		return 0, nil, err
	}
	// The path finds the file there now, or the last one there if it has none since (missing, deleted: refused by
	// the store). A file that has moved on is not set by its old path.
	if f.Moved() {
		return refuse("not at this path any more: it moved to " + f.AbsPath())
	}
	return f.FileID, nil, nil
}

// setFacts are a heading's facts for the values given: "file_date 2024-03-31", "retention cleared".
func setFacts(v store.SetValues) []string {
	var facts []string
	if v.SetFileDate {
		if v.FileDate == "" {
			facts = append(facts, "file_date cleared")
		} else {
			facts = append(facts, "file_date "+v.FileDate)
		}
	}
	if v.SetRetention {
		if v.Retention == "" {
			facts = append(facts, "retention cleared")
		} else {
			facts = append(facts, "retention "+v.Retention)
		}
	}
	if v.SetTrigger {
		if v.Trigger == "" {
			facts = append(facts, "trigger removed")
		} else {
			facts = append(facts, "trigger "+store.TriggerCell(v.Trigger, v.TriggerAfter))
		}
	}
	if v.SetCovers {
		if v.Covers.IsZero() {
			facts = append(facts, "covers cleared")
		} else {
			facts = append(facts, "covers "+v.Covers.String())
		}
	}
	switch v.Duplicates {
	case store.DupAlways, store.DupRecords:
		facts = append(facts, v.Duplicates)
	case store.DupCounted:
		facts = append(facts, "counted as duplicates")
	}
	return facts
}

// dupWord names a duplicates decision in a table: "always", "a separate record", "counted as a duplicate".
func dupWord(d string) string {
	switch d {
	case store.DupRecords:
		return "a separate record"
	case store.DupCounted:
		return "counted as a duplicate"
	}
	return d
}

// dupCopies counts the copies the changed decisions cover.
func dupCopies(dups []store.DupChange) int {
	n := 0
	for _, d := range dups {
		if !d.Unchanged {
			n += len(d.Copies)
		}
	}
	return n
}

// dupLists writes each changed decision (of replaced ones only when replaced is set, of the others when not): every
// copy of its content, those named marked, then what it means.
func (e *env) dupLists(dups []store.DupChange, roots []string, replaced, dry bool) {
	r := e.view
	for _, d := range dups {
		if d.Unchanged || d.Replaces != replaced {
			continue
		}
		rows := make([]view.FileRow, len(d.Copies))
		for i, p := range d.Copies {
			root, rel := view.SplitRoot(roots, p)
			rows[i] = view.FileRow{Root: root, Rel: rel}
			if slices.Contains(d.Named, p) {
				rows[i].Note = "(named)"
			}
		}
		r.Files(view.FileList{Rows: rows})
		var what string
		switch d.Now {
		case store.DupAlways:
			what = "these copies no longer count as duplicates; filo file set FILE --duplicates counted undoes it"
			if dry {
				what = "these copies would no longer count as duplicates"
			}
		case store.DupRecords:
			what = "the copies named are kept as separate records, each with its own retention; filo file set FILE " +
				"--duplicates counted undoes it"
			if dry {
				what = "the copies named would be kept as separate records, each with its own retention"
			}
		default:
			what = "these copies count as duplicates again"
			if dry {
				what = "these copies would count as duplicates again"
			}
		}
		r.Count(view.Neutral, what)
	}
}

// rowRoots are the roots of the rows, each once.
func rowRoots(rows []store.SetRow) []string {
	var out []string
	seen := map[string]bool{}
	for _, row := range rows {
		if !seen[row.RootPath] {
			seen[row.RootPath] = true
			out = append(out, row.RootPath)
		}
	}
	return out
}

func changedRows(rows []store.SetRow) []store.SetRow {
	var out []store.SetRow
	for _, row := range rows {
		if !row.Unchanged {
			out = append(out, row)
		}
	}
	return out
}

// none shows an empty value.
func none(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// retentionText shows a retention: a policy with its value ("bills (7y)"), or the retention itself.
func retentionText(ret, policyValue string, policy bool) string {
	switch {
	case ret == "":
		return "none"
	case !policy:
		return ret
	case policyValue == "":
		return ret + " (no value yet)"
	}
	return ret + " (" + policyValue + ")"
}

// setTable lists rows with was and now for each field given, and until, the file last.
func (e *env) setTable(v store.SetValues, rows []store.SetRow) {
	var over []view.Over
	var cols []view.Column
	pair := func(name string) {
		over = append(over, view.Over{Header: name, Columns: 2})
		cols = append(cols, view.Column{Header: "was"}, view.Column{Header: "now"})
	}
	if v.SetFileDate {
		pair("file_date")
	}
	if v.SetRetention {
		pair("retention")
	}
	if v.SetTrigger {
		pair("trigger")
	}
	if v.SetCovers {
		pair("covers")
	}
	pair("until")
	list := make([]view.FileRow, len(rows))
	for i, row := range rows {
		var cells []string
		if v.SetFileDate {
			cells = append(cells, none(row.OldFileDate), none(row.FileDate))
		}
		if v.SetRetention {
			cells = append(cells, retentionText(row.OldRetention, row.OldPolicyValue, store.IsPolicyRef(row.OldRetention)),
				retentionText(row.Retention, row.PolicyValue, store.IsPolicyRef(row.Retention)))
		}
		if v.SetTrigger {
			cells = append(cells, none(row.OldTrigger), none(row.Trigger))
		}
		if v.SetCovers {
			cells = append(cells, none(row.OldCovers.String()), none(row.Covers.String()))
		}
		cells = append(cells, none(row.OldUntil), none(row.Until))
		fr := view.FileRow{Root: row.RootPath, Rel: row.Path, Cells: cells}
		if rule := row.RulePath(); rule != "" {
			fr.Note = "(set by rule " + rule + ")"
		}
		list[i] = fr
	}
	e.view.Files(view.FileList{Columns: cols, Over: over, Rows: list, ByRoot: true})
}

// confirmSet shows what would be replaced, with was and now: the files' stored values, and the contents' duplicates
// decisions; then the files and contents given values for the first time, and those that have them already; then it
// asks once (-y answers yes; with no terminal nothing changes, and it says so).
func (e *env) confirmSet(ctx context.Context, v store.SetValues, res store.SetResult, yes bool) (bool, error) {
	r := e.view
	rows := res.Rows
	retFlags := v.SetFileDate || v.SetRetention || v.SetTrigger || v.SetCovers
	var replaced, first, already []store.SetRow
	clears := 0
	for _, row := range rows {
		switch {
		case row.Unchanged:
			already = append(already, row)
		case row.Replaces:
			replaced = append(replaced, row)
		default:
			first = append(first, row)
		}
		if row.Clears {
			clears++
		}
	}
	var dupReplaced []store.DupChange
	for _, d := range res.Dups {
		if d.Replaces {
			dupReplaced = append(dupReplaced, d)
		}
	}
	changed := len(replaced) + len(first)
	r.Heading("Set", view.Where{Roots: rowRoots(rows)}, append(setFacts(v),
		view.Plural(int64(len(rows)), "file", "files"))...)
	if len(replaced) > 0 {
		r.Blank()
		r.Note(view.Attention, view.Plural(int64(len(replaced)), "file has values", "files have values")+
			" that would be replaced:")
		e.setTable(v, replaced)
	}
	if len(dupReplaced) > 0 {
		r.Blank()
		r.Note(view.Attention, view.Plural(int64(len(dupReplaced)), "content has a duplicates decision",
			"contents have a duplicates decision")+" that would be replaced:")
		var list []view.FileRow
		for _, d := range dupReplaced {
			for _, p := range d.Named {
				root, rel := view.SplitRoot(rowRoots(rows), p)
				list = append(list, view.FileRow{Root: root, Rel: rel, Cells: []string{dupWord(d.Was), dupWord(d.Now)}})
			}
		}
		r.Files(view.FileList{Columns: []view.Column{{Header: "was"}, {Header: "now"}},
			Over: []view.Over{{Header: "duplicates", Columns: 2}}, Rows: list, ByRoot: true})
		if n := dupCopies(dupReplaced); n > 0 {
			r.Count(view.Neutral, "about the content: it applies to "+view.Plural(int64(n), "copy", "copies"))
		}
	}
	if res.DupsChanged() > len(dupReplaced) {
		r.Blank()
		e.dupLists(res.Dups, rowRoots(rows), false, true)
	}
	names := func(rs []store.SetRow) string {
		var out []string
		for i, row := range rs {
			if i == 10 {
				out = append(out, fmt.Sprintf("%d more", len(rs)-10))
				break
			}
			out = append(out, path.Base(row.Path))
		}
		return joinAnd(out)
	}
	if retFlags && (len(first) > 0 || len(already) > 0 || clears > 0) {
		r.Blank()
		if len(first) > 0 {
			r.Count(view.Neutral, view.Plural(int64(len(first)), "file gets them", "files get them")+
				" for the first time: "+names(first))
		}
		if len(already) > 0 {
			r.Count(view.Neutral, view.Plural(int64(len(already)), "file has them", "files have them")+
				" already: "+names(already))
		}
		if clears > 0 {
			r.Count(view.Neutral, view.Plural(int64(clears), "file", "files")+" will need a retention again")
		}
	}
	var parts []string
	switch {
	case len(replaced) == 0:
	case clears > 0 && clears == changed:
		parts = append(parts, "clear the retention of "+view.Plural(int64(clears), "file", "files"))
	case changed > len(replaced):
		parts = append(parts, "replace the values of "+view.Plural(int64(len(replaced)), "file", "files")+
			" and set "+strconv.Itoa(changed))
	default:
		parts = append(parts, "replace the values of "+view.Plural(int64(len(replaced)), "file", "files"))
	}
	if len(dupReplaced) > 0 {
		parts = append(parts, "replace the duplicates decision of "+view.Plural(int64(len(dupReplaced)), "content",
			"contents"))
	}
	question := strings.Join(parts, ", and ")
	question = strings.ToUpper(question[:1]) + question[1:]
	relist := func() {
		if changed > 0 {
			e.setTable(v, changedRows(rows))
		}
		e.dupLists(res.Dups, rowRoots(rows), true, true)
		e.dupLists(res.Dups, rowRoots(rows), false, true)
	}
	return e.confirmChange(ctx, question+"?", yes, relist)
}
