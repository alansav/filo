package export

import (
	"context"
	"io"
	"io/fs"
	"path"
	"slices"
	"time"

	"github.com/alansav/filo/internal/duplicates"
	"github.com/alansav/filo/internal/filecsv"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/store"
)

// FilesResult is what a combined export wrote.
type FilesResult struct {
	ID        int64 // the export's number; 0 when there were no files, and nothing was written
	Files     int
	Undated   int // files without a retention
	Tagged    int
	Suggested int // file_dates read from the file names, marked (see MarkNameDates)
}

// Files is filo export [DIR] -o FILE, the combined CSV (docs/design/tags.md, "The combined CSV"), after the checks
// and the scan: every present file under f with its retention and its tags, written to csvPath (replacing asked, the
// file the person agreed to replace, if any; see Write) and recorded. today is the local date; now the export's time.
func Files(ctx context.Context, s *store.Store, f store.Filter, csvPath string, asked fs.FileInfo, today string,
	now time.Time) (FilesResult, error) {
	items, err := s.FilesItems(ctx, today, f)
	if err != nil {
		return FilesResult{}, err
	}
	res := FilesResult{Files: len(items)}
	res.Suggested = MarkNameDates(today, len(items), func(i int) *store.FileItem { return &items[i].FileItem })
	filecsv.SetNameCells(items) // recorded, so an edited name cell asks for a rename
	if len(items) == 0 {
		return res, nil
	}
	me, err := s.Device(ctx) // the export IDs name it (docs/design/lifespan.md, "An export ID names its device")
	if err != nil {
		return res, err
	}
	res.ID, err = Write(csvPath, asked, func(write func(int64) error) (int64, error) {
		return s.RecordFilesExport(ctx, csvPath, now, items, write)
	}, func(w io.Writer, id int64) error { return filecsv.WriteCSV(w, me.ID, id, items, time.Local) })
	if err != nil {
		return res, err
	}
	for _, it := range items {
		if it.Retention == "" {
			res.Undated++
		}
		if len(it.Tags) > 0 {
			res.Tagged++
		}
	}
	return res, nil
}

// DuplicatesResult is what a duplicates export wrote.
type DuplicatesResult struct {
	ID         int64 // the export's number; 0 when there were no groups, and nothing was written
	Groups     int
	Copies     int64
	KeepFilled int64 // groups with a copy kept as a separate file already: keep is filled in
}

// Duplicates is filo duplicates export [DIR] -o FILE: the duplicate groups with a copy under f, their copies that are
// one file on disk merged (duplicates.DistinctOnDisk), written to csvPath (see Files) and recorded.
func Duplicates(ctx context.Context, s *store.Store, f store.Filter, csvPath string, asked fs.FileInfo,
	now time.Time) (DuplicatesResult, error) {
	groups, err := s.DuplicateGroups(ctx, f)
	if err != nil {
		return DuplicatesResult{}, err
	}
	groups = duplicates.DistinctOnDisk(groups)
	res := DuplicatesResult{Groups: len(groups)}
	if len(groups) == 0 {
		return res, nil
	}
	me, err := s.Device(ctx)
	if err != nil {
		return res, err
	}
	res.ID, err = Write(csvPath, asked, func(write func(int64) error) (int64, error) {
		return s.RecordDuplicatesExport(ctx, csvPath, now, groups, write)
	}, func(w io.Writer, id int64) error { return duplicates.WriteCSV(w, me.ID, id, groups, time.Local) })
	if err != nil {
		return res, err
	}
	for _, g := range groups {
		res.Copies += int64(len(g.Copies))
		if slices.ContainsFunc(g.Copies, func(c store.DupCopy) bool { return c.RecordSet != 0 }) {
			res.KeepFilled++
		}
	}
	return res, nil
}

// MarkNameDates fills in each blank file_date of the n items (item(i) is the i-th) from the file name where it holds
// one unambiguous date, against today, marked (!2023-07-14) so it counts only once the person removes the mark, and
// returns how many it filled in. The export records them as written, so an untouched one is no change.
func MarkNameDates(today string, n int, item func(int) *store.FileItem) int {
	suggested := 0
	names := retention.NewDateReader(today) // one day for the whole export
	for i := range n {
		it := item(i)
		if it.FileDate == "" {
			if d := names.Read(path.Base(it.Path)); d != "" {
				it.FileDate = store.MarkedDate(d)
				suggested++
			}
		}
	}
	return suggested
}

// LastScan is what an export or filo find with --no-scan holds: as of the last scan that covered the place f names, a
// directory in a root or every root. never is a root that has never been scanned whole (then oldest is ""); oldest
// is the oldest of the last scans covering it, when there are several; both "" when there are no roots.
func LastScan(ctx context.Context, s *store.Store, f store.Filter) (never, oldest string, err error) {
	roots, err := s.Roots(ctx)
	if err != nil {
		return "", "", err
	}
	for _, r := range roots {
		scope := ""
		if f.RootID != 0 {
			if r.ID != f.RootID {
				continue
			}
			scope = f.Scope
		}
		finished, err := s.LastScanCovering(ctx, r.ID, scope)
		if err != nil {
			return "", "", err
		}
		if finished == "" {
			return r.Path, "", nil
		}
		if oldest == "" || report.Time(finished) < report.Time(oldest) {
			oldest = finished
		}
	}
	return "", oldest, nil
}
