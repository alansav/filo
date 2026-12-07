package duplicates

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/fsid"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// TestCheckGroups: a decided group checked against the disk (step 2): what it will do, or why it is left alone. The
// end-to-end tests of filo duplicates apply (internal/cli) cover the rest against a real register.
func TestCheckGroups(t *testing.T) {
	type copyCase struct {
		rel       string
		keepUntil string
		trigger   string // a waiting trigger's name, "" for none
		gone      bool   // not on disk
		deleted   bool   // deleted by filo
		changed   bool   // its size on disk differs from the register's
	}
	tests := []struct {
		name         string
		copies       []copyCase
		keep, delete []string // rels
		always       bool
		want         JobState
		reason       string // a part of the reason, "" for none
	}{
		{"keep one, delete one", []copyCase{{rel: "a/x"}, {rel: "b/x"}}, []string{"a/x"}, []string{"b/x"}, false,
			JobDelete, ""},
		{"a copy changed skips the group", []copyCase{{rel: "a/x"}, {rel: "b/x", changed: true}}, []string{"a/x"},
			[]string{"b/x"}, false, JobSkipped, "changed since the export"},
		{"the copy to delete gone outside filo", []copyCase{{rel: "a/x"}, {rel: "b/x", gone: true}}, []string{"a/x"},
			[]string{"b/x"}, false, JobDone, "removed outside filo"},
		{"the copy to delete deleted by filo", []copyCase{{rel: "a/x"}, {rel: "b/x", deleted: true}}, []string{"a/x"},
			[]string{"b/x"}, false, JobDone, "deleted by filo"},
		{"the copy to keep gone", []copyCase{{rel: "a/x", gone: true}, {rel: "b/x"}}, []string{"a/x"}, []string{"b/x"},
			false, JobSkipped, "no copy would be left"},
		{"the copy to delete lasts longer", []copyCase{{rel: "a/x", keepUntil: "2027-01-01"},
			{rel: "b/x", keepUntil: store.Forever}}, []string{"a/x"}, []string{"b/x"}, false, JobRefused, "lasts longer"},
		{"G1: delete a waiting copy, keep a dated one", []copyCase{{rel: "a/x", keepUntil: "2030-01-01"},
			{rel: "b/x", trigger: "car-sold"}}, []string{"a/x"}, []string{"b/x"}, false, JobRefused, "lasts longer (after car-sold)"},
		{"G1: keep one with the same trigger", []copyCase{{rel: "a/x", trigger: "car-sold"},
			{rel: "b/x", trigger: "car-sold"}}, []string{"a/x"}, []string{"b/x"}, false, JobDelete, ""},
		{"a kept copy with the trigger beside one dated", []copyCase{{rel: "a/x", trigger: "car-sold"},
			{rel: "b/x", keepUntil: "2027-01-01"}, {rel: "c/x", trigger: "car-sold"}}, []string{"a/x", "b/x"},
			[]string{"c/x"}, false, JobDelete, ""},
		{"two kept: a set of records", []copyCase{{rel: "a/x"}, {rel: "b/x"}}, []string{"a/x", "b/x"}, nil, false,
			JobRecord, ""},
		{"always", []copyCase{{rel: "a/x"}, {rel: "b/x"}}, nil, nil, true, JobRecord, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			key := GroupKey{Export: 1, Group: 1}
			p := GroupPlan{Key: key, Lines: []int{2}, Status: Decided, Always: tc.always}
			ids := map[string]int64{}
			var group []store.ExportedCopy
			for i, c := range tc.copies {
				id := int64(i + 1)
				ids[c.rel] = id
				ec := store.ExportedCopy{Group: 1, PathOpen: true}
				ec.FileID, ec.RootID, ec.RootPath, ec.Path = id, 1, root, c.rel
				ec.Hash, ec.ReviewedHash, ec.KeepUntil, ec.Trigger = "h", "h", c.keepUntil, c.trigger
				if c.deleted {
					ec.Deleted = "2026-12-01T00:00:00Z"
				}
				if !c.gone && !c.deleted {
					abs := filepath.Join(root, filepath.FromSlash(c.rel))
					if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(abs, []byte("same"), 0o600); err != nil {
						t.Fatal(err)
					}
					fi, err := os.Lstat(abs)
					if err != nil {
						t.Fatal(err)
					}
					ec.Size, ec.MtimeNS = fi.Size(), fi.ModTime().UnixNano()
					if id, ok := fsid.FromFileInfo(fi); ok {
						ec.Ino = id.Ino
					}
					if c.changed {
						ec.Size++
					}
				}
				group = append(group, ec)
			}
			for _, r := range tc.keep {
				p.Keep = append(p.Keep, ids[r])
			}
			for _, r := range tc.delete {
				p.Delete = append(p.Delete, ids[r])
			}
			roots := []store.Root{{ID: 1, Path: root}}
			jobs := checkGroups([]GroupPlan{p}, map[int64][]store.ExportedCopy{1: group}, rootChecker(roots))
			if len(jobs) != 1 {
				t.Fatalf("%d jobs, want 1", len(jobs))
			}
			j := jobs[0]
			if j.State != tc.want || !strings.Contains(j.Reason.Text, tc.reason) || (tc.reason == "") != (j.Reason.Text == "") {
				t.Errorf("state %d, reason %q; want %d, %q", j.State, j.Reason.Text, tc.want, tc.reason)
			}
		})
	}
}

// TestCheckGroupsRootNotThere: a copy whose root cannot be checked is never gone: its group is skipped.
func TestCheckGroupsRootNotThere(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "unplugged")
	ec := store.ExportedCopy{Group: 1, PathOpen: true}
	ec.FileID, ec.RootID, ec.RootPath, ec.Path = 1, 1, missing, "x"
	p := GroupPlan{Key: GroupKey{Export: 1, Group: 1}, Status: Decided, Keep: []int64{1}}
	jobs := checkGroups([]GroupPlan{p}, map[int64][]store.ExportedCopy{1: {ec}},
		rootChecker([]store.Root{{ID: 1, Path: missing}}))
	if j := jobs[0]; j.State != JobSkipped || !strings.Contains(j.Reason.Text, "is the drive mounted?") {
		t.Errorf("state %d, reason %q; want skipped, the drive", j.State, j.Reason.Text)
	}
}

// TestOnce: two overlapping exports holding the same group with the same actions: the later group does only what the
// earlier one does not already do.
func TestOnce(t *testing.T) {
	cp := func(id int64) store.ExportedCopy {
		var c store.ExportedCopy
		c.FileID = id
		return c
	}
	first := &Job{Key: GroupKey{Export: 1, Group: 1}, State: JobDelete, Keep: []store.ExportedCopy{cp(1)},
		Delete: []store.ExportedCopy{cp(2)}}
	second := &Job{Key: GroupKey{Export: 2, Group: 4}, State: JobDelete, Keep: []store.ExportedCopy{cp(1)},
		Delete: []store.ExportedCopy{cp(2)}}
	always1 := &Job{Key: GroupKey{Export: 1, Group: 2}, State: JobRecord, Always: true, Hash: "h"}
	always2 := &Job{Key: GroupKey{Export: 2, Group: 5}, State: JobRecord, Always: true, Hash: "h"}
	once([]*Job{first, second, always1, always2})
	if first.State != JobDelete || len(first.Delete) != 1 {
		t.Errorf("first: state %d, %d to delete; want it to delete its copy", first.State, len(first.Delete))
	}
	if second.State != JobDone || !strings.Contains(second.Reason.Text, "group 1 of export #1") {
		t.Errorf("second: state %d, reason %q; want done by group 1 of export #1", second.State, second.Reason.Text)
	}
	if always1.State != JobRecord || always2.State != JobDone {
		t.Errorf("always: states %d, %d; want the first to record, the second done", always1.State, always2.State)
	}
}

func TestKeepNote(t *testing.T) {
	for in, want := range map[string]string{"": "", store.Forever: "forever", "2027-12-31": "until 2027-12-31"} {
		var c store.Candidate
		c.KeepUntil = in
		if got := KeepNote(c); got != want {
			t.Errorf("KeepNote(%q) = %q, want %q", in, got, want)
		}
	}
	var waiting store.Candidate
	waiting.Trigger = "car-sold"
	if got := KeepNote(waiting); got != "after car-sold" {
		t.Errorf("KeepNote of a copy waiting for a trigger = %q, want after car-sold", got)
	}
	waiting.Retention, waiting.KeepUntil = "2027-12-31", "2027-12-31"
	if got := KeepNote(waiting); got != "until 2027-12-31" {
		t.Errorf("KeepNote of a waiting copy with a date = %q, want until 2027-12-31", got)
	}
	var inForce store.Candidate
	inForce.Retention, inForce.CoversFrom, inForce.CoversTo = "1y", "2026-12-06", covers.OpenEnd
	if got := KeepNote(inForce); got != "in force" {
		t.Errorf("KeepNote of a copy in force = %q, want in force", got)
	}
}

// TestDistinctOnDiskRecords: copies merged as one file on disk (a bind mount) are decided again: two records of one
// set plus the same file as one of them seen again is no group, whichever path holds the record; without records it
// is a group of two.
func TestDistinctOnDiskRecords(t *testing.T) {
	root := t.TempDir()
	in := func(rel string) string { return filepath.Join(root, rel) }
	for _, rel := range []string{"a", "b", "c"} {
		if err := os.WriteFile(in(rel), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(fsid.SetForTest(func(p string, real func(string) (fsid.ID, error)) (fsid.ID, error) {
		if p == in("c") {
			p = in("a") // c is a seen through a bind mount
		}
		id, err := real(p)
		id.Dev = 1
		return id, err
	}))
	cp := func(rel string, set int64) store.DupCopy {
		c := store.DupCopy{RecordSet: set}
		c.RootPath, c.Path = root, rel
		return c
	}
	tests := []struct {
		name   string
		copies []store.DupCopy
		group  bool
	}{
		{"records a and b, c the same file as a", []store.DupCopy{cp("a", 1), cp("b", 1), cp("c", 0)}, false},
		{"the record held on the bind-mounted path", []store.DupCopy{cp("a", 0), cp("b", 1), cp("c", 1)}, false},
		{"no records: a group of two", []store.DupCopy{cp("a", 0), cp("b", 0), cp("c", 0)}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DistinctOnDisk([]store.DupContent{{Hash: "h", Size: 1, Copies: tc.copies}})
			if (len(got) == 1) != tc.group {
				t.Errorf("groups after merging = %d, want group %v", len(got), tc.group)
			}
			if tc.group && len(got[0].Copies) != 2 {
				t.Errorf("copies = %d, want 2 (c merged into a)", len(got[0].Copies))
			}
		})
	}
}

// TestCheckCopySteps: a copy the register no longer knows as exported is skipped with a scan, then an export, as
// its next step.
func TestCheckCopySteps(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	copyAt := func(pathOpen, unreadable bool) store.ExportedCopy {
		var c store.ExportedCopy
		c.RootPath, c.Path, c.Hash, c.ReviewedHash = dir, "f", "h", "h"
		c.PathOpen, c.Unreadable = pathOpen, unreadable
		return c
	}
	noRootProblem := func(int64) string { return "" }
	for _, tt := range []struct {
		name string
		c    store.ExportedCopy
		want string
	}{
		{"back at its path", copyAt(false, false), "back at its path since the last scan"},
		{"unreadable at the last scan", copyAt(true, true), "the last scan could not read it"},
	} {
		st, why := checkCopy(tt.c, noRootProblem)
		if st != copyNot || why != next.With(tt.want, next.ScanThenExport, "") {
			t.Errorf("%s: %v %+v, want skipped: %q, then scan and export", tt.name, st, why, tt.want)
		}
	}
}

// TestReasonPaths: the copies a reason names are paths in their roots, beside its text, never in it, so a front end
// can show them relative to their root.
func TestReasonPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved := func(name string, pathOpen bool) store.ExportedCopy {
		var c store.ExportedCopy
		c.RootPath, c.Path, c.PathOpen = dir, name, pathOpen
		c.Other = next.Path{Root: dir, Rel: "a /new"}
		return c
	}
	noRootProblem := func(int64) string { return "" }
	for _, c := range []store.ExportedCopy{moved("gone", true), moved("f", false)} {
		_, why := checkCopy(c, noRootProblem)
		want := []next.Part{{Text: "moved since the export (now "}, {Path: c.Other, IsPath: true}, {Text: ")"}}
		if !slices.Equal(why.Parts(), want) || why.Step != next.ExportAgain {
			t.Errorf("%s: parts %+v, step %v; want %+v", c.Path, why.Parts(), why.Step, want)
		}
	}

	var x, y store.ExportedCopy
	x.RootPath, x.Path = dir, "x"
	y.RootPath, y.Path = dir, "y"
	kept, why, err := findKept(context.Background(), &Job{Keep: []store.ExportedCopy{x, y}})
	want := []next.Part{{Text: "no copy to keep could be checked, so none is deleted ("},
		{Path: next.Path{Root: dir, Rel: "x"}, IsPath: true}, {Text: ": no longer at this path; "},
		{Path: next.Path{Root: dir, Rel: "y"}, IsPath: true}, {Text: ": no longer at this path)"}}
	if kept != nil || err != nil || !slices.Equal(why.Parts(), want) {
		t.Errorf("findKept = %v, %v, parts %+v; want %+v", kept, err, why.Parts(), want)
	}
}

// TestTakes: each copy kept takes the tags of the copies to delete that it lacks, in any case: their union, each once,
// in the order filo tags lists them (docs/design/duplicates.md, "Tags of a deleted copy").
func TestTakes(t *testing.T) {
	cp := func(id int64) store.ExportedCopy {
		return store.ExportedCopy{Candidate: store.Candidate{FileItem: store.FileItem{FileID: id}}}
	}
	tg := func(s ...string) []tags.Tag {
		var out []tags.Tag
		for _, x := range s {
			v, err := tags.Parse(x)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	tests := []struct {
		name      string
		keep, del []int64
		tagsOf    map[int64][]tags.Tag
		want      map[int64]string
	}{
		{"no tags", []int64{1}, []int64{2}, nil, nil},
		{"the copy kept has them all, in another case", []int64{1}, []int64{2},
			map[int64][]tags.Tag{1: tg("Urgent", "type:bill"), 2: tg("urgent", "type:Bill")}, nil},
		{"the union of the copies deleted, each once, in order", []int64{1}, []int64{2, 3},
			map[int64][]tags.Tag{1: tg("type:bill"), 2: tg("year:2024", "urgent"), 3: tg("Urgent", "type:invoice")},
			map[int64]string{1: "urgent; type:invoice; year:2024"}},
		{"each copy kept, of a set of records", []int64{1, 2}, []int64{3},
			map[int64][]tags.Tag{2: tg("urgent"), 3: tg("urgent", "tax")},
			map[int64]string{1: "tax; urgent", 2: "tax"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var keep, del []store.ExportedCopy
			for _, id := range tt.keep {
				keep = append(keep, cp(id))
			}
			for _, id := range tt.del {
				del = append(del, cp(id))
			}
			got := map[int64]string{}
			for id, ts := range takes(keep, del, tt.tagsOf) {
				var names []string
				for _, x := range ts {
					names = append(names, x.String())
				}
				got[id] = strings.Join(names, "; ")
			}
			if len(got) != len(tt.want) {
				t.Fatalf("takes = %v, want %v", got, tt.want)
			}
			for id, w := range tt.want {
				if got[id] != w {
					t.Errorf("copy %d takes %q, want %q", id, got[id], w)
				}
			}
		})
	}
	h := heirs([]store.ExportedCopy{{Candidate: store.Candidate{FileItem: store.FileItem{FileID: 4, Path: "a/x"},
		RootID: 2}}})
	if want := []store.Heir{{FileID: 4, RootID: 2, Path: "a/x"}}; !slices.Equal(h, want) {
		t.Errorf("heirs = %+v, want %+v", h, want)
	}
}
