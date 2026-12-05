package share

import (
	"context"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tagindex"
)

// IndexStatus is a tag index as filo indexes lists it.
type IndexStatus struct {
	Index   store.TagIndex
	Files   int
	Tags    int    // the tags its pages list; -1 when its data cannot be built (see Problem)
	Problem string // why it is not up to date (its last write's problem, or why its data cannot be built); "" if it is

	// WrittenUTC is when its main page was last written ("" never), by WrittenBy, another device sharing its synced
	// directory whose page it is now ("" for this device).
	WrittenUTC, WrittenBy string

	Shared  bool    // in a joined synced directory: Sharing says which, and with whom
	Sharing Sharing // the synced directory and who shares it

	RemovedBy string // removed on this device (its name, or its ID if not known): its pages are left
	PagesLeft int    // removed: the pages this device wrote that are left
}

// IndexStatuses is every tag index's status, in the register's order, against what the other devices wrote (w, as
// ReadWritten returns it).
func IndexStatuses(ctx context.Context, s *store.Store, w Written) ([]IndexStatus, error) {
	all, err := s.TagIndexes(ctx)
	if err != nil {
		return nil, err
	}
	defs, err := s.TagKeys(ctx)
	if err != nil {
		return nil, err
	}
	var out []IndexStatus
	for _, ix := range all {
		files, err := s.IndexFiles(ctx, ix.RootID, ix.Dir)
		if err != nil {
			return nil, err
		}
		st := IndexStatus{Index: ix, Files: len(files), WrittenUTC: ix.WrittenUTC, Tags: -1}
		// In a synced directory, the main page as it is now may be another device's (docs/design/tag-index-pages.md,
		// "A tag index in a synced directory"): named, with when it wrote it.
		if sum, ok := tagindex.PageHash(ix); ok {
			if by, at := w.LastBy(ix, sum); by != "" && ix.Files[ix.Page()] != sum {
				st.WrittenUTC, st.WrittenBy = at, by
			}
		}
		if st.Sharing, st.Shared, err = SharedWith(ctx, s, ix); err != nil {
			return nil, err
		}
		if ix.RemovedBy != "" {
			st.RemovedBy = s.DeviceName(ctx, ix.RemovedBy)
			st.PagesLeft, _ = tagindex.Plan(ix, nil)
			out = append(out, st)
			continue
		}
		st.Problem = ix.Problem
		// An index whose data cannot be built (two tags with one page) is listed all the same, with why.
		if d, err := tagindex.Build(ix, files, defs); err != nil {
			st.Problem = err.Error()
		} else {
			st.Tags = d.Tags()
		}
		out = append(out, st)
	}
	return out, nil
}
