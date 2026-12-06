package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/export"
	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// now is the clock for keep_until dates; tests replace it.
var now = time.Now

func today() string { return retention.Today(now().Local()) }

// filterFor turns the DIR argument, if any, into a filter on the register and the place a heading names: the root
// DIR is in and the directory under it, or every root when there is no DIR.
func filterFor(ctx context.Context, s *store.Store, pos []string) (store.Filter, view.Where, error) {
	if len(pos) == 0 {
		roots, err := s.Roots(ctx)
		if err != nil {
			return store.Filter{}, view.Where{}, err
		}
		var w view.Where
		for _, r := range roots {
			w.Roots = append(w.Roots, r.Path)
		}
		return store.Filter{}, w, nil
	}
	root, scope, err := s.Resolve(ctx, pos[0])
	if err != nil {
		return store.Filter{}, view.Where{}, err
	}
	return store.Filter{RootID: root.ID, Scope: scope}, view.Where{Roots: []string{root.Path}, Under: scope}, nil
}

// export is filo export [DIR] -o FILE, the combined CSV (kind ""), and filo duplicates export [DIR] -o FILE (kind
// "duplicates"): the CSVs a person edits and gives back.
func (e *env) export(ctx context.Context, dbBefore, kind string, args []string) error {
	name, help := "export", "export"
	if kind != "" {
		name, help = kind+" export", kind
	}
	fl := e.flags(name)
	db := dbFlag(fl, dbBefore)
	out := outputFlag(fl)
	noScan := fl.Bool("no-scan", false, "")
	workers := fl.Int("workers", reconcile.DefaultWorkers, "")
	inGit := fl.Bool("in-git", false, "")
	inSynced := fl.Bool("in-synced", false, "")
	pos, err := e.parse(fl, help, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return usageError{name + " takes at most one DIR"}
	}
	if err := checkWorkers(fl, *workers, *noScan); err != nil {
		return err
	}
	if *out == "" {
		return usageError{name + " needs -o FILE: the CSV is written to a file, never to the terminal"}
	}
	if err := checkTildes("DIR", pos...); err != nil {
		return err
	}
	if err := checkTilde("-o", *out); err != nil {
		return err
	}
	csvPath, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	if err := export.CheckPlace(csvPath, *inGit, *inSynced); err != nil {
		return err
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	if err := export.CheckJoined(csvPath, *inSynced, e.syncedDirs); err != nil {
		return err
	}
	f, where, err := filterFor(ctx, s, pos)
	if err != nil {
		return err
	}
	// Asked once the command is known to be able to run, and before any work, so a no costs nothing
	// (docs/design/lifespan.md).
	asked, ok, err := e.askReplace(ctx, csvPath, s.DBPath())
	if err != nil || !ok {
		return err
	}
	// A scan first, so the CSV holds the files as they are now (docs/design/lifespan.md, "A scan first").
	var notScanned string
	if *noScan {
		held := f // a combined export holds DIR; a duplicates export every root (a group's copies can be anywhere)
		if kind == "duplicates" {
			held = store.Filter{}
		}
		if notScanned, err = lastScanLine(ctx, s, held); err != nil {
			return err
		}
	} else {
		scanned, err := e.scanFirst(ctx, s, kind, pos, *workers)
		if err != nil {
			return err
		}
		if scanned {
			e.view.Blank()
		}
	}
	if kind == "duplicates" {
		return e.exportDuplicates(ctx, s, f, where, csvPath, asked, notScanned)
	}
	return e.exportFiles(ctx, s, f, where, csvPath, asked, notScanned)
}

// markedLine is the line an export shows when it read file_dates from the file names.
func markedLine(v *view.Renderer, suggested int) {
	if suggested > 0 {
		v.Count(view.Attention, view.Plural(int64(suggested), "file_date", "file_dates")+
			" read from the file name, marked !: remove the ! "+pluralWord(suggested, "to accept it",
			"from each one you accept"))
	}
}

// scanFirst is an export's scan (docs/design/lifespan.md, "A scan first"): a combined export of DIR scans DIR; a
// duplicates export scans every root, since a duplicate group's copies can be anywhere. Its output is exactly filo
// scan's, Next: filo report included when it found something, so nothing it found is hidden. A root that fails to
// scan stops the export, so a missing disk never gives a CSV that looks complete. scanned is false when there was
// nothing to scan (no roots), so nothing was shown.
func (e *env) scanFirst(ctx context.Context, s *store.Store, kind string, pos []string, workers int) (scanned bool,
	err error) {
	dir := ""
	if kind != "duplicates" && len(pos) == 1 {
		dir = pos[0]
	}
	err = e.scanWhere(ctx, s, reconcile.Options{Workers: workers}, dir)
	switch {
	case errors.Is(err, errNoRoots):
		return false, nil
	case err == nil:
		return true, nil
	case ctx.Err() != nil: // whatever error the interrupted scan returned (SQLite has its own)
		return false, errors.New("interrupted; nothing was exported")
	case errors.Is(err, errReported): // the failed roots are on stdout, and named on stderr by scanAll
		return false, errors.New("nothing exported: a root could not be scanned; fix it, or export with --no-scan " +
			"from the register as it is")
	}
	return false, fmt.Errorf("nothing exported: %w", err)
}

// lastScanLine is the line an export or filo find with --no-scan shows: what it shows is as of the last scan that
// covered the place f names, a directory in a root or every root (the oldest of them, when there are several), or
// says that one was never scanned. A scan of a directory inside a root covers only that directory.
func lastScanLine(ctx context.Context, s *store.Store, f store.Filter) (string, error) {
	never, oldest, err := export.LastScan(ctx, s, f)
	switch {
	case err != nil:
		return "", err
	case never != "":
		return "not scanned first, and " + never + " has never been scanned whole", nil
	case oldest == "":
		return "", nil
	}
	return "not scanned first: as of the last scan, " + report.Time(oldest), nil
}

// notScannedLine shows lastScanLine's line, if there is one.
func notScannedLine(v *view.Renderer, line string) {
	if line != "" {
		v.Count(view.Neutral, line)
	}
}

func (e *env) update(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("update")
	db := dbFlag(fs, dbBefore)
	dry := dryRunFlag(fs)
	yes := yesFlag(fs)
	pos, err := e.parse(fs, "update", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) != 1 {
		return usageError{"update takes exactly one FILE"}
	}
	if err := checkTilde("FILE", pos[0]); err != nil {
		return err
	}
	path, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	data, err := sheet.ReadFile(path)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	parsed, err := export.ReadUpdate(ctx, s, path, data)
	if errors.Is(err, export.ErrDuplicatesCSV) {
		return fmt.Errorf("%s is a duplicates CSV: filo update records retentions and tags only; carry it out with "+
			"filo duplicates apply %s", path, shellQuote(path))
	}
	if err != nil {
		return err
	}
	return e.updateFiles(ctx, s, path, parsed, *dry, *yes)
}

// csvFacts are an update heading's facts: the CSV's name, its export (when the rows name one), and a count.
func csvFacts(path string, exports []int64, count string) []string {
	facts := []string{filepath.Base(path)}
	if len(exports) == 1 {
		facts = append(facts, fmt.Sprintf("export #%d", exports[0]))
	}
	return append(facts, count)
}

// nowPast lists the files a change left past their retention, with the hint to check for a typo
// (docs/design/retention-csv-columns.md, "Past dates are accepted"), after a blank line; nothing when there are none.
// It shows limit of them before "… N more" (0: all).
func nowPast(r *view.Renderer, roots []string, past []store.Past, dry bool, limit int) {
	n := len(past)
	if n == 0 {
		return
	}
	// A trigger column only when a trigger is part of why (docs/design/triggers.md): a fired one may have ended it.
	columns := []view.Column{{Header: "retention"}, {Header: "until"}}
	withTrigger := slices.ContainsFunc(past, func(p store.Past) bool { return p.Trigger != "" })
	if withTrigger {
		columns = []view.Column{{Header: "retention"}, {Header: "trigger"}, {Header: "until"}}
	}
	rows := make([]view.FileRow, n)
	for i, p := range past {
		root, rel := view.SplitRoot(roots, p.Path)
		rows[i] = view.FileRow{Root: root, Rel: rel, Cells: []string{p.Retention, p.KeepUntil}}
		if withTrigger {
			rows[i].Cells = []string{p.Retention, p.Trigger, p.KeepUntil}
		}
	}
	r.Blank()
	what := view.Plural(int64(n), "file is now past its", "files are now past their")
	if dry {
		what = view.Plural(int64(n), "file would be past its", "files would be past their")
	}
	r.Note(view.Attention, what+" retention. Check for a typo, such as 7d for 7y:")
	r.Files(view.FileList{Columns: columns, Rows: rows, Max: limit, More: "files", MoreOne: "file"})
}

// refusalProblems turns the rows the CSV reader refused and the rows or groups the register refused into one list in
// CSV line order, each file shown relative to its root and each group in the group column. When the CSV mixes rows
// from several exports, a group's reason names its export too, since a group number alone would be ambiguous.
func refusalProblems(roots []string, problems []sheet.Problem, refusals []store.Refusal) []view.Problem {
	exports := map[int64]bool{}
	for _, rf := range refusals {
		if rf.Export != 0 {
			exports[rf.Export] = true
		}
	}
	var out []view.Problem
	for _, p := range problems {
		out = append(out, view.Problem{Line: p.Line, Reason: view.Says(p.Msg)})
	}
	for _, rf := range refusals {
		p := view.Problem{Line: rf.Line, Group: int(rf.Group)}
		why := rf.Reason
		if rf.Path == "" {
			why = why.Prefix(fmt.Sprintf("file %d: ", rf.FileID))
		} else {
			p.Root, p.Rel = view.SplitRoot(roots, rf.Path)
		}
		if rf.Export != 0 && len(exports) > 1 {
			why = why.Prefix(fmt.Sprintf("export #%d: ", rf.Export)) // kept when there is no path too
		}
		p.Reason = reasonOf(why)
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b view.Problem) int { return a.Line - b.Line })
	return out
}

// clearList lists the retentions blank cells clear, each with the retention and date it had, max of them before
// "… N more" (0: all).
func clearList(r *view.Renderer, roots []string, cs []store.Clear, max int) {
	rows := make([]view.FileRow, len(cs))
	for i, c := range cs {
		row := view.FileRow{Cells: []string{c.Retention, c.KeepUntil}}
		if c.Path == "" {
			row.Label = fmt.Sprintf("file %d, no current path", c.FileID)
		} else {
			row.Root, row.Rel = view.SplitRoot(roots, c.Path)
		}
		rows[i] = row
	}
	r.Files(view.FileList{Columns: []view.Column{{Header: "retention"}, {Header: "until"}}, Rows: rows,
		Max: max, More: "files", MoreOne: "file"})
}

// showNewPolicies lists the policies a CSV names that do not exist yet (docs/design/named-retention-policies.md).
func showNewPolicies(r *view.Renderer, ps []store.NewPolicy) {
	showNewNames(r, "New policies", ps)
	r.Count(view.Neutral, "they have no value yet: their files need a retention until filo retention set NAME VALUE")
}

// showNewTriggers lists the triggers a CSV names that do not exist yet (docs/design/triggers.md, "Setting a file's
// trigger").
func showNewTriggers(r *view.Renderer, ts []store.NewPolicy) {
	showNewNames(r, "New triggers", ts)
	r.Count(view.Neutral, "they are created waiting, reviewed every "+store.DefaultReview+", with no description yet")
}

// showNewNames is a section of new names, each with how many rows name it.
func showNewNames(r *view.Renderer, title string, ps []store.NewPolicy) {
	names := make([]string, len(ps))
	width := 0
	for i, p := range ps {
		names[i] = p.Name
		width = max(width, len(p.Name))
	}
	r.Section(title, view.Count(int64(len(ps))), strings.Join(names, ", "))
	for _, p := range ps {
		r.Count(view.Neutral, p.Name+strings.Repeat(" ", width-len(p.Name)+3)+view.Plural(int64(p.Rows), "row",
			"rows"))
	}
}

// triggerRemovalList lists the files whose trigger a blank cell removes, with the trigger cell and the date they had.
func triggerRemovalList(r *view.Renderer, roots []string, ts []store.TriggerRemoval, max int) {
	rows := make([]view.FileRow, len(ts))
	for i, c := range ts {
		row := view.FileRow{Cells: []string{c.Trigger, c.KeepUntil}}
		if c.Path == "" {
			row.Label = fmt.Sprintf("file %d, no current path", c.FileID)
		} else {
			row.Root, row.Rel = view.SplitRoot(roots, c.Path)
		}
		rows[i] = row
	}
	r.Files(view.FileList{Columns: []view.Column{{Header: "trigger"}, {Header: "until"}}, Rows: rows,
		Max: max, More: "files", MoreOne: "file"})
}

// coverClearList lists the covers blank cells would clear: the cover and the date the file had.
func coverClearList(r *view.Renderer, roots []string, cs []store.CoverClear, max int) {
	rows := make([]view.FileRow, len(cs))
	for i, c := range cs {
		row := view.FileRow{Cells: []string{c.Covers, c.KeepUntil}}
		if c.Path == "" {
			row.Label = fmt.Sprintf("file %d, no current path", c.FileID)
		} else {
			row.Root, row.Rel = view.SplitRoot(roots, c.Path)
		}
		rows[i] = row
	}
	r.Files(view.FileList{Columns: []view.Column{{Header: "covers"}, {Header: "until"}}, Rows: rows,
		Max: max, More: "files", MoreOne: "file"})
}

// interruptedUpdate words a cancelled update: the transaction was not committed.
func interruptedUpdate(err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.New("interrupted; nothing was recorded")
	}
	return err
}

// askReplace decides whether an export may write csvPath (docs/design/lifespan.md, "An existing FILE is replaced
// only after asking"; see export.Existing). A path that does not exist: go ahead, with asked nil. A regular file: go
// ahead only if the person says yes at a terminal, with asked the file as it was when they said it; no, or Enter,
// prints "Nothing exported." and does not go ahead. Without a terminal, an error. -y does not answer this question:
// export has no -y.
func (e *env) askReplace(ctx context.Context, csvPath, dbPath string) (asked fs.FileInfo, ok bool, err error) {
	fi, err := export.Existing(csvPath, dbPath)
	if err != nil || fi == nil {
		return nil, err == nil, err
	}
	if !e.canPrompt() {
		return nil, false, fmt.Errorf("%s already exists; run filo export in a terminal to be asked before it is "+
			"replaced, or choose another name", csvPath)
	}
	yes, err := e.askOne(ctx, "Replace "+e.view.Tilde(csvPath)+"?", nil)
	if err != nil {
		return nil, false, interruptedUpdate(err) // "nothing was recorded": true of an export stopped here too
	}
	if !yes {
		e.view.Next("Nothing exported.")
		return nil, false, nil
	}
	return fi, true, nil
}
