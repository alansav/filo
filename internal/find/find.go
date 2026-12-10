// Package find selects the files filo find lists (docs/design/finding-files.md): by base name, with * the only
// wildcard and case ignored, by tags, by the dates a file covers, and with a file's hard links listed once.
package find

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Match reports whether name matches pattern: * matches any run of characters (none included), every other
// character only itself, ignoring case (Unicode simple case folding, so "BILL" matches "bill"). A pattern with no *
// matches the whole name exactly. ? and [ are ordinary characters. A byte that is not valid UTF-8 matches only the
// same byte. It is tags.Match, so --name and --tag match alike.
func Match(pattern, name string) bool { return tags.Match(pattern, name) }

// File is one file filo find lists: at the first of its paths that matched, with how many other paths it has (hard
// links in the same root, store.FoundFile's Links), which are not listed, its tags and its covers.
type File struct {
	store.FoundFile
	Tags   []tags.Tag
	Covers []covers.Cover // its links' covers, each once, earliest first; none for a file with no cover
}

// Query is what filo find looks for: every condition must hold (docs/design/finding-files.md, docs/design/tags.md and
// docs/design/covers.md).
type Query struct {
	Name      string        // the base name, with * the one wildcard; "" matches every name
	Tagged    []tags.Search // each must find one of the file's tags
	NotTagged []tags.Search // none may find one
	Covers    CoverSearch   // what the file's cover must be; the zero CoverSearch is no condition
}

// The words a search by cover takes beside dates (docs/design/covers.md, "filo find --covers WHEN"). They are search
// words only: a cover is always set as dates, so covers.Parse refuses them.
const (
	CoversToday = "today" // the covers that include today, whether they end or not
	CoversOpen  = "open"  // the covers with no end (an open start has an end)
	CoversNone  = "none"  // the files with no cover
)

// CoverSearch is what a search by cover looks for: the covers that share a day with some dates, those with no end,
// or no cover at all. The zero CoverSearch is no condition.
type CoverSearch struct {
	Word string       // CoversToday, CoversOpen or CoversNone as asked; "" for dates
	When covers.Cover // the dates a cover must share a day with: those typed, or today's for CoversToday
}

// ErrNoCoverSearch is a search by cover with nothing typed.
var ErrNoCoverSearch = errors.New("give dates, such as 2026-03 or 2026-03-15, or today, open or none")

// ParseCoverSearch reads what a search by cover was given: one of the words, or dates spelled as a cover is (WHEN,
// covers.Parse). today is the local date, which CoversToday stands for. Nothing typed is ErrNoCoverSearch; a word
// is matched as written, lower case, and anything else that is not a cover is refused with how to spell one (and,
// when it holds no digit, so was likely meant as a word, the words).
func ParseCoverSearch(s string, today time.Time) (CoverSearch, error) {
	s = strings.TrimSpace(s)
	switch s {
	case "":
		return CoverSearch{}, ErrNoCoverSearch
	case CoversOpen, CoversNone:
		return CoverSearch{Word: s}, nil
	case CoversToday:
		y, m, d := today.Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		return CoverSearch{Word: s, When: covers.Cover{From: day, To: day}}, nil
	}
	c, err := covers.Parse(s)
	if err != nil {
		if !strings.ContainsAny(s, "0123456789") {
			return CoverSearch{}, fmt.Errorf("%w; or a word: today, open or none", err)
		}
		return CoverSearch{}, err
	}
	return CoverSearch{When: c}, nil
}

// IsZero reports whether c is no condition.
func (c CoverSearch) IsZero() bool { return c == CoverSearch{} }

// Matches reports whether a file with these covers (none, or one per hard link that has one) is one c finds: any of
// them sharing a day with its dates, any with no end for CoversOpen, none at all for CoversNone.
func (c CoverSearch) Matches(cs []covers.Cover) bool {
	switch {
	case c.IsZero():
		return true
	case c.Word == CoversNone:
		return len(cs) == 0
	case c.Word == CoversOpen:
		return slices.ContainsFunc(cs, covers.Cover.Open)
	}
	return slices.ContainsFunc(cs, c.When.Overlaps)
}

// Matches reports whether a file with this base name, these tags and these covers (none, or one per hard link that
// has one) is one q finds.
func (q Query) Matches(name string, ts []tags.Tag, cs []covers.Cover) bool {
	if q.Name != "" && !Match(q.Name, name) {
		return false
	}
	if !q.Covers.Matches(cs) {
		return false
	}
	for _, s := range q.Tagged {
		if !slices.ContainsFunc(ts, s.Matches) {
			return false
		}
	}
	for _, s := range q.NotTagged {
		if slices.ContainsFunc(ts, s.Matches) {
			return false
		}
	}
	return true
}

// Select returns the files among fs (one row per path, as store.FindFiles gives them, in its order) that q finds,
// with tagsOf their tags by file id, in the same order. Paths that are one file, hard links (the same inode, size and
// modified time in the same root, as store.FindFiles counts them), are listed once, at the first whose name matches,
// if any does. The register keeps each link as a file with tags of its own, so a file's tags are those of all its
// links: tagging it through one link tags the file. Its covers are those of its links too: it is found by a search by
// cover if one link's cover matches, and by CoversNone only if no link has one; each is listed with the file. A
// stale inode reused by a file of another size or time is another file, listed too.
func Select(fs []store.FoundFile, q Query, tagsOf map[int64][]tags.Tag) []File {
	type key struct{ root, ino, size, mtime int64 }
	keyOf := func(f store.FoundFile) (key, bool) {
		return key{f.RootID, f.Inode, f.Size, f.MtimeNS}, f.Inode != 0 && f.Links > 0
	}
	linked := map[key][]tags.Tag{} // the tags of every link of a file, each once
	linkCovers := map[key][]covers.Cover{}
	for _, f := range fs {
		if k, ok := keyOf(f); ok {
			if !f.Cover.IsZero() && !slices.Contains(linkCovers[k], f.Cover) {
				linkCovers[k] = append(linkCovers[k], f.Cover)
			}
			for _, t := range tagsOf[f.FileID] {
				if !slices.ContainsFunc(linked[k], t.Same) {
					linked[k] = append(linked[k], t)
				}
			}
		}
	}
	for _, ts := range linked {
		slices.SortFunc(ts, func(a, b tags.Tag) int {
			return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Folded(), b.Folded()))
		})
	}
	for _, cs := range linkCovers {
		slices.SortFunc(cs, func(a, b covers.Cover) int {
			return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
		})
	}
	listed := map[key]bool{}
	var out []File
	for _, f := range fs {
		ts := tagsOf[f.FileID]
		var cs []covers.Cover
		if !f.Cover.IsZero() {
			cs = []covers.Cover{f.Cover}
		}
		k, isLinked := keyOf(f)
		if isLinked {
			ts, cs = linked[k], linkCovers[k]
		}
		if !q.Matches(path.Base(f.Rel), ts, cs) {
			continue
		}
		if isLinked {
			if listed[k] {
				continue
			}
			listed[k] = true
		}
		out = append(out, File{FoundFile: f, Tags: ts, Covers: cs})
	}
	return out
}
