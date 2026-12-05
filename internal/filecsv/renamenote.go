package filecsv

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/alansav/filo/internal/store"
)

// RenameNote is the note on a new name that may be an accident: a name a spreadsheet may have reformatted, only
// spaces at the start or end changed, or the extension; "" for none.
func RenameNote(old, name string) string {
	switch {
	case reformattable.MatchString(old):
		return "looks reformatted by a spreadsheet"
	case strings.TrimSpace(old) == strings.TrimSpace(name):
		return "only spaces changed"
	case extension(old) != extension(name):
		return "extension changed"
	}
	return ""
}

// MoveNote is the note on a move that may be an accident: its new name's (RenameNote), or else a directory that
// differs from the old one only by spaces, which would make a new directory beside it; "" for none.
func MoveNote(rn store.Rename) string {
	if old := path.Base(rn.Path); rn.Name != old {
		if note := RenameNote(old, rn.Name); note != "" {
			return note
		}
	}
	if sameButSpaces(dirOf(rn.Path), rn.Dir) {
		return "only spaces in the directory changed"
	}
	return ""
}

// NewDir reports whether a move's destination directory is not on the disk yet (it will be made).
func NewDir(rn store.Rename) bool {
	fi, err := os.Lstat(filepath.Join(rn.RootPath, filepath.FromSlash(rn.Dir)))
	return err != nil || !fi.IsDir()
}

// sameButSpaces reports whether two directories ('/'-separated) differ only by spaces at the start or end of their
// parts.
func sameButSpaces(a, b string) bool {
	pa, pb := strings.Split(a, "/"), strings.Split(b, "/")
	if a == b || len(pa) != len(pb) {
		return false
	}
	for i := range pa {
		if strings.TrimSpace(pa[i]) != strings.TrimSpace(pb[i]) {
			return false
		}
	}
	return true
}

// dirOf is the directory of rel ('/'-separated), "" for the root.
func dirOf(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}

// reformattable matches a name a spreadsheet may rewrite when it saves the CSV (docs/design/tags.md, "Renaming a
// file by its name cell"): all digits (0012 becomes 12), a number (1E5, 1.50), or a short date (1-2, 3.4.25).
var reformattable = regexp.MustCompile(`^(\d+|\d*\.\d+|\d+(\.\d+)?[eE][+-]?\d+|\d{1,4}[-.]\d{1,2}([-.]\d{1,4})?)$`)

// extension is a name's extension (a renamed name is never hidden, so a leading dot never counts as one).
func extension(name string) string { return path.Ext(name) }
