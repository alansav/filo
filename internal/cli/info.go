package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/alansav/filo/internal/info"
	"github.com/alansav/filo/internal/locate"
	"github.com/alansav/filo/internal/store"
)

// info is filo info PATH... (docs/design/showing-and-setting.md): everything the register holds
// about each file or directory, one after another. Read-only. A path that cannot be shown is an error line on
// stderr; the others are still shown, and the exit status is 1.
func (e *env) info(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("info")
	db := dbFlag(fs, dbBefore)
	history := fs.Bool("history", false, "")
	verify := fs.Bool("verify", false, "")
	var recursive bool
	fs.BoolVar(&recursive, "r", false, "")
	fs.BoolVar(&recursive, "recursive", false, "")
	pos, err := e.parse(fs, "info", args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usageError{"show takes one PATH or more"}
	}
	if err := checkTildes("PATH", pos...); err != nil {
		return err
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	o := showOptions{day: today(), history: *history, verify: *verify, recursive: recursive}
	failed := false
	shown, files, dirs := 0, 0, 0
	for i, arg := range pos {
		render, kind, err := e.lookUp(ctx, s, arg, o)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			e.errorLine(errText(err))
			failed = true
			continue
		}
		if shown > 0 {
			e.view.Blank()
		}
		render(i+1, len(pos))
		shown++
		switch kind {
		case shownFile:
			files++
		case shownDir:
			dirs++
		}
	}
	switch {
	case files > 0:
		e.view.Blank()
		e.view.Next("Next: filo file set FILE --retention R, --file-date DATE or --duplicates always|records " +
			"(filo help file for more)")
	case dirs > 0:
		e.view.Blank()
		e.view.Next("Next: filo info FILE for one file, filo file set FILE... to change files (filo help file for more)")
	}
	if failed {
		return errReported
	}
	return nil
}

// shownKind is what a path showed: a present file, a file no longer present, or a directory; it decides the Next
// line.
type shownKind int

const (
	shownGone shownKind = iota
	shownFile
	shownDir
)

// showOptions are filo info's flags, and the day its statuses are worked out for.
type showOptions struct {
	day                        string
	history, verify, recursive bool
}

// lookUp finds the file or directory a typed path names in the register, looks at it on disk, and returns what
// renders it as item n of total, and what it is.
func (e *env) lookUp(ctx context.Context, s *store.Store, arg string, o showOptions) (func(n, total int), shownKind,
	error) {
	p, err := filepath.Abs(arg)
	if err != nil {
		return nil, 0, err
	}
	root, rel, isDir, err := locate.Path(ctx, s, p)
	if err != nil {
		return nil, 0, err
	}
	dir := func() (func(n, total int), shownKind, error) {
		d, err := s.ShowDir(ctx, root.ID, rel, o.day, now())
		if err != nil {
			return nil, 0, err
		}
		shown := info.LookDir(d, root)
		return func(n, total int) { renderDir(e.view, shown, n, total, o.recursive) }, shownDir, nil
	}
	// unknown is a directory, or a path not a file filo knows: one whose files the register holds is shown (gone
	// from the disk, too), anything else says why it is not in the register.
	unknown := func() (func(n, total int), shownKind, error) {
		switch err := locate.NotAFile(ctx, s, root, rel); {
		case errors.Is(err, locate.ErrHasFiles):
			return dir()
		case errors.Is(err, locate.ErrSkipped):
			return nil, 0, fmt.Errorf("%s is not in the register: its root's settings skip it (filo roots lists "+
				"them)", p)
		case errors.Is(err, locate.ErrNotScanned):
			return nil, 0, fmt.Errorf("%s is not in the register yet: run filo scan", p)
		default:
			return nil, 0, err
		}
	}
	if isDir {
		// A root is always shown; another directory only if the register holds a file under it, as for a file.
		if rel == "" {
			return dir()
		}
		return unknown()
	}
	sh, err := s.ShowFile(ctx, root.ID, rel, o.day)
	if errors.Is(err, store.ErrNotInRegister) {
		return unknown()
	}
	if err != nil {
		return nil, 0, err
	}
	f := info.Look(ctx, sh, root, o.verify)
	if f.Shared, err = info.SharedOf(ctx, s, sh.FileID); err != nil {
		return nil, 0, err
	}
	kind := shownGone // a missing or deleted file: filo file set does not take it
	if sh.Present {
		kind = shownFile
	}
	return func(n, total int) { renderFile(e.view, f, n, total, o.day, o.history) }, kind, nil
}
