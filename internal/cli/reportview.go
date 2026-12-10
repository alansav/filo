package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// renderReport writes the report through the terminal output components (docs/design/terminal-output.md). Every section
// is shown, so it is seen to have been checked: an empty one is one line ending in "none", except Roots and Register
// snapshots, which say "none yet" with what to do, and Duplicates, which says "no groups" when it still says what is
// not counted on purpose.
func renderReport(v *view.Renderer, r report.Report) {
	var roots []string
	var files, bytes int64
	for _, t := range r.Roots {
		roots = append(roots, t.Root.Path)
		files += t.Files
		bytes += t.Bytes
	}
	v.Heading("Register", view.Where{Roots: roots}, view.Plural(files, "file", "files"), report.Size(bytes))

	v.Blank()
	if len(r.Roots) == 0 {
		v.Section("Roots", "none yet: add one with filo roots add DIR")
	} else {
		v.Section("Roots")
	}
	rootEntries(v, r.Roots)

	v.Blank()
	renderRetention(v, r)

	v.Blank()
	if len(r.Largest) == 0 {
		v.Section("Largest files", "none")
	} else {
		v.Section("Largest files", "top "+view.Count(int64(len(r.Largest))))
		rows := make([]view.FileRow, len(r.Largest))
		for i, f := range r.Largest {
			rows[i] = view.FileRow{Root: f.Root, Rel: f.Rel, Cells: []string{report.Size(f.Size)}}
			if f.Links > 0 {
				rows[i].Note = "and " + view.Plural(int64(f.Links), "hard link", "hard links") + ", the same file"
			}
		}
		v.Files(view.FileList{Columns: []view.Column{{Header: "size", Right: true}}, Rows: rows})
	}

	v.Blank()
	d := r.Duplicates
	switch {
	case d.Groups == 0 && d.NotCounted == (store.NotCounted{}):
		v.Section("Duplicates", "none")
	case d.Groups == 0:
		v.Section("Duplicates", "no groups")
	default:
		v.Section("Duplicates", view.Plural(d.Groups, "group", "groups"), view.Plural(d.Copies, "copy", "copies"),
			report.Size(d.Reclaimable)+" reclaimable")
		groups := make([]view.DupGroup, len(d.Top))
		for i, g := range d.Top {
			dg := view.DupGroup{Name: filepath.Base(g.Copies[0].Rel), Each: report.Size(g.Size),
				Facts: []string{view.Plural(int64(len(g.Copies)), "copy", "copies"), report.Size(g.Reclaimable) + " reclaimable"}}
			for _, c := range g.Copies {
				dg.Copies = append(dg.Copies, view.Copy{Root: c.Root, Rel: c.Rel, Links: c.Links})
			}
			groups[i] = dg
		}
		v.Dups(groups, 0)
		if more := d.Groups - int64(len(d.Top)); more > 0 {
			v.More(int(more), "group", "groups")
		}
	}
	if line := notCountedLine(d.NotCounted); line != "" {
		v.Count(view.Kept, line)
	}

	v.Blank()
	if r.BrokenTotal == 0 {
		v.Section("Broken symlinks", "none")
	} else {
		v.Section("Broken symlinks", view.Count(r.BrokenTotal))
		rows := make([]view.FileRow, len(r.Broken))
		for i, l := range r.Broken {
			rows[i] = view.FileRow{Root: l.Root, Rel: l.Rel, Note: "-> " + l.Target}
		}
		v.Files(view.FileList{Rows: rows, ByRoot: true})
		if more := r.BrokenTotal - int64(len(r.Broken)); more > 0 {
			v.More(int(more), "symlink", "symlinks")
		}
	}

	v.Blank()
	if r.UnreadTotal == 0 {
		v.Section("Unreadable files", "none")
	} else {
		v.Section("Unreadable files", view.Count(r.UnreadTotal))
		rows := make([]view.FileRow, len(r.Unreadable))
		for i, u := range r.Unreadable {
			rows[i] = view.FileRow{Root: u.Root, Rel: u.Rel, Cells: []string{fmt.Sprintf("scan #%d", u.Since)}}
		}
		v.Files(view.FileList{Columns: []view.Column{{Header: "since"}}, Rows: rows})
		if more := r.UnreadTotal - int64(len(r.Unreadable)); more > 0 {
			v.More(int(more), "file", "files")
		}
	}

	v.Blank()
	if len(r.Events) == 0 {
		v.Section("Recent events", "none")
	} else {
		v.Section("Recent events", fmt.Sprintf("latest %s", view.Count(int64(len(r.Events)))))
		rows := make([]view.FileRow, len(r.Events))
		for i, e := range r.Events {
			rows[i] = eventRow(e.RootPath, e.Event, fmt.Sprintf("scan #%d", e.ScanID))
		}
		v.Files(view.FileList{Columns: []view.Column{{Header: "scan"}, {Header: "event"}}, Rows: rows})
	}

	v.Blank()
	renderSnapshots(v, r)
}

// rootEntries writes each root with its totals, its settings, the filesystem it is mounted on and its last scan:
// the report's Roots section and filo roots (docs/design/terminal-output.md, Scan and roots).
func rootEntries(v *view.Renderer, roots []store.RootTotal) {
	for _, t := range roots {
		facts := []string{view.Plural(t.Files, "file", "files"), report.Size(t.Bytes)}
		if t.Links > 0 {
			facts = append(facts, view.Plural(t.Links, "symlink", "symlinks"))
		}
		v.Entry(2, t.Root.Path, facts...)
		v.Detail(4, v.Join(settingsParts(t.Root.Settings)...))
		if t.Root.MountPath != "" {
			v.DetailPath(4, "on the filesystem mounted at ", t.Root.MountPath)
		}
		if ls := t.LastScan; ls != nil {
			scope := "whole root"
			if ls.Scope != "" {
				scope = ls.Scope
			}
			v.Detail(4, fmt.Sprintf("last scan #%d, %s, %s: %s seen, new %s, changed %s, moved %s, missing %s, errors %s",
				ls.ID, report.Time(ls.FinishedUTC), scope, view.Count(ls.FilesSeen), view.Count(ls.New), view.Count(ls.Changed),
				view.Count(ls.Moved), view.Count(ls.Missing), view.Count(ls.Errors)))
		} else {
			v.Detail(4, "never scanned")
		}
	}
}

// settingsParts describes a root's settings in a few words each: whether hidden files are skipped, and the names
// ignored. The names always skipped (node_modules and the rest) are left out: filo help roots lists them.
func settingsParts(set store.Settings) []string {
	parts := []string{"hidden files skipped"}
	if set.IncludeHidden {
		parts[0] = "hidden files included"
	}
	if len(set.Ignore) > 0 {
		parts = append(parts, "ignoring "+strings.Join(set.Ignore, ", "))
	}
	return parts
}

// notCountedLine says what is kept out of the duplicate groups on purpose: "1 excluded directory, 2 contents marked
// always and 1 set of identical files kept as separate files, these are not counted as duplicates (use "filo
// duplicates" to view)", or "" when nothing is.
func notCountedLine(n store.NotCounted) string {
	var parts []string
	if n.Dirs > 0 {
		parts = append(parts, view.Plural(n.Dirs, "excluded directory", "excluded directories"))
	}
	if n.Always > 0 {
		parts = append(parts, view.Plural(n.Always, "content marked always", "contents marked always"))
	}
	if n.RecordSets > 0 {
		parts = append(parts, view.Plural(n.RecordSets, "set of identical files kept as separate files",
			"sets of identical files kept as separate files"))
	}
	if len(parts) == 0 {
		return ""
	}
	list := parts[len(parts)-1]
	if len(parts) > 1 {
		list = strings.Join(parts[:len(parts)-1], ", ") + " and " + list
	}
	return list + `, these are not counted as duplicates (use "filo duplicates" to view)`
}

// renderRetention writes the retention section: how many files need a retention (and where most of them are), how
// many are kept, past their retention, or deleted by filo.
func renderRetention(v *view.Renderer, r report.Report) {
	var total int64
	for _, n := range r.Status {
		total += n
	}
	if total == 0 {
		v.Section("Retention", "none")
		renderPolicies(v, r) // a policy or a trigger can need attention before any file uses it
		renderTriggers(v, r)
		return
	}
	v.Section("Retention", view.Plural(total, "file or symlink", "files and symlinks"))
	if r.RuleSet > 0 {
		v.Count(view.Neutral, view.Count(r.RuleSet)+" with a policy set by directory rules (filo rules)")
	}
	if r.Undecided == 0 {
		v.Count(view.Done, "no file needs a retention")
	} else {
		var parts []string
		for _, st := range store.Statuses {
			if n := r.Status[st]; n > 0 && st.NeedsDecision() {
				parts = append(parts, report.StatusLabel(st)+" "+view.Count(n))
			}
		}
		v.Count(view.Attention, view.Plural(r.Undecided, "needs", "need")+" a retention ("+
			strings.Join(parts, ", ")+")")
	}
	if r.Undecided > 0 { // right under the line it explains
		v.Detail(4, fmt.Sprintf("Where most need one (to depth %d)", report.DirDepth))
		rows := make([]view.FileRow, len(r.UndecidedIn))
		for i, g := range r.UndecidedIn {
			rows[i] = view.FileRow{Root: g.Root, Rel: g.Rel, Cells: []string{view.Count(g.Files), report.Size(g.Bytes)}}
		}
		v.Files(view.FileList{Columns: []view.Column{{Header: "files", Right: true}, {Header: "size", Right: true}},
			Rows: rows})
		v.Detail(4, "Next: filo export [DIR] -o FILE, then filo update FILE, or filo rules add --directory DIR --retention POLICY")
	}
	// The files no rule gives a policy, each with the rules that match it equally (they are among those above).
	if n := int64(len(r.RuleTies)); n > 0 {
		v.Count(view.Attention, view.Count(n)+" not given a policy: "+tieWhy(r.RuleTies))
		rows := make([]view.FileRow, len(r.RuleTies))
		for i, t := range r.RuleTies {
			var ps []string
			for _, x := range t.Rules {
				ps = append(ps, x.Pattern)
			}
			dir := t.Rules[0].Dir // the rules of one directory tie
			if dir == "" {
				dir = "the root"
			}
			rows[i] = view.FileRow{Root: t.RootPath, Rel: t.Path, Note: "rules of " + dir + ": " + strings.Join(ps, ", ")}
		}
		v.Files(view.FileList{Rows: rows, Max: v.Overview(), More: "files", MoreOne: "file"})
	}

	// The files whose policy is a period and which have no file_date: the fix is named, with their policies.
	if n := r.Status[store.StatusNeedsFileDate]; n > 0 {
		v.Count(view.Attention, view.Plural(n, "file needs a file_date: its policy counts", "files need a file_date: "+
			"their policy counts")+" from it ("+strings.Join(r.NeedDateIn, "; ")+")")
	}
	if n := r.Status[store.StatusKept]; n > 0 {
		v.Count(view.Neutral, view.Count(n)+" kept until a later date")
	}
	if n := r.Status[store.StatusForever]; n > 0 {
		v.Count(view.Neutral, view.Count(n)+" kept forever")
	}
	if n := r.Status[store.StatusNoEnd]; n > 0 { // the pile stays visible, with how to list it (docs/design/covers.md)
		v.Count(view.Neutral, view.Count(n)+" with no end")
		v.Detail(4, "Next: filo find --covers open")
	}
	if n := r.Status[store.StatusWaiting]; n > 0 {
		v.Count(view.Neutral, view.Count(n)+" waiting for a trigger")
	}
	if n := r.Status[store.StatusExpired]; n > 0 {
		v.Count(view.Attention, view.Plural(n, "past its", "past their")+" retention: see filo dispose")
	}
	if d := r.Deleted; d.Files > 0 {
		last := ""
		if d.LastRunUTC != "" {
			last = fmt.Sprintf(" (last run %s: %s, %s)", report.Time(d.LastRunUTC), view.Plural(d.LastFiles, "file", "files"),
				report.Size(d.LastBytes))
		}
		v.Count(view.Neutral, fmt.Sprintf("deleted by filo: %s, %s freed%s", view.Plural(d.Files, "file", "files"),
			report.Size(d.Bytes), last))
	}
	renderPolicies(v, r)
	renderTriggers(v, r)
}

// tieWhy says why tied files got no policy, for the scan and the report alike: "two rules match it equally",
// "3 rules match it equally", "two or more rules match each equally".
func tieWhy(ties []store.RuleTie) string {
	switch {
	case len(ties) == 1 && len(ties[0].Rules) == 2:
		return "two rules match it equally"
	case len(ties) == 1:
		return view.Count(int64(len(ties[0].Rules))) + " rules match it equally"
	}
	return "two or more rules match each equally"
}

// renderPolicies writes the policies line, when there are policies: how many, and how many need attention (marked
// so when some do).
func renderPolicies(v *view.Renderer, r report.Report) {
	if r.Policies == 0 {
		return
	}
	line, mark := view.Plural(r.Policies, "policy", "policies"), view.Neutral
	if r.PolicyAttn > 0 {
		line, mark = line+", "+view.Plural(r.PolicyAttn, "needs attention", "need attention"), view.Attention
	}
	v.Count(mark, line+" (filo retention)")
}

// renderTriggers writes the triggers line, when there are triggers: how many, and how many are due for review
// (marked so when some are, with what to answer; docs/design/triggers.md, "Reviewing a waiting trigger").
func renderTriggers(v *view.Renderer, r report.Report) {
	if r.Triggers == 0 {
		return
	}
	line, mark := view.Plural(r.Triggers, "trigger", "triggers"), view.Neutral
	if n := int64(len(r.TriggersDue)); n > 0 {
		line, mark = line+", "+view.Count(n)+" due for review", view.Attention
	}
	v.Count(mark, line+" (filo triggers)")
	if len(r.TriggersDue) > 0 {
		v.Detail(4, dueTriggersNext(r.TriggersDue))
	}
}

// renderSnapshots shows the register's copies, and warns when they are missing or behind, which is how a failing
// snapshot gets noticed when filo runs from a timer.
func renderSnapshots(v *view.Renderer, r report.Report) {
	sn := r.Snapshots
	upgrades := ""
	if sn.PreUpgrade > 0 {
		upgrades = fmt.Sprintf(" (and %s from before an upgrade)", view.Plural(int64(sn.PreUpgrade), "copy", "copies"))
	}
	switch {
	case sn.Problem != "":
		v.Section("Register snapshots")
		v.CountName(view.Attention, "cannot read ", sn.Dir, ": "+sn.Problem)
	case sn.Count == 0 && sn.LatestWrite.IsZero():
		v.Section("Register snapshots", "none yet")
		v.Detail(4, "one is written after each command that changes the register"+upgrades)
	case sn.Count == 0:
		v.Section("Register snapshots", "none")
		v.CountName(view.Attention, "none in ", sn.Dir, ", though the register has changed"+upgrades+
			"; see the warning after each command")
	default:
		v.Section("Register snapshots", fmt.Sprintf("%d, latest %s%s", sn.Count, report.LocalTime(sn.Latest), upgrades))
		v.DetailPath(4, "", sn.Dir)
		if sn.Latest.Before(sn.LatestWrite) {
			v.Count(view.Attention, "the register changed at "+report.LocalTime(sn.LatestWrite)+", after the latest "+
				"snapshot; see the warning after each command")
		}
	}
	if sn.Future > 0 {
		v.Count(view.Attention, view.Plural(int64(sn.Future), "snapshot is", "snapshots are")+" dated in the future (was the "+
			"clock ahead?); kept, but not counted as the latest")
	}
}

// eventRow is one event as a row of an event list, under root: the cells given, then the event's word, its path
// (with the path it came from for a move) and its detail as the note. The report's recent events and a scan's
// changes are both made of these rows, so an event reads the same in both.
func eventRow(root string, e store.Event, cells ...string) view.FileRow {
	word, from := report.EventParts(e)
	rel := e.Path
	if rel == "" {
		rel = "." // an event on the root itself (an unreadable root directory)
	}
	fromRoot := ""
	if _, other, ok := strings.Cut(e.Detail, store.EventFromRoot); ok && from != "" {
		fromRoot = other // came back from another root: its earlier path is relative to that root
	}
	return view.FileRow{Root: root, Rel: rel, From: from, FromRoot: fromRoot, Note: e.Detail,
		Cells: append(slices.Clip(cells), word)}
}
