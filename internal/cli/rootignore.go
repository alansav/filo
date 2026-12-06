package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
	"github.com/alansav/filo/internal/walk"
)

// rootsIgnore is filo roots ignore ROOT ENTRY: the entry joins the root's ignore list and the registered files it
// newly covers are forgotten, no file on disk touched (docs/design/roots.md, "The ignore list"). It asks only when
// the person's work would go, after a warning that is printed with -y too.
func (e *env) rootsIgnore(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("roots ignore")
	db := dbFlag(fs, dbBefore)
	yes := yesFlag(fs)
	dry := dryRunFlag(fs)
	pos, err := e.parse(fs, "roots", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) != 2 {
		return usageError{"roots ignore takes a ROOT and an ENTRY"}
	}
	entry := pos[1]
	if err := checkTilde("ROOT", pos[0]); err != nil {
		return err
	}
	if err := walk.CheckEntry(entry); err != nil {
		return usageError{errText(err)}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	root, err := rootNamed(ctx, s, pos[0], "roots ignore")
	if err != nil {
		return err
	}
	p, err := s.PreviewIgnore(ctx, root.ID, entry)
	if err != nil {
		return err
	}
	r := e.view
	notes := overlapNotes(root.Ignore, entry)
	if p.Already {
		r.Ignored(ignoreView(p, notes), false)
		return nil
	}
	if len(p.Indexes) > 0 {
		return indexCovered(entry, p.Indexes[0])
	}
	g := ignoreView(p, notes)
	switch {
	case p.WorkLost():
		r.IgnoreWarning(g)
		ok, err := e.confirmChange(ctx, view.IgnoreQuestion(g), *yes, nil)
		if err != nil || !ok {
			return err
		}
	case e.dryRun:
		r.IgnorePreview(g)
		r.Blank()
		r.Next("Dry run: nothing changed.")
		return nil
	}
	res, err := s.AddIgnore(ctx, root.ID, entry, p)
	if errors.Is(err, store.ErrIgnoreCoversIndex) && len(res.Indexes) > 0 { // one added since the preview
		return indexCovered(entry, res.Indexes[0])
	}
	if err != nil {
		return fmt.Errorf("%s: %w", root.Path, err)
	}
	r.Ignored(ignoreView(res, notes), !p.WorkLost())
	return nil
}

// indexCovered refuses an entry that covers a tag index's directory, naming the command that removes the index.
func indexCovered(entry string, ix store.TagIndex) error {
	return fmt.Errorf("%s covers the directory of a tag index (%s): filo indexes remove %s removes it first, since "+
		"only that command removes its pages", entry, ix.Rel(ix.Page()), shellQuote(ix.DirAbs()))
}

// rootsInclude is filo roots include ROOT ENTRY: the entry, character for character, leaves the root's ignore list,
// without asking, since nothing is removed; its files are found as new by the next scan.
func (e *env) rootsInclude(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("roots include")
	db := dbFlag(fs, dbBefore)
	pos, err := e.parse(fs, "roots", args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageError{"roots include takes a ROOT and an ENTRY"}
	}
	entry := pos[1]
	if err := checkTilde("ROOT", pos[0]); err != nil {
		return err
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	root, err := rootNamed(ctx, s, pos[0], "roots include")
	if err != nil {
		return err
	}
	now, found, err := s.RemoveIgnore(ctx, root.ID, entry)
	if err != nil {
		return err
	}
	var notes []view.Overlap
	for _, other := range now.Ignore {
		if walk.EntryCovers(other, entry) {
			notes = append(notes, view.Overlap{Kind: view.StillBy, Other: other})
		}
	}
	r := e.view
	r.Included(root.Path, entry, found, notes)
	if found && len(notes) == 0 { // still ignored, a scan would find nothing there
		r.Next("Next: filo scan " + shellQuote(scanTarget(root.Path, entry)))
	}
	return nil
}

// scanTarget is the directory to scan after including entry: the path it names, or the whole root for a name or a
// path with a wildcard.
func scanTarget(root, entry string) string {
	if !strings.Contains(entry, "/") || strings.ContainsAny(entry, `*?[\`) {
		return root
	}
	return filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(entry, "/")))
}

// overlapNotes are the notes about the entries of list that entry overlaps: inside a path entry (already ignored),
// also matched by a name entry, or covering another entry.
func overlapNotes(list []string, entry string) []view.Overlap {
	var out []view.Overlap
	for _, other := range list {
		switch {
		case other == entry:
		case walk.EntryCovers(other, entry) && strings.Contains(other, "/"):
			out = append(out, view.Overlap{Kind: view.Inside, Other: other})
		case walk.EntryCovers(other, entry):
			out = append(out, view.Overlap{Kind: view.AlsoMatch, Other: other})
		case walk.EntryCovers(entry, other):
			out = append(out, view.Overlap{Kind: view.Covers, Other: other})
		}
	}
	return out
}

// ignoreView is what an ignore removes, for the output.
func ignoreView(p store.IgnoreRemoval, notes []view.Overlap) view.Ignore {
	g := view.Ignore{Root: p.Root.Path, Entry: p.Entry, Already: p.Already, Files: p.Files, Retentions: p.Retentions,
		Tagged: p.Tagged, FileDates: p.FileDates, Covers: p.Covers, Rules: p.Rules, Duplicates: p.Duplicates, Notes: notes}
	for _, t := range p.Tags {
		g.Tags = append(g.Tags, view.TagFiles{Name: t.Tag.String(), Files: t.Files})
	}
	for _, d := range p.Synced {
		g.Synced = append(g.Synced, d.Abs())
	}
	return g
}
