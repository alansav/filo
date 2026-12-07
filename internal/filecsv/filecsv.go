// Package filecsv writes and reads the combined CSV (docs/design/tags.md, "The combined CSV"): every present file
// with its file_date, covers, retention, trigger, keep_until and tags, so both are edited in one pass. Its retention
// cells are read with package retention's rules and its tags cell with package tagcsv's; the register side (listing
// files, recording exports, applying updates) is in package store.
package filecsv

import (
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tagcsv"
)

// Header is the CSV's columns, in the order they are filled in (docs/design/lifespan.md, "Columns"): conflict (what
// devices sharing the file disagree on; blank for nothing; docs/design/sharing.md), link (sheet.Link, to open the
// file), the cells typed on most rows, then those typed now and then, then those only read, and export and id last.
// The update finds columns by name, so a spreadsheet may reorder them or add its own; it reads id, export,
// file_date, covers (docs/design/covers.md), retention, trigger (docs/design/triggers.md), tags, and name and
// directory (to rename or move the file), checks that keep_until (worked out by filo, for display) was left alone,
// and never reads link or conflict.
var Header = []string{"conflict", "link", "file_date", "name", "retention", "tags", "covers", "trigger", "directory",
	"modified", "size", "keep_until", "export", "id"}

// ErrNotFilesCSV means the header lacks the columns the update needs.
var ErrNotFilesCSV = errors.New("not a filo CSV: the header needs id, export, retention, trigger, tags and covers " +
	"columns")

// decisionColumns are the columns of the combined CSV whose loss would read as every decision in it undone: a lost
// tags column as every tag removed, a lost trigger column as every trigger, a lost covers column as every cover
// cleared.
var decisionColumns = []string{"retention", "trigger", "tags", "covers"}

// LostColumn reports, for a CSV that is not a combined one, the first column it lacks of retention, trigger, tags and
// covers if it has id, export and at least one of them, with every export its rows name, each once; missing is ""
// otherwise. A duplicates CSV is told before this (duplicates.IsDuplicatesCSV), so a group column of the person's own
// counts for nothing.
// The caller asks the register whether those exports are combined ones: a combined CSV that lost one of those columns
// (deleted or renamed in the spreadsheet, or exported before the trigger or covers column existed) is refused naming
// it, since a lost tags column would otherwise read as every tag removed (docs/design/tags.md, "The combined CSV").
func LostColumn(data []byte) (missing string, exports []int64) {
	sh, _ := sheet.Open(data, "id", "export")
	if sh == nil {
		return "", nil
	}
	has := 0
	for _, c := range decisionColumns {
		switch {
		case sh.Has(c):
			has++
		case missing == "":
			missing = c
		}
	}
	if has == 0 || missing == "" {
		return "", nil
	}
	// Only the export cell counts: a row refused for its other cells (typed past the last column) still names its
	// export. A broken quote ends the list; the exports read so far still say what the CSV is.
	_ = sh.Each(func(row sheet.Row) {
		_, ex, ok := sheet.ReadExport(row.Get("export"))
		if ok && !slices.Contains(exports, ex) {
			exports = append(exports, ex)
		}
	})
	return missing, exports
}

// NameCell is a file name as the combined CSV writes it: as sheet.Cell writes any display cell (valid UTF-8, an
// apostrophe before one a spreadsheet would read as a formula), and an apostrophe before a name that starts with one
// itself, so that ReadName, dropping one, always gives back the name as it is (docs/design/tags.md, "Renaming a
// file by its name cell").
func NameCell(name string) string {
	if strings.HasPrefix(name, "'") {
		return "'" + strings.ToValidUTF8(name, "\uFFFD")
	}
	return sheet.Cell(name)
}

// ReadName is the file name an edited name cell asks for: the cell with the apostrophe NameCell puts before a
// formula character or another apostrophe dropped. Nothing else is changed, spaces included.
func ReadName(cell string) string {
	if len(cell) > 1 && cell[0] == '\'' && strings.ContainsRune("=+-@\t\r'", rune(cell[1])) {
		return cell[1:]
	}
	return cell
}

// SetNameCells fills in each item's name cell, as WriteCSV writes it, so the export records the cell the CSV shows.
func SetNameCells(items []store.FilesItem) {
	for i := range items {
		items[i].NameCell = NameCell(path.Base(items[i].Path))
	}
}

// WriteCSV writes items as export exportID of device dev: the file_date, retention and keep_until they carry (the caller fills in
// file_date from the name first, and records the same values with the export), and each one's tags cell. Times are
// shown in loc. The name cell is the item's NameCell (SetNameCells), so the CSV holds what the export recorded.
func WriteCSV(w io.Writer, dev string, exportID int64, items []store.FilesItem, loc *time.Location) error {
	cw, err := sheet.NewWriter(w, Header)
	if err != nil {
		return err
	}
	ex := sheet.ExportCell(dev, exportID)
	for _, it := range items {
		c := sheet.FileCells(it.RootPath, it.Path, it.Size, it.MtimeNS, loc)
		c.Name = it.NameCell
		if c.Name == "" {
			c.Name = NameCell(path.Base(it.Path))
		}
		rec := []string{it.Conflict, c.Link, it.FileDate, c.Name, it.Retention, tagcsv.GuardCell(store.JoinTags(it.Tags)),
			it.Cover().String(), store.TriggerCell(it.Trigger, it.TriggerAfter), c.Directory, c.Modified, c.Size,
			it.KeepUntilCell(), ex, strconv.FormatInt(it.FileID, 10)}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// Parsed is what ParseCSV found.
type Parsed struct {
	Rows     []store.FilesRow // every readable row; the register decides which changed
	Problems []sheet.Problem
	Exports  []int64 // every export a row names, refused rows included, each once
}

// ParseCSV reads an edited combined CSV already read (with sheet.ReadFile), as spreadsheets save it (see package
// sheet). A row is refused whole if either half cannot be read, and so is a file listed more than once (under one
// export or several), every time it appears, even where another of its rows is refused for its cells.
func ParseCSV(data []byte) (Parsed, error) {
	var p Parsed
	if len(data) > sheet.MaxSize {
		return p, sheet.ErrTooLarge
	}
	sh, _ := sheet.Open(data, "id", "export", "retention", "trigger", "tags", "covers")
	if sh == nil {
		return p, ErrNotFilesCSV
	}
	listed := map[int64]int{} // file -> the rows naming it, refused or not
	err := sh.Each(func(row sheet.Row) {
		bad := func(msg string) { p.Problems = append(p.Problems, sheet.Problem{Line: row.Line, Msg: msg}) }
		id, ex, problem := sheet.ReadIDs(row, "file_date, covers, retention, trigger or tags")
		if problem != "" {
			bad(problem)
			return
		}
		listed[id]++
		if !slices.Contains(p.Exports, ex) {
			p.Exports = append(p.Exports, ex)
		}
		rr, problem := retention.ReadRow(sh, row, id, ex)
		if problem != "" {
			bad(problem)
			return
		}
		ts, err := tagcsv.ParseCell(row.Get("tags"))
		if err != nil {
			bad(fmt.Sprintf("tags %v", err))
			return
		}
		fr := store.FilesRow{RetentionRow: rr, Tags: ts}
		if sh.Has("name") {
			fr.HasName, fr.NameCell = true, row.Raw("name") // spaces are part of a name
			fr.Name = ReadName(fr.NameCell)
		}
		if sh.Has("directory") {
			fr.HasDirectory, fr.DirectoryCell = true, row.Raw("directory") // spaces are part of a directory's name
		}
		p.Rows = append(p.Rows, fr)
	})
	if err != nil {
		return p, err // a broken quote: csv says where
	}
	// One file, one row: a file under two exports in one CSV would be changed by both, each checked against what it
	// had before either.
	kept := p.Rows[:0]
	for _, r := range p.Rows {
		if listed[r.FileID] > 1 {
			p.Problems = append(p.Problems, sheet.Problem{Line: r.Line,
				Msg: fmt.Sprintf("file %d is listed more than once", r.FileID)})
			continue
		}
		kept = append(kept, r)
	}
	p.Rows = kept
	slices.SortStableFunc(p.Problems, func(a, b sheet.Problem) int { return a.Line - b.Line })
	return p, nil
}
