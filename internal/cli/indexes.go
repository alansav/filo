package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/alansav/filo/internal/locate"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tagindex"
	"github.com/alansav/filo/internal/view"
)

// filo indexes (docs/design/tag-index-pages.md): HTML pages that list the files under a directory by tag, kept up to
// date by Filo. With no subcommand it lists the indexes; add declares one and writes its pages, remove stops keeping
// one and removes its files (asking first), refresh writes the pages again.

const indexesUsage = "filo indexes | add DIR [--page NAME] | remove DIR [--page NAME] [-y] [--dry-run] | " +
	"refresh [DIR] [--page NAME]"

// defaultIndexName is the name of an index given none: index.html and .index/.
const defaultIndexName = "index"

func (e *env) indexes(ctx context.Context, dbBefore string, args []string) error {
	sub, rest := rootsSub(args)
	fl := e.flags("indexes")
	db := dbFlag(fl, dbBefore)
	name := fl.String("page", "", "")
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "indexes", rest)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	// [min, max] arguments: add and remove need their DIR (docs/design/commands.md: an omitted DIR
	// means every root, which makes no sense for one index); refresh without one refreshes every index.
	want := map[string][2]int{"": {0, 0}, "add": {1, 1}, "remove": {1, 1}, "refresh": {0, 1}}
	n, known := want[sub]
	if !known {
		return usageError{fmt.Sprintf("unknown indexes command %q; see filo help indexes", sub)}
	}
	switch {
	case len(pos) < n[0] && (sub == "add" || sub == "remove"):
		return usageError{"indexes " + sub + " needs the DIR the index is in"}
	case len(pos) > n[1]:
		return usageError{"wrong number of arguments: " + indexesUsage}
	case sub == "" && *name != "":
		return usageError{"--page is for indexes add, remove and refresh"}
	case (*yes || *dry) && sub != "remove":
		return usageError{"-y and --dry-run are for indexes remove"}
	}
	if len(pos) > 0 {
		if err := checkTilde("DIR", pos[0]); err != nil {
			return err
		}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	e.indexesDone = true // each subcommand writes, or reports, the pages itself
	arg := ""
	if len(pos) > 0 {
		arg = pos[0]
	}
	switch sub {
	case "add":
		n := *name
		if n == "" {
			n = defaultIndexName
		}
		return e.indexAdd(ctx, s, arg, n)
	case "remove":
		return e.indexRemove(ctx, s, arg, *name, *yes)
	case "refresh":
		return e.indexRefresh(ctx, s, pos, *name)
	}
	return e.indexList(ctx, s)
}

// indexDir finds the root and the directory relative to it that DIR names, which must be a directory on the disk.
func indexDir(ctx context.Context, s *store.Store, arg string) (store.Root, string, error) {
	p, err := filepath.Abs(arg)
	if err != nil {
		return store.Root{}, "", err
	}
	return locate.IndexDir(ctx, s, p)
}

func (e *env) indexAdd(ctx context.Context, s *store.Store, arg, name string) error {
	if !store.ValidIndexName(name) {
		return usageError{fmt.Sprintf("--page %s: %v", name, store.ErrIndexName)}
	}
	root, dir, err := indexDir(ctx, s, arg)
	if err != nil {
		return err
	}
	ix, err := tagindex.Add(ctx, s, root, dir, name, now())
	var exists tagindex.ExistsError
	switch {
	case errors.Is(err, tagindex.ErrSkipped):
		return fmt.Errorf("%s is skipped by its root's settings (hidden or ignored), so its files are not in the "+
			"register; filo roots include or filo roots set --include-hidden changes them", store.AbsPath(root.Path, dir))
	case errors.As(err, &exists):
		return fmt.Errorf("%s exists already: give another name with --page", e.indexPath(root.Path, exists.Rel))
	case errors.Is(err, store.ErrIndexExists):
		return fmt.Errorf("%s has an index named %s already, in some case (filo indexes lists them)",
			store.AbsPath(root.Path, dir), name)
	case err != nil:
		return err
	}
	o, err := tagindex.Update(ctx, s, ix, true, now(), e.othersFor(ctx, s)(ix))
	if err != nil {
		return err
	}
	r := e.view
	r.Heading("Index added", view.Where{Roots: []string{root.Path}}, ix.Rel(ix.Page()),
		report.Plural(int64(len(o.Data.Files)), "file", "files"), report.Plural(int64(o.Data.Tags()), "tag", "tags"),
		report.Plural(int64(o.Pages), "page", "pages"))
	r.Count(view.Neutral, "its pages are in "+ix.Rel(ix.PagesDir())+"/; scans skip both")
	if n := len(o.Data.Untagged); n > 0 {
		listed := ` no tags: they are listed on the page "no tags"`
		if n == 1 {
			listed = ` no tags: it is listed on the page "no tags"`
		}
		r.Count(view.Neutral, report.Plural(int64(n), "file has", "files have")+listed)
	}
	if o.Failed() {
		e.indexProblems(o.Result.Problems, ix)
		r.Blank()
		r.Next("Next: move aside what is listed, then filo indexes refresh " + shellQuote(ix.DirAbs()))
		return errReported
	}
	r.Blank()
	r.Next("Next: open " + r.Tilde(ix.Abs(ix.Page())) + " in a browser")
	return nil
}

// indexProblems lists what writing or removing an index's files left alone.
func (e *env) indexProblems(ps []tagindex.Problem, ix store.TagIndex) {
	for _, p := range ps {
		where, why := ix.Rel(p.Path), p.Why
		if p.Path == "" {
			where, why = e.indexPath(ix.RootPath, ix.Rel(ix.Page())), "not written: "+p.Why
		}
		e.view.Count(view.Attention, where+" "+why)
	}
}

// indexPath names a path of an index in a line: relative to the heading's root.
func (e *env) indexPath(root, rel string) string {
	if rel == "." || rel == "" {
		return e.view.Tilde(root)
	}
	return e.view.Path(root, rel)
}

func (e *env) indexList(ctx context.Context, s *store.Store) error {
	all, err := s.TagIndexes(ctx)
	if err != nil {
		return err
	}
	r := e.view
	if len(all) == 0 {
		r.Heading("Indexes", view.Where{}, "none yet")
		r.Blank()
		r.Next("Next: filo indexes add DIR [--page NAME] writes the pages of a directory's files by tag")
		return nil
	}
	e.othersFor(ctx, s) // reads the other devices' written files once
	statuses, err := share.IndexStatuses(ctx, s, *e.written)
	if err != nil {
		return err
	}
	var roots []string
	var rows []view.TableRow
	var flagged []store.TagIndex
	removed := 0
	for _, st := range statuses {
		ix := st.Index
		roots = append(roots, ix.RootPath)
		written := "never written"
		switch {
		case st.WrittenBy != "":
			written = "written " + report.Time(st.WrittenUTC) + " by " + st.WrittenBy
		case st.WrittenUTC != "":
			written = "written " + report.Time(st.WrittenUTC)
		}
		var notes []string
		if st.Shared {
			with := append([]string{st.Sharing.Me + " (this device)"}, st.Sharing.Devices...)
			notes = append(notes, "in the synced directory "+r.Tilde(st.Sharing.Dir.Abs())+", with "+joinAnd(with))
		}
		files := report.Plural(int64(st.Files), "file", "files")
		if st.RemovedBy != "" {
			left := st.PagesLeft
			row := view.TableRow{Cells: []string{files, "", written},
				Attention: "removed on " + st.RemovedBy, Notes: notes,
				Below: []string{report.Plural(int64(left), "page", "pages") + " this device wrote " +
					map[bool]string{true: "is", false: "are"}[left == 1] + " left: filo indexes remove removes " +
					map[bool]string{true: "it", false: "them"}[left == 1]}}
			rows = append(rows, row)
			flagged = append(flagged, ix)
			removed++
			continue
		}
		tagCount := ""
		if st.Tags >= 0 {
			tagCount = report.Plural(int64(st.Tags), "tag", "tags")
		}
		row := view.TableRow{Cells: []string{files, tagCount, written}, Notes: notes}
		if st.Problem != "" {
			row.Attention = "not up to date"
			row.Below = []string{st.Problem}
			flagged = append(flagged, ix)
		}
		rows = append(rows, row)
	}
	facts := []string{report.Count(int64(len(all)))}
	if len(flagged) > 0 {
		facts = append(facts, report.Plural(int64(len(flagged)), "needs attention", "need attention"))
	}
	r.Heading("Indexes", view.Where{Roots: roots}, facts...)
	for i, ix := range all { // after the heading: with one root, the names are relative to it
		rows[i].Name = r.Path(ix.RootPath, ix.Rel(ix.Page()))
	}
	r.Blank()
	r.Table(rows, true, true)
	r.Blank()
	switch {
	case len(flagged) == 0:
		r.Next("Next: open an index's page in a browser")
	case len(flagged) == 1 && removed == 1:
		r.Next("Next: filo indexes remove " + shellQuote(flagged[0].DirAbs()))
	case len(flagged) == 1:
		r.Next("Next: move aside what is flagged, then filo indexes refresh " + shellQuote(flagged[0].DirAbs()))
	case removed == len(flagged):
		r.Next("Next: filo indexes remove DIR for each")
	default:
		r.Next("Next: move aside what is flagged, then filo indexes refresh (filo indexes remove for one removed " +
			"on another device)")
	}
	return nil
}

// findIndex is the index on DIR named name, or its only one when name is "". With gone, a directory no longer on
// the disk, or on a root that cannot be reached (not mounted), is found by its path alone, so its index can still be
// removed.
func findIndex(ctx context.Context, s *store.Store, arg, name string, gone bool) (store.TagIndex, error) {
	p, err := filepath.Abs(arg)
	if err != nil {
		return store.TagIndex{}, err
	}
	ix, err := locate.Index(ctx, s, p, name, gone)
	var several locate.SeveralIndexesError
	if errors.As(err, &several) {
		return ix, usageError{fmt.Sprintf("%s has %d indexes, %s: give one with --page", several.Where,
			len(several.Names), joinAnd(several.Names))}
	}
	return ix, err
}

func (e *env) indexRemove(ctx context.Context, s *store.Store, arg, name string, yes bool) error {
	ix, err := findIndex(ctx, s, arg, name, true)
	if err != nil {
		return err
	}
	if done, err := e.indexRemoveAway(ctx, s, ix, yes); done || err != nil {
		return err
	}
	others := e.othersFor(ctx, s)(ix)
	files, left := tagindex.Plan(ix, others)
	// What is listed is what will be removed: the files this device wrote, and those other devices did (others).
	shown := tagindex.AdoptedByPath(ix, others)
	r := e.view
	r.Heading("Remove index", view.Where{Roots: []string{ix.RootPath}}, ix.Rel(ix.Page()),
		report.Plural(int64(files), "file", "files"))
	r.Blank()
	inPages := 0
	mainPage := false
	for p, h := range shown.Files {
		switch {
		case h == "":
		case p == ix.Page():
			mainPage = true
		default:
			inPages++
		}
	}
	var rows []view.TableRow
	if mainPage {
		rows = append(rows, view.TableRow{Name: r.Path(ix.RootPath, ix.Rel(ix.Page()))})
	}
	if _, ok := shown.Files[ix.PagesDir()]; ok {
		rows = append(rows, view.TableRow{Name: r.Path(ix.RootPath, ix.Rel(ix.PagesDir())) + "/",
			Cells: []string{report.Plural(int64(inPages), "file", "files") + ": its pages and " + tagindex.Style}})
	}
	r.HeadedTable(nil, rows)
	pagesDir := ix.Rel(ix.PagesDir())
	for _, p := range left {
		text := r.Path(ix.RootPath, ix.Rel(p.Path)) + " " + p.Why
		if strings.HasPrefix(p.Path, ix.PagesDir()+"/") {
			text += ", and so does " + r.Path(ix.RootPath, pagesDir) + "/"
		}
		r.Count(view.Attention, text)
	}
	ok, err := e.confirmChange(ctx, "Remove the index and its "+report.Plural(int64(files), "file", "files")+"?",
		yes, nil)
	if err != nil || !ok {
		return err
	}
	res := tagindex.Remove(ix, others)
	if err := s.RemoveTagIndex(ctx, ix.ID); err != nil {
		return err
	}
	if len(res.Problems) == 0 {
		r.Outcome("Done", "removed "+r.Path(ix.RootPath, ix.Rel(ix.Page()))+" and "+r.Path(ix.RootPath, pagesDir)+"/")
		return nil
	}
	// "Done   removed 12 files · records/.tags/ kept, with the 1 file that is not Filo's"
	// (docs/design/tag-index-pages.md): a directory kept is named with what kept it, listed above the question; anything
	// else left is listed.
	facts := []string{"removed " + report.Plural(int64(res.Removed), "file", "files")}
	var rest []tagindex.Problem
	for _, p := range res.Problems {
		if p.Path == "" || shown.Files[p.Path] != "" || !strings.HasPrefix(p.Why, "holds files") {
			rest = append(rest, p)
			continue
		}
		n := 0
		for _, l := range left {
			if strings.HasPrefix(l.Path, p.Path+"/") {
				n++
			}
		}
		kept := r.Path(ix.RootPath, ix.Rel(p.Path)) + "/ kept"
		if n > 0 {
			kept += ", with the " + report.Plural(int64(n), "file that is", "files that are") + " not Filo's"
		}
		facts = append(facts, kept)
	}
	r.Outcome("Done", facts...)
	e.indexProblems(rest, ix)
	return errReported
}

// indexRemoveAway removes an index whose files cannot be removed, and reports done: when its root cannot be reached
// (a drive not mounted, lost or formatted), only after saying so and asking, since its files, should they come back,
// are no longer Filo's and the next scan registers them; when its directory is gone from a root that is there, its
// files went with it, and removing it is only removing the record. Otherwise it does nothing and remove goes on.
func (e *env) indexRemoveAway(ctx context.Context, s *store.Store, ix store.TagIndex, yes bool) (bool, error) {
	away, err := tagindex.AwayOf(ctx, s, ix)
	if err != nil {
		return false, err
	}
	r := e.view
	if !away.Unreachable {
		if !away.Gone {
			return false, nil
		}
		r.Heading("Remove index", view.Where{Roots: []string{ix.RootPath}}, ix.Rel(ix.Page()), "0 files")
		r.Count(view.Neutral, e.indexPath(ix.RootPath, ix.Dir)+" is gone, and its pages with it")
		ok, err := e.confirmChange(ctx, "Remove the index?", yes, nil)
		if err != nil || !ok {
			return true, err
		}
		if err := s.RemoveTagIndex(ctx, ix.ID); err != nil {
			return true, err
		}
		r.Outcome("Done", "removed the index")
		return true, nil
	}
	r.Heading("Remove index", view.Where{Roots: []string{ix.RootPath}}, ix.Rel(ix.Page()))
	r.Blank()
	r.Count(view.Attention, "its files cannot be removed: "+away.Why)
	r.Count(view.Attention, "removing the index anyway leaves them: should they come back, they are no longer "+
		"Filo's, and the next scan registers them as your files")
	ok, err := e.confirmChange(ctx, "Remove the index anyway, leaving its files?", yes, nil)
	if err != nil || !ok {
		return true, err
	}
	if err := s.RemoveTagIndex(ctx, ix.ID); err != nil {
		return true, err
	}
	r.Outcome("Done", "removed the index", "its files were left where they were")
	return true, nil
}

func (e *env) indexRefresh(ctx context.Context, s *store.Store, pos []string, name string) error {
	var outs []tagindex.Outcome
	if len(pos) == 0 && name == "" {
		var err error
		if outs, err = tagindex.UpdateAll(ctx, s, true, now(), e.othersFor(ctx, s)); err != nil {
			return err
		}
	} else {
		if len(pos) == 0 {
			return usageError{"indexes refresh --page NAME needs the DIR the index is in"}
		}
		ix, err := findIndex(ctx, s, pos[0], name, false)
		if err != nil {
			return err
		}
		if ix.RemovedBy != "" {
			return fmt.Errorf("%s was removed on %s: filo indexes remove %s removes the pages this device wrote",
				e.indexPath(ix.RootPath, ix.Rel(ix.Page())), s.DeviceName(ctx, ix.RemovedBy), shellQuote(ix.DirAbs()))
		}
		o, err := tagindex.Update(ctx, s, ix, true, now(), e.othersFor(ctx, s)(ix))
		if err != nil {
			return err
		}
		outs = []tagindex.Outcome{o}
	}
	r := e.view
	if len(outs) == 0 {
		r.Heading("Refreshed", view.Where{}, "no index yet")
		r.Blank()
		r.Next("Next: filo indexes add DIR [--page NAME]")
		return nil
	}
	var roots []string
	for _, o := range outs {
		roots = append(roots, o.Index.RootPath)
	}
	r.Heading("Refreshed", view.Where{Roots: roots}, report.Plural(int64(len(outs)), "index", "indexes"))
	names := make([]string, len(outs))
	w := 0
	for i, o := range outs {
		names[i] = r.Path(o.Index.RootPath, o.Index.Rel(o.Index.Page()))
		w = max(w, utf8.RuneCountInString(names[i]))
	}
	failed := false
	for i, o := range outs {
		pad := names[i] + strings.Repeat(" ", w-utf8.RuneCountInString(names[i])) + "   "
		res := o.Result
		switch {
		case o.Failed():
			failed = true
			r.Count(view.Attention, pad+"not brought up to date: "+res.ProblemIn(o.Index))
		case res.Written == 0 && res.Removed == 0:
			r.Count(view.Neutral, pad+"up to date")
		default:
			facts := []string{report.Plural(int64(res.Written), "page written", "pages written")}
			if res.Removed > 0 {
				facts = append(facts, report.Plural(int64(res.Removed), "removed", "removed"))
			}
			r.Count(view.Done, pad+r.Join(facts...))
		}
	}
	if failed {
		r.Blank()
		r.Next("Next: move aside what is listed, then filo indexes refresh again")
		return errReported
	}
	return nil
}

// refreshIndexes brings every index up to date at the end of a run that changed the register
// (docs/design/tag-index-pages.md, "When the pages are written"), saying nothing when that works. An index that could
// not be brought up to date is one line on stderr, and the run exits 1; the run's own change stands.
func (e *env) refreshIndexes(ctx context.Context, s *store.Store) {
	if e.indexesDone || !s.Changed() {
		return
	}
	outs, err := tagindex.UpdateAll(ctx, s, false, now(), e.othersFor(ctx, s))
	if err != nil {
		e.errorLine("the change is made, but the tag indexes were not brought up to date: " + err.Error())
		e.indexFailed = true
		return
	}
	for _, o := range outs {
		if o.Failed() {
			e.errorLine("the change is made, but " + e.view.Tilde(o.Index.Abs(o.Index.Page())) +
				" was not brought up to date: " + o.Result.ProblemIn(o.Index) + " (filo indexes lists it)")
			e.indexFailed = true
		}
	}
}

// othersFor gives, for an index, the files the other trusted devices sharing its synced directory list as written
// for it (docs/design/tag-index-pages.md, "A tag index in a synced directory"), read once a run. A list that cannot
// be read is a warning, and counts for nothing.
func (e *env) othersFor(ctx context.Context, s *store.Store) func(store.TagIndex) tagindex.Others {
	if e.written == nil {
		w, err := share.ReadWritten(ctx, s)
		if err != nil {
			e.errorLine("warning: reading the tag index files other devices wrote: " + err.Error())
		}
		for _, p := range w.Problems {
			e.errorLine("warning: " + p)
		}
		e.written = &w
	}
	return func(ix store.TagIndex) tagindex.Others { return tagindex.Others(e.written.For(ix)) }
}
