package cli

import (
	"context"
	"fmt"
	"io/fs"

	"github.com/alansav/filo/internal/export"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// exportDuplicates writes the duplicate groups with a copy under the filter to csvPath.
func (e *env) exportDuplicates(ctx context.Context, s *store.Store, f store.Filter, where view.Where,
	csvPath string, asked fs.FileInfo, notScanned string) error {
	res, err := export.Duplicates(ctx, s, f, csvPath, asked, now())
	if err != nil {
		return err
	}
	// docs/design/terminal-output.md, Export, in the words of Duplicates, Output.
	v := e.view
	if res.Groups == 0 {
		v.Heading("Export (duplicates)", where, "no groups")
		notScannedLine(v, notScanned)
		v.Next("Nothing exported.")
		return nil
	}
	nc, err := s.NotCounted(ctx)
	if err != nil {
		return err
	}
	id, copies, keepFilled := res.ID, res.Copies, res.KeepFilled
	v.Heading(fmt.Sprintf("Export #%d (duplicates)", id), where,
		report.Plural(int64(res.Groups), "group", "groups"), report.Plural(copies, "copy", "copies"))
	v.Blank()
	// docs/design/duplicates.md, Output.
	v.Count(view.Neutral, "in each group: keep for the copy to keep, delete for the rest; always on every row if the "+
		"content belongs everywhere")
	v.Count(view.Neutral, "keep on two or more copies: they are kept as separate files, each with its own retention")
	if keepFilled > 0 {
		v.Count(view.Neutral, report.Plural(keepFilled, "group has", "groups have")+" keep filled in: a new copy of files "+
			"you kept as separate files; delete it, or keep it as another separate file")
	}
	if line := report.NotCountedLine(nc); line != "" {
		v.Count(view.Neutral, line)
	}
	if nc.Dirs == 0 { // once a directory is excluded, the feature is known
		v.Count(view.Neutral, "directories that are copies on purpose (backups) can be left out entirely: "+
			"filo duplicates exclude DIR")
	}
	notScannedLine(v, notScanned)
	v.Blank()
	v.Next("Next: edit the action column, then filo duplicates apply " + shellQuote(csvPath))
	return nil
}
