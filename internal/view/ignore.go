package view

import (
	"slices"
	"strings"
)

// The output of a root's ignore list (docs/design/roots.md, "The ignore list"): the warning before an ignore that
// would lose the person's work, the line saying what an ignore or an include did, and the notes about entries that
// overlap.

// Ignore is what adding an entry to a root's ignore list removes from Filo, for its output. Counts with nothing are
// left out of the warning.
type Ignore struct {
	Root       string     // the root's absolute path
	Entry      string     // the entry, as typed
	Already    bool       // the entry was in the list already: nothing written
	Files      int64      // the files removed from Filo
	Retentions int64      // of them, those with a retention
	Tagged     int64      // of them, those with a tag
	Tags       []TagFiles // their tags, the most files first
	FileDates  int64      // of them, those with a file date the person set
	Covers     int64      // of them, those with a cover
	Rules      int64      // the directory rules removed
	Duplicates int64      // the duplicates decisions removed
	Synced     []string   // the synced directories this device leaves, absolute paths
	Notes      []Overlap  // the entries the new one overlaps
}

// TagFiles is a tag's name and its number of files.
type TagFiles struct {
	Name  string
	Files int64
}

// OverlapKind says how an entry overlaps another in the same ignore list.
type OverlapKind int

const (
	Inside    OverlapKind = iota // the entry is inside the other one, so already ignored
	Covers                       // the entry covers the other one
	AlsoMatch                    // the other entry, a name, also matches the entry
	StillBy                      // included, but the other entry still ignores it
)

// Overlap is a note about another entry of the list that the entry overlaps.
type Overlap struct {
	Kind  OverlapKind
	Other string
}

// text is the note's wording: "inside Projects/old-vm, already ignored".
func (o Overlap) text() string {
	switch o.Kind {
	case Inside:
		return "inside " + o.Other + ", already ignored"
	case Covers:
		return "covers " + o.Other
	case AlsoMatch:
		return "also matched by " + o.Other
	default:
		return "still ignored by " + o.Other
	}
}

// topTags is how many tags the warning names before "and N more tags".
const topTags = 3

// IgnoreWarning writes what an ignore would remove with the person's work on it, before the question, as filo roots
// remove's warning: the heading ("Ignore   Projects/old-vm · ~/Documents"), then the marked warning with a line for
// each kind of work that has something, the synced directories this device leaves, and that it cannot be undone.
func (r *Renderer) IgnoreWarning(g Ignore) {
	r.Heading("Ignore", Where{Roots: []string{g.Root}}, g.Entry)
	r.notes(g.Notes)
	r.Blank()
	var lines []string
	if g.Retentions > 0 {
		lines = append(lines, Count(g.Retentions)+" with a retention")
	}
	if g.Tagged > 0 {
		lines = append(lines, Count(g.Tagged)+" with tags: "+r.tagList(g.Tags))
	}
	if g.FileDates > 0 {
		lines = append(lines, Count(g.FileDates)+" with a file date you set")
	}
	if g.Covers > 0 {
		lines = append(lines, Count(g.Covers)+" with a cover")
	}
	if g.Rules > 0 {
		lines = append(lines, Plural(g.Rules, "directory rule", "directory rules"))
	}
	if g.Duplicates > 0 {
		lines = append(lines, Plural(g.Duplicates, "duplicates decision", "duplicates decisions"))
	}
	for _, d := range g.Synced {
		lines = append(lines, "synced directory "+r.Tilde(d)+": this device leaves it and writes nothing to its "+
			"journal, so the other devices keep their decisions")
	}
	lines = append(lines, "This cannot be undone from Filo; the register as it is now is kept as a snapshot.")
	if g.Files == 0 { // only work not on a file: a directory rule, a duplicates decision, a synced directory
		r.Warning("Your work there will be removed from Filo:", lines...)
		return
	}
	r.Warning(Plural(g.Files, "file", "files")+" will be removed from Filo, with your work on them:", lines...)
}

// IgnoreQuestion is the question after the warning: "Remove 783 files and your work on them from Filo?", or, when no
// file is covered, the work it names: "Remove 2 directory rules and 1 synced directory from Filo?".
func IgnoreQuestion(g Ignore) string {
	if g.Files > 0 {
		return "Remove " + Plural(g.Files, "file", "files") + " and your work on them from Filo?"
	}
	var work []string
	if g.Rules > 0 {
		work = append(work, Plural(g.Rules, "directory rule", "directory rules"))
	}
	if g.Duplicates > 0 {
		work = append(work, Plural(g.Duplicates, "duplicates decision", "duplicates decisions"))
	}
	if n := int64(len(g.Synced)); n > 0 {
		work = append(work, Plural(n, "synced directory", "synced directories"))
	}
	switch len(work) {
	case 0:
		return "Remove your work there from Filo?"
	case 1:
		return "Remove " + work[0] + " from Filo?"
	}
	return "Remove " + strings.Join(work[:len(work)-1], ", ") + " and " + work[len(work)-1] + " from Filo?"
}

// IgnorePreview writes what an ignore that loses no work would do, for --dry-run (with work, IgnoreWarning shows
// it): "Ignore   Projects/old-vm · 783 files will be removed from Filo · ~/Documents", with no count when nothing
// registered is under it, then the notes.
func (r *Renderer) IgnorePreview(g Ignore) {
	facts := []string{g.Entry}
	if g.Files > 0 {
		facts = append(facts, Plural(g.Files, "file", "files")+" will be removed from Filo")
	}
	r.Heading("Ignore", Where{Roots: []string{g.Root}}, facts...)
	r.notes(g.Notes)
}

// Ignored writes what an ignore did: "Ignored   Projects/old-vm · 783 files removed from Filo · ~/Documents", with
// no count when nothing registered was under it, or "Already in the ignore list" for an entry it held already; then
// the notes about the entries it overlaps (left out after the warning, which had them).
func (r *Renderer) Ignored(g Ignore, notes bool) {
	if g.Already {
		r.Outcome("Already in the ignore list", g.Entry, r.Tilde(g.Root))
		return
	}
	facts := []string{g.Entry}
	if g.Files > 0 {
		facts = append(facts, Plural(g.Files, "file", "files")+" removed from Filo")
	}
	r.Outcome("Ignored", append(facts, r.Tilde(g.Root))...)
	if notes {
		r.notes(g.Notes)
	}
}

// Included writes what an include did: "Included   Projects/old-vm · ~/Documents", then the notes, that its files
// are scanned again as new (left out while another entry still ignores them) and that the work the ignore removed is
// only in the snapshot; or "Not in the ignore list" when the entry was not in it.
func (r *Renderer) Included(root, entry string, found bool, notes []Overlap) {
	if !found {
		r.Outcome("Not in the ignore list", entry, r.Tilde(root))
		return
	}
	r.Outcome("Included", entry, r.Tilde(root))
	r.notes(notes)
	if !slices.ContainsFunc(notes, func(o Overlap) bool { return o.Kind == StillBy }) { // still ignored: not scanned
		r.Count(Neutral, "its files are scanned again from the next scan, as new files")
	}
	r.Count(Neutral, "work removed by the ignore is only in the snapshot from before it (filo snapshots restore)")
}

// notes writes a line for each overlapping entry.
func (r *Renderer) notes(ns []Overlap) {
	for _, n := range ns {
		r.Count(Neutral, n.text())
	}
}

// tagList names the tags with the most files and how many more there are: "bills/gas 412 · car 12 · household 9 ·
// and 5 more tags".
func (r *Renderer) tagList(ts []TagFiles) string {
	var parts []string
	for i, t := range ts {
		if i == topTags {
			parts = append(parts, "and "+Plural(int64(len(ts)-topTags), "more tag", "more tags"))
			break
		}
		parts = append(parts, t.Name+" "+Count(t.Files))
	}
	return r.Join(parts...)
}
