package duplicates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/fsid"
	"github.com/alansav/filo/internal/store"
)

// TestCheckGroups: a decided group checked against the disk (step 2): what it will do, or why it is left alone. The
// end-to-end tests of filo duplicates apply (internal/cli) cover the rest against a real register.
func TestCheckGroups(t *testing.T) {
	type copyCase struct {
		rel       string
		keepUntil string
		gone      bool // not on disk
		deleted   bool // deleted by filo
		changed   bool // its size on disk differs from the register's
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
				ec.Hash, ec.ReviewedHash, ec.KeepUntil = "h", "h", c.keepUntil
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
			if j.State != tc.want || !strings.Contains(j.Reason, tc.reason) || (tc.reason == "") != (j.Reason == "") {
				t.Errorf("state %d, reason %q; want %d, %q", j.State, j.Reason, tc.want, tc.reason)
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
	if j := jobs[0]; j.State != JobSkipped || !strings.Contains(j.Reason, "is the drive mounted?") {
		t.Errorf("state %d, reason %q; want skipped, the drive", j.State, j.Reason)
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
	if second.State != JobDone || !strings.Contains(second.Reason, "group 1 of export #1") {
		t.Errorf("second: state %d, reason %q; want done by group 1 of export #1", second.State, second.Reason)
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
}
