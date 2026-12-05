package cli

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/alansav/filo/internal/info"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// decisions says how many need a decision: "1 needs a decision", "3 need a decision", or "" for none.
func decisions(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 needs a decision"
	}
	return view.Count(int64(n)) + " need a decision"
}

// dirName is the directory's own name: its last part, or the root's.
func dirName(d info.Dir) string {
	if d.Dir == "" {
		return filepath.Base(d.RootPath)
	}
	return path.Base(d.Dir)
}

// renderDir writes the directory: its title line, then its Directory and Rules parts and its contents. Without
// recursive, the contents are its subdirectories (each with its whole subtree's counts) and its own files; with it,
// a block per directory at it and below, each with its own files and the rules set on it.
func renderDir(v *view.Renderer, d info.Dir, n, total int, recursive bool) {
	own, subtree := d.Index()
	files := own[d.Dir] // the files the title and the Directory part count
	if recursive {
		files = d.Files
	}
	var size int64
	for _, e := range files {
		size += e.Size
	}
	dirs := d.Subdirs(recursive, subtree)
	name, facts := dirName(d), []string{}
	if recursive {
		name += " and below"
	}
	if len(dirs) > 0 {
		facts = append(facts, view.Plural(int64(len(dirs)), "directory", "directories"))
	}
	facts = append(facts, view.Plural(int64(len(files)), "file", "files"), report.Size(size))
	abs := store.AbsPath(d.RootPath, d.Dir)
	v.Subject(view.Subject{N: n, Total: total, Name: name, Status: "directory", Facts: facts, Dir: filepath.Dir(abs)})

	v.Part("Directory")
	root := view.Field{Label: "root", Value: d.RootPath, Path: true}
	if d.Reachable {
		root.Note = "reachable"
		if d.LastScanUTC != "" {
			root.Note = v.Join(root.Note, "last scan "+info.Date(d.LastScanUTC))
		}
	} else {
		root.Attention = "not reachable: " + d.Why
	}
	v.Fields(0, []view.Field{{Label: "path", Value: abs, Path: true}, root,
		{Label: "files", Value: v.Join(dirCounts(d, files, recursive)...)}})

	if len(d.Rules) == 0 {
		v.Part("Rules", "none")
	} else {
		v.Part("Rules", "in the order tried")
		v.HeadedTable(nil, ruleRows(v, d.RootPath, d.Rules))
	}
	var ties []store.RuleTie
	for _, t := range d.Ties {
		if recursive || info.Parent(t.Path) == d.Dir {
			ties = append(ties, t)
		}
	}
	if len(ties) > 0 {
		v.Count(view.Attention, view.Plural(int64(len(ties)), "file", "files")+": "+tieWhy(ties)+
			", so no rule gives a policy (filo rules lists the ties)")
	}

	if recursive {
		renderBlocks(v, d, dirs, own)
		return
	}
	if len(dirs) > 0 {
		v.Part("Directories", view.Count(int64(len(dirs))))
		rows := make([]view.ListRow, len(dirs))
		for i, sub := range dirs {
			t := subtree[sub]
			rows[i] = view.ListRow{Name: path.Base(sub) + "/", Size: v.Join(view.Plural(int64(t.Files), "file",
				"files"), report.Size(t.Bytes)), Status: decisions(t.Attention), Attention: t.Attention > 0}
		}
		v.List(rows)
	}
	if len(files) == 0 {
		v.Part("Files", "none")
		return
	}
	v.Part("Files", view.Count(int64(len(files))))
	v.List(listRows(v, files))
}

// dirCounts is the Directory part's files line, in parts: "12 present", "1 missing", "1 unreadable", "4 deleted by
// filo".
func dirCounts(d info.Dir, files []store.DirEntry, recursive bool) []string {
	var present, missing, unreadable int64
	for _, e := range files {
		switch {
		case !e.Present:
			missing++
		case e.Status == store.StatusUnreadable:
			unreadable++
		default:
			present++
		}
	}
	var deleted int64
	for _, p := range d.Deleted {
		if recursive || info.Parent(p) == d.Dir {
			deleted++
		}
	}
	parts := []string{view.Count(present) + " present"}
	if missing > 0 {
		parts = append(parts, view.Count(missing)+" missing")
	}
	if unreadable > 0 {
		parts = append(parts, view.Count(unreadable)+" unreadable")
	}
	if deleted > 0 {
		parts = append(parts, view.Count(deleted)+" deleted by filo")
	}
	return parts
}

// ruleRows is the rules as table rows: the directory each is set on, its pattern, and its policy.
func ruleRows(v *view.Renderer, root string, rs []store.Rule) []view.TableRow {
	rows := make([]view.TableRow, len(rs))
	for i, r := range rs {
		rows[i] = view.TableRow{Name: v.Tilde(store.AbsPath(root, r.Dir)), Cells: []string{r.Pattern, rulePolicy(r)}}
	}
	return rows
}

// rulePolicy is a rule's policy with its value: "bills (7y)", "tax (no value yet)".
func rulePolicy(r store.Rule) string {
	if r.PolicyValue == "" {
		return r.Policy + " (no value yet)"
	}
	return r.Policy + " (" + r.PolicyValue + ")"
}

// listRows is files as listing rows: name, size, and status with its place among copies.
func listRows(v *view.Renderer, files []store.DirEntry) []view.ListRow {
	rows := make([]view.ListRow, len(files))
	for i, e := range files {
		st, dup, a := info.EntryStatus(e)
		if dup != "" {
			st = v.Join(st, dup)
		}
		rows[i] = view.ListRow{Name: path.Base(e.Path), Size: report.Size(e.Size), Status: st, Attention: a}
	}
	return rows
}

// renderBlocks writes a block per directory, d's own first, then every directory below it (dirs) as ls -R does:
// each headed by its path from d's name, its file count and how many need a decision, then the rules set on it (d's
// own are in the Rules part) and its own files.
func renderBlocks(v *view.Renderer, d info.Dir, dirs []string, own map[string][]store.DirEntry) {
	for _, dir := range append([]string{d.Dir}, dirs...) {
		files := own[dir]
		attention := 0
		for _, e := range files {
			if _, _, a := info.EntryStatus(e); a {
				attention++
			}
		}
		head := dirName(d) + "/"
		switch {
		case dir == d.Dir:
		case d.Dir == "":
			head += dir + "/"
		default:
			head += strings.TrimPrefix(dir, d.Dir+"/") + "/"
		}
		count := view.Plural(int64(len(files)), "file", "files")
		if len(files) == 0 {
			count = "no files"
		}
		v.Block(head, decisions(attention), count)
		if dir != d.Dir {
			for _, r := range d.RulesBelow {
				if r.Dir == dir {
					v.Detail(4, "rule "+r.Pattern+" -> "+rulePolicy(r))
				}
			}
		}
		v.List(listRows(v, files))
	}
}
