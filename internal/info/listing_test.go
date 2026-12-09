package info

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
)

// noon is a stored UTC time, and noonDay its local date (2026-11-30 or 2026-12-01, by the time zone).
const noon = "2026-11-30T12:00:00Z"

var noonDay = func() string {
	t, err := time.Parse(time.RFC3339, noon)
	if err != nil {
		panic(err)
	}
	return t.Local().Format("2006-01-02")
}()

func TestParent(t *testing.T) {
	tests := []struct{ rel, want string }{
		{"a.txt", ""}, {"docs/a.txt", "docs"}, {"docs/x/a.txt", "docs/x"}, {"docs", ""},
	}
	for _, tc := range tests {
		if got := Parent(tc.rel); got != tc.want {
			t.Errorf("Parent(%q) = %q, want %q", tc.rel, got, tc.want)
		}
	}
}

func TestEntryStatus(t *testing.T) {
	present := func(st store.Status, dup store.DupState) store.DirEntry {
		return store.DirEntry{FileItem: store.FileItem{Status: st, KeepUntil: "2029-01-31", Trigger: "car-sold"},
			Present: true, Dup: dup}
	}
	tests := []struct {
		e              store.DirEntry
		status, dup    string
		needsAttention bool
	}{
		{present(store.StatusKept, store.DupNone), "kept until 2029-01-31", "", false},
		{present(store.StatusForever, store.DupCopies), "forever", "has copies", false},
		{present(store.StatusWaiting, store.DupRecord), "waiting for car-sold", "a separate record", false},
		{present(store.StatusInForce, store.DupOnPurpose), "in force", "copies on purpose", false},
		{present(store.StatusExpired, store.DupNone), "expired 2029-01-31", "", true},
		{present(store.StatusChanged, store.DupNone), "changed since its retention was set", "", true},
		{present(store.StatusUndated, store.DupNone), "undated", "", true},
		{present(store.StatusNeedsFileDate, store.DupNone), "needs a file_date", "", true},
		{present(store.StatusPossibleMove, store.DupNone), "possible move", "", true},
		{present(store.StatusUnreadable, store.DupNone), "unreadable", "", true},
		{present(store.Status("other"), store.DupNone), "other", "", false},
		{store.DirEntry{GoneUTC: noon, FileItem: store.FileItem{Status: store.StatusKept}},
			"missing since " + noonDay, "", true}, // missing: its status is not looked at
	}
	for _, tc := range tests {
		st, dup, a := EntryStatus(tc.e)
		if st != tc.status || dup != tc.dup || a != tc.needsAttention {
			t.Errorf("EntryStatus(%+v) = %q, %q, %v, want %q, %q, %v", tc.e, st, dup, a, tc.status, tc.dup,
				tc.needsAttention)
		}
	}
}

// dirOf is a listing of dir holding the files at the paths given: kept files of size 10, and undated files (needing
// a decision) of size 1 for the paths whose name starts with "u".
func dirOf(dir string, paths ...string) Dir {
	d := Dir{DirShown: store.DirShown{Dir: dir}, Reachable: true}
	for _, p := range paths {
		e := store.DirEntry{FileItem: store.FileItem{Path: p, Kind: "file", Size: 10, Status: store.StatusKept},
			Present: true}
		if strings.HasPrefix(path.Base(p), "u") {
			e.Status, e.Size = store.StatusUndated, 1
		}
		d.Files = append(d.Files, e)
	}
	return d
}

func TestIndex(t *testing.T) {
	d := dirOf("docs", "docs/a", "docs/u1", "docs/x/b", "docs/x/y/u2", "docs/z/c")
	own, subtree := d.Index()
	wantOwn := map[string][]string{"docs": {"docs/a", "docs/u1"}, "docs/x": {"docs/x/b"},
		"docs/x/y": {"docs/x/y/u2"}, "docs/z": {"docs/z/c"}}
	if len(own) != len(wantOwn) {
		t.Errorf("own has %d directories, want %d: %v", len(own), len(wantOwn), own)
	}
	for dir, want := range wantOwn {
		var got []string
		for _, e := range own[dir] {
			got = append(got, e.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("own[%q] = %v, want %v", dir, got, want)
		}
	}
	wantTally := map[string]Tally{
		"docs":     {Files: 5, Attention: 2, Bytes: 32},
		"docs/x":   {Files: 2, Attention: 1, Bytes: 11},
		"docs/x/y": {Files: 1, Attention: 1, Bytes: 1},
		"docs/z":   {Files: 1, Bytes: 10},
	}
	if len(subtree) != len(wantTally) {
		t.Errorf("subtree has %d directories, want %d", len(subtree), len(wantTally))
	}
	for dir, want := range wantTally {
		if got := subtree[dir]; got == nil || *got != want {
			t.Errorf("subtree[%q] = %+v, want %+v", dir, got, want)
		}
	}

	// The root itself: a file directly in it is under "", and every tally reaches "".
	_, subtree = dirOf("", "a", "x/u").Index()
	if got := subtree[""]; got == nil || *got != (Tally{Files: 2, Attention: 1, Bytes: 11}) {
		t.Errorf("root tally = %+v", got)
	}
}

func TestSubdirs(t *testing.T) {
	d := dirOf("docs", "docs/a", "docs/x/b", "docs/x/y/z/c", "docs/w/d")
	d.RulesBelow = []store.Rule{{Dir: "docs/r/s"}} // a rule on a directory with no files
	_, subtree := d.Index()
	tests := []struct {
		recursive bool
		want      []string
	}{
		{false, []string{"docs/w", "docs/x"}},
		{true, []string{"docs/r", "docs/r/s", "docs/w", "docs/x", "docs/x/y", "docs/x/y/z"}},
	}
	for _, tc := range tests {
		if got := d.Subdirs(tc.recursive, subtree); !slices.Equal(got, tc.want) {
			t.Errorf("Subdirs(%v) = %v, want %v", tc.recursive, got, tc.want)
		}
	}
	if got := dirOf("docs", "docs/a").Subdirs(true, map[string]*Tally{"docs": {Files: 1}}); len(got) != 0 {
		t.Errorf("no subdirectories: %v", got)
	}
}

func TestSummary(t *testing.T) {
	present := func(st store.Status) File {
		return File{Shown: store.Shown{FileItem: store.FileItem{Status: st, KeepUntil: "2029-01-31",
			Trigger: "car-sold"}, Present: true}}
	}
	tests := []struct {
		f              File
		want           string
		needsAttention bool
	}{
		{File{Shown: store.Shown{DeletedUTC: noon}}, "deleted by filo on " + noonDay, false},
		{File{Shown: store.Shown{GoneUTC: noon, GoneScan: 7}}, "missing since " + noonDay + " (scan #7)", true},
		{present(store.StatusKept), "kept until 2029-01-31", false},
		{present(store.StatusForever), "kept forever", false},
		{present(store.StatusWaiting), "waiting for car-sold", false},
		{present(store.StatusInForce), "in force, no end yet", false},
		{present(store.StatusExpired), "expired 2029-01-31", true},
		{present(store.StatusChanged), "changed since its retention was set", true},
		{present(store.StatusUndated), "needs a retention", true},
		{present(store.StatusNeedsFileDate), "needs a file_date", true},
		{present(store.StatusPossibleMove), "possible move", true},
		{present(store.StatusUnreadable), "unreadable", true},
		{present(store.Status("other")), "other", false},
	}
	for _, tc := range tests {
		got, a := tc.f.Summary()
		if got != tc.want || a != tc.needsAttention {
			t.Errorf("Summary of %+v = %q, %v, want %q, %v", tc.f.Shown, got, a, tc.want, tc.needsAttention)
		}
	}
}

func TestDate(t *testing.T) {
	for in, want := range map[string]string{noon: noonDay, "not a time": "not a time", "": ""} {
		if got := Date(in); got != want {
			t.Errorf("Date(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSharedOfNoDecisions covers only SharedOf's early return; its list of decisions is tested end to end, with synced
// directories.
func TestSharedOfNoDecisions(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil { // the store refuses a directory others can write to (umask 002)
		t.Fatal(err)
	}
	s, err := store.Open(context.Background(), store.Options{DBPath: filepath.Join(dir, "filo.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// A register with no shared decisions: none for any file.
	got, err := SharedOf(context.Background(), s, 1)
	if err != nil || got != nil {
		t.Errorf("SharedOf = %v, %v, want nil, nil", got, err)
	}
}
