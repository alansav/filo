package export

import (
	"context"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/duplicates"
	"github.com/alansav/filo/internal/filecsv"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
)

// CheckDevice refuses a CSV of filo's exported on another device (docs/design/lifespan.md, "An export ID names its
// device"): export numbers are the register's own, so a CSV from another device would be read against this one's
// exports. It is run before the CSV is parsed, so the person is told first. refused is the CSV refused as a whole:
// exported on another device (named when this register met it in a synced directory's journal, then its ID; the
// name comes from that journal, so it is printed escaped as every text), with what to do there by the kind of CSV,
// or mixing devices. noDevice is a CSV with rows of which none names a device, which the caller refuses with
// NotThisDevice once it knows the CSV is one of filo's exports (otherwise its columns say what it is not).
func CheckDevice(ctx context.Context, s *store.Store, path string, data []byte) (refused error, noDevice bool,
	err error) {
	me, err := s.Device(ctx)
	if err != nil {
		return nil, false, err
	}
	check := sheet.CheckDevice(data, me.ID)
	var foreign *sheet.ForeignError
	switch {
	case errors.As(check, &foreign):
		where := "another device (" + foreign.Device + ")"
		devs, err := s.KnownDevices(ctx)
		if err != nil {
			return nil, false, err
		}
		for _, d := range devs {
			if d.Dev == foreign.Device { // the ID too: two devices may share a name, and a journal makes it up
				where = d.Name + " (" + d.Dev + ")"
			}
		}
		there := next.UpdateThere
		if duplicates.IsDuplicatesCSV(data) {
			there = next.ApplyThere
		}
		return next.New(fmt.Sprintf("%s was exported on %s, not on this device", path, where), there, ""), false, nil
	case errors.Is(check, sheet.ErrMixedDevices):
		return next.New(path+" mixes rows exported on different devices", next.ExportAgain, ""), false, nil
	}
	return nil, errors.Is(check, sheet.ErrNotThisDevice), nil
}

// NotThisDevice refuses one of filo's CSVs whose rows name no device: exported before export IDs named one, or its
// export column overwritten.
func NotThisDevice(path string) error {
	return next.New(path+" is not an export of this device", next.ExportAgain, "")
}

// FilesExport returns the first of the exports that is a combined one, or 0 if none is.
func FilesExport(ctx context.Context, s *store.Store, exports []int64) (int64, error) {
	kinds, err := s.ExportKinds(ctx, exports)
	if err != nil {
		return 0, err
	}
	for _, id := range exports {
		if kinds[id] == store.ExportFiles {
			return id, nil
		}
	}
	return 0, nil
}

// LostColumn refuses a CSV without its column named missing whose rows name a combined export: a combined CSV that
// lost that column (deleted or renamed in the spreadsheet), named so rather than as "not a filo CSV"
// (docs/design/tags.md, "The combined CSV"). It returns nil when no row names a combined export.
func LostColumn(ctx context.Context, s *store.Store, path string, exports []int64, missing string) error {
	id, err := FilesExport(ctx, s, exports)
	if err != nil || id == 0 {
		return err
	}
	return next.Wrap(fmt.Errorf("%s is from export #%d, a CSV with both retention and tags, but it has no %s column",
		path, id, missing), next.PutColumnBack, "")
}

// ErrDuplicatesCSV is a duplicates CSV given to filo update, which records retentions and tags only: it is carried
// out by filo duplicates apply, which checks it against the disk at the time (docs/design/duplicates.md).
var ErrDuplicatesCSV = errors.New("a duplicates CSV")

// ReadUpdate reads a combined CSV given back (filo update), data being the file at path: one from another device is
// refused as such first, whatever else is wrong with it (CheckDevice); a duplicates CSV is ErrDuplicatesCSV; one that
// lost its retention or tags column is told by the exports its rows name (LostColumn); one whose rows name no device
// is NotThisDevice.
func ReadUpdate(ctx context.Context, s *store.Store, path string, data []byte) (filecsv.Parsed, error) {
	foreign, noDevice, err := CheckDevice(ctx, s, path, data)
	if err != nil {
		return filecsv.Parsed{}, err
	}
	if foreign != nil {
		return filecsv.Parsed{}, foreign
	}
	if duplicates.IsDuplicatesCSV(data) {
		return filecsv.Parsed{}, ErrDuplicatesCSV
	}
	parsed, err := filecsv.ParseCSV(data)
	var missing string
	var exports []int64
	if errors.Is(err, filecsv.ErrNotFilesCSV) {
		missing, exports = filecsv.LostColumn(data)
	}
	if err != nil && missing == "" {
		return filecsv.Parsed{}, fmt.Errorf("%s: %w", path, err)
	}
	// Rows naming no device. One that lost a column is told by its columns: by them alone, an old one cannot be told
	// from a CSV of the retention or tags exports, which are not filo CSVs any more.
	if noDevice && err == nil {
		return filecsv.Parsed{}, NotThisDevice(path)
	}
	if err != nil {
		if lost := LostColumn(ctx, s, path, exports, missing); lost != nil {
			return filecsv.Parsed{}, lost
		}
		return filecsv.Parsed{}, fmt.Errorf("%s: %w", path, err)
	}
	return parsed, nil
}
