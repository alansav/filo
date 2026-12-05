package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/alansav/filo/internal/duplicates"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// duplicates is filo duplicates: what is not counted as duplicates, and exclude and include to change it
// (docs/design/duplicates.md, "filo duplicates" and Output).
func (e *env) duplicates(ctx context.Context, dbBefore string, args []string) error {
	sub, rest := rootsSub(args)
	switch sub {
	case "":
		return e.duplicatesList(ctx, dbBefore, rest)
	case "export":
		return e.export(ctx, dbBefore, "duplicates", rest)
	case "apply":
		return e.duplicatesApply(ctx, dbBefore, rest)
	case "exclude", "include":
		fl := e.flags("duplicates " + sub)
		db := dbFlag(fl, dbBefore)
		pos, err := e.parse(fl, "duplicates", rest)
		if err != nil {
			return err
		}
		what := "DIR"
		if sub == "include" {
			what = "PATH"
		}
		if len(pos) != 1 {
			return usageError{"duplicates " + sub + " takes exactly one " + what}
		}
		if err := checkTilde(what, pos[0]); err != nil {
			return err
		}
		s, err := e.open(ctx, *db)
		if err != nil {
			return err
		}
		defer e.closeStore(s)
		if sub == "exclude" {
			return e.duplicatesExclude(ctx, s, pos[0])
		}
		return e.duplicatesInclude(ctx, s, pos[0])
	}
	return usageError{fmt.Sprintf("unknown duplicates command %q", sub)}
}

// duplicatesApply is filo duplicates apply FILE: it carries out a duplicates CSV (docs/design/duplicates.md).
func (e *env) duplicatesApply(ctx context.Context, dbBefore string, args []string) error {
	fl := e.flags("duplicates apply")
	db := dbFlag(fl, dbBefore)
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "duplicates", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) != 1 {
		return usageError{"duplicates apply takes exactly one FILE"}
	}
	if err := checkTilde("FILE", pos[0]); err != nil {
		return err
	}
	csvPath, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	if fi, err := os.Stat(csvPath); err != nil {
		return fmt.Errorf("open %s: %w", csvPath, errors.Unwrap(err))
	} else if fi.IsDir() {
		return usageError{pos[0] + " is a directory: duplicates apply takes the CSV from filo duplicates export"}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	return e.applyDuplicates(ctx, s, csvPath, *yes)
}

// duplicatesList lists the whole register's excluded directories, contents always and sets of records.
func (e *env) duplicatesList(ctx context.Context, dbBefore string, args []string) error {
	fl := e.flags("duplicates")
	db := dbFlag(fl, dbBefore)
	pos, err := e.parse(fl, "duplicates", args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usageError{"unknown duplicates command"}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	roots, err := registeredRoots(ctx, s)
	if err != nil {
		return err
	}
	dirs, err := s.ExcludedDirs(ctx)
	if err != nil {
		return err
	}
	always, records, err := s.AlwaysAndRecords(ctx)
	if err != nil {
		return err
	}
	r := e.view
	var facts []string
	if len(dirs) > 0 {
		facts = append(facts, report.Plural(int64(len(dirs)), "excluded directory", "excluded directories"))
	}
	if len(always) > 0 {
		facts = append(facts, report.Plural(int64(len(always)), "content marked always", "contents marked always"))
	}
	if len(records) > 0 {
		facts = append(facts, report.Plural(int64(len(records)), "set of identical files kept as separate files",
			"sets of identical files kept as separate files"))
	}
	if len(facts) == 0 {
		r.Heading("Not counted as duplicates", view.Where{Roots: roots}, "none")
		r.Blank()
		r.Next("Next: filo duplicates exclude DIR to leave out a directory that is a copy on purpose (a backup)")
		return nil
	}
	r.Heading("Not counted as duplicates", view.Where{Roots: roots}, facts...)
	if len(dirs) > 0 {
		r.Blank()
		r.Section("Excluded directories")
		for _, d := range dirs {
			r.Entry(2, store.AbsPath(d.RootPath, d.Path), report.Plural(d.Files, "file", "files"), report.Size(d.Bytes))
		}
	}
	if len(always) > 0 {
		r.Blank()
		r.Section("Contents marked always")
		for _, c := range always {
			g := view.DupGroup{Name: path.Base(c.Copies[0].Path), Each: report.Size(c.Size),
				Facts: []string{report.Plural(int64(len(c.Copies)), "copy", "copies")}}
			for _, cp := range c.Copies[:min(3, len(c.Copies))] { // they are often everywhere
				g.Copies = append(g.Copies, view.Copy{Root: cp.RootPath, Rel: cp.Path})
			}
			r.Dup(g)
			if more := len(c.Copies) - len(g.Copies); more > 0 {
				r.More(more, "copy", "copies")
			}
		}
	}
	if len(records) > 0 {
		r.Blank()
		r.Section("Kept as separate files")
		for _, set := range records {
			g := view.DupGroup{Name: path.Base(set.Copies[0].Path), Each: report.Size(set.Size),
				Facts: []string{report.Plural(int64(len(set.Copies)), "separate file", "separate files")}}
			for _, cp := range set.Copies { // a set is about those exact files
				g.Copies = append(g.Copies, view.Copy{Root: cp.RootPath, Rel: cp.Path, Note: duplicates.KeepNote(cp.Candidate)})
			}
			r.Dup(g)
		}
	}
	r.Blank()
	r.Next("Next: filo duplicates include PATH to count one as a duplicate again")
	return nil
}

// verb is one for a count of 1, else many.
func verb(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// groupChange words how many duplicate groups a change made: "41 duplicate groups fewer: 256 left", "1 duplicate
// group more: 297", "duplicate groups unchanged: 256".
func groupChange(before, after int) string {
	switch {
	case after < before:
		return report.Plural(int64(before-after), "duplicate group", "duplicate groups") + " fewer: " +
			report.Count(int64(after)) + " left"
	case after > before:
		return report.Plural(int64(after-before), "duplicate group", "duplicate groups") + " more: " +
			report.Count(int64(after))
	}
	return "duplicate groups unchanged: " + report.Count(int64(after))
}

// duplicatesExclude makes the files under DIR never count as duplicates. Nothing is deleted and one command undoes
// it, so it does not ask.
func (e *env) duplicatesExclude(ctx context.Context, s *store.Store, arg string) error {
	root, dir, err := s.Resolve(ctx, arg)
	if err != nil {
		return err
	}
	abs := store.AbsPath(root.Path, dir)
	x, err := duplicates.Exclude(ctx, s, root, dir, now())
	if err != nil {
		return err
	}
	r := e.view
	if x.Already {
		r.Heading("Already excluded", view.Where{Roots: []string{abs}})
		if x.Covering != dir {
			r.CountName(view.Neutral, "through ", store.AbsPath(root.Path, x.Covering), "")
		}
		return nil
	}
	r.Heading("Excluded", view.Where{Roots: []string{abs}})
	r.Count(view.Neutral, report.Plural(x.Files, "file", "files")+" under it no longer "+verb(x.Files, "counts",
		"count")+" as duplicates (still scanned, retentions unchanged)")
	if len(x.Replaced) > 0 {
		r.Count(view.Neutral, "replaces "+report.Plural(int64(len(x.Replaced)), "exclusion", "exclusions")+
			" under it: "+strings.Join(x.Replaced, ", "))
	}
	r.Count(view.Neutral, groupChange(x.Before, x.After))
	r.Blank()
	r.Next("Next: filo duplicates include " + shellQuote(abs) + " to undo it")
	return nil
}

// duplicatesInclude undoes whichever applies to PATH: a directory's exclusion, or, for a file, its content always
// or its whole set of records. One command never undoes two things. PATH need not be on disk any more: an excluded
// directory since deleted or unmounted, or a record whose directory went, is found by its path alone (store.Locate).
func (e *env) duplicatesInclude(ctx context.Context, s *store.Store, arg string) error {
	p, err := filepath.Abs(arg)
	if err != nil {
		return err
	}
	in, isDir, f, err := duplicates.Include(ctx, s, p)
	if errors.Is(err, store.ErrNoFile) {
		return fmt.Errorf("%s: %w", store.AbsPath(f.Root.Path, f.Rel), err)
	}
	if err != nil {
		return err
	}
	if isDir {
		e.includedDir(in)
		return nil
	}
	r := e.view
	abs := store.AbsPath(f.Root.Path, f.Rel)
	name, each := path.Base(f.Rel), report.Size(f.File.Size)+" each"
	var heading, facts, what string
	switch f.Undid {
	case duplicates.IncludedRecords:
		heading, facts = "Duplicates again", report.Plural(f.File.SetSize, "separate file", "separate files")
		what = "no longer kept as separate files"
	case duplicates.IncludedAlways:
		heading, facts, what = "Duplicate again", report.Plural(f.File.Copies, "copy", "copies"), "no longer marked always"
	default:
		r.Heading("Nothing to include", view.Where{Roots: []string{abs}})
		if f.Excluded {
			excluded := store.AbsPath(f.Root.Path, f.ExcludedBy)
			r.CountName(view.Neutral, "not marked always or kept as a separate file; ", excluded,
				" is excluded: filo duplicates include "+shellQuote(excluded)+" counts it again")
			return nil
		}
		r.Count(view.Neutral, "not excluded, marked always or kept as a separate file: it already counts as a duplicate")
		return nil
	}
	r.Heading(heading, view.Where{}, name, each, facts)
	r.Count(view.Neutral, what+": "+groupChange(f.Before, f.After))
	if f.Undid == duplicates.IncludedRecords && f.File.Always {
		r.Count(view.Neutral, "its content is still always: filo duplicates include "+shellQuote(abs)+
			" again counts it as a duplicate")
	}
	if f.Excluded {
		dirAbs := store.AbsPath(f.Root.Path, f.ExcludedBy)
		r.CountName(view.Neutral, "", dirAbs, " is still excluded: filo duplicates include "+shellQuote(dirAbs)+
			" counts it again")
	}
	return nil
}

// includedDir shows what duplicates.IncludeDir did with a directory: its own exclusion removed, or which exclusion
// covers it, or which are under it.
func (e *env) includedDir(in duplicates.IncludedDir) {
	abs := store.AbsPath(in.Root.Path, in.Dir)
	r := e.view
	switch {
	case in.Covered:
		parent := store.AbsPath(in.Root.Path, in.Covering)
		r.Heading("Not excluded itself", view.Where{Roots: []string{abs}})
		r.CountName(view.Neutral, "", parent, " is: filo duplicates include "+shellQuote(parent)+
			" counts all of it again")
		return
	case !in.Done:
		r.Heading("Nothing to include", view.Where{Roots: []string{abs}})
		if len(in.Under) > 0 {
			r.Count(view.Neutral, "not excluded itself; "+report.Plural(int64(len(in.Under)), "exclusion",
				"exclusions")+" under it: "+strings.Join(in.Under, ", ")+" (filo duplicates lists them)")
		} else {
			r.Count(view.Neutral, "not excluded: its files already count as duplicates")
		}
		return
	}
	r.Heading("Included again", view.Where{Roots: []string{abs}})
	r.Count(view.Neutral, report.Plural(in.Files, "file", "files")+" under it "+verb(in.Files, "counts", "count")+
		" as duplicates again")
	r.Count(view.Neutral, groupChange(in.Before, in.After))
	r.Blank()
	r.Next("Next: filo duplicates export -o FILE to decide them")
}
