package info

import (
	"path"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/store"
)

// Dir is one directory as filo info shows it.
type Dir struct {
	store.DirShown
	Reachable bool   // its root can be reached
	Why       string // why not
}

// LookDir checks the directory's root can be reached (mounted, still a directory).
func LookDir(d store.DirShown, root store.Root) Dir {
	if err := store.CheckRoot(root); err != nil {
		return Dir{DirShown: d, Why: err.Error()}
	}
	return Dir{DirShown: d, Reachable: true}
}

// Parent is the directory a '/'-separated path inside a root is in ("" for the root).
func Parent(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}

// EntryStatus is a file's status in a listing ("kept until 2029-01-31"), its place among copies ("has copies", or
// ""), and whether it needs a decision.
func EntryStatus(e store.DirEntry) (string, string, bool) {
	var st string
	attention := false
	if !e.Present {
		st, attention = "missing since "+Date(e.GoneUTC), true
	} else {
		switch e.Status {
		case store.StatusKept:
			st = "kept until " + e.KeepUntil
		case store.StatusForever:
			st = "forever"
		case store.StatusWaiting:
			st = "waiting for " + e.Trigger
		case store.StatusInForce:
			st = "in force"
		case store.StatusExpired:
			st, attention = "expired "+e.KeepUntil, true
		case store.StatusChanged:
			st, attention = "changed since its retention was set", true
		case store.StatusUndated:
			st, attention = "undated", true
		case store.StatusNeedsFileDate:
			st, attention = "needs a file_date", true
		case store.StatusPossibleMove:
			st, attention = "possible move", true
		case store.StatusUnreadable:
			st, attention = "unreadable", true
		default:
			st = string(e.Status)
		}
	}
	dup := ""
	switch e.Dup {
	case store.DupCopies:
		dup = "has copies"
	case store.DupRecord:
		dup = "a separate record"
	case store.DupOnPurpose:
		dup = "copies on purpose"
	}
	return st, dup, attention
}

// Tally is a subtree's files: how many, their size, and how many need a decision.
type Tally struct {
	Files, Attention int
	Bytes            int64
}

// Index groups the files once: each directory's own files, in path order, and the Tally of each directory's whole
// subtree, for every directory from a file's own up to d.
func (d Dir) Index() (map[string][]store.DirEntry, map[string]*Tally) {
	own := map[string][]store.DirEntry{}
	subtree := map[string]*Tally{}
	for _, e := range d.Files {
		p := Parent(e.Path)
		own[p] = append(own[p], e)
		_, _, a := EntryStatus(e)
		for {
			t := subtree[p]
			if t == nil {
				t = &Tally{}
				subtree[p] = t
			}
			t.Files++
			t.Bytes += e.Size
			if a {
				t.Attention++
			}
			if p == d.Dir || !store.IsAtOrUnder(p, d.Dir) {
				break
			}
			p = Parent(p)
		}
	}
	return own, subtree
}

// Subdirs is the directories below d to list: its own subdirectories holding files (recursive false), or every
// directory below it that holds a file or has a rule set on it, with the directories between it and them (recursive
// true). Ordered as ls -R lists them: a parent before the directories inside it.
func (d Dir) Subdirs(recursive bool, subtree map[string]*Tally) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		for p != d.Dir && store.IsAtOrUnder(p, d.Dir) && !seen[p] {
			if recursive || Parent(p) == d.Dir {
				seen[p] = true
				out = append(out, p)
			}
			if !recursive && Parent(p) == d.Dir {
				return
			}
			p = Parent(p)
		}
	}
	for p := range subtree {
		add(p)
	}
	if recursive {
		for _, r := range d.RulesBelow {
			add(r.Dir)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
	})
	return out
}
