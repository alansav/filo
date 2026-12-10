package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// section returns the lines of the plain report from the one starting with heading up to the next blank line.
func reportSection(t *testing.T, r report.Report, heading string) []string {
	t.Helper()
	var b strings.Builder
	renderReport(view.New(view.Options{Out: &b}), r)
	lines := strings.Split(b.String(), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, heading) {
			end := i + 1
			for end < len(lines) && lines[end] != "" {
				end++
			}
			return lines[i:end]
		}
	}
	t.Fatalf("no %q section in:\n%s", heading, b.String())
	return nil
}

func TestRenderUnreadable(t *testing.T) {
	tests := []struct {
		name  string
		rows  []store.UnreadableRow
		total int64
		want  []string
	}{
		{"none", nil, 0, []string{"Unreadable files   none"}},
		{"all shown", []store.UnreadableRow{{Root: "/r", Rel: "a", Since: 2},
			{Root: "/r", Rel: "b", Since: 5}}, 2, []string{
			"Unreadable files   2",
			"    since",
			"    scan #2   /r/a",
			"    scan #5   /r/b",
		}},
		{"more than the top", []store.UnreadableRow{{Root: "/r", Rel: "a", Since: 2}}, 1235, []string{
			"Unreadable files   1,235",
			"    since",
			"    scan #2   /r/a",
			"    ... 1,234 more files",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := reportSection(t, report.Report{Unreadable: tc.rows, UnreadTotal: tc.total}, "Unreadable files")
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestRenderRetention(t *testing.T) {
	tests := []struct {
		name string
		r    report.Report
		want []string
	}{
		{"nothing to decide", report.Report{Status: map[store.Status]int64{store.StatusKept: 3, store.StatusForever: 1,
			store.StatusNoEnd: 4, store.StatusWaiting: 2}},
			[]string{
				"Retention   10 files and symlinks",
				"  [ok] no file needs a retention",
				"  - 3 kept until a later date",
				"  - 1 kept forever",
				"  - 4 with no end",
				"    Next: filo find --covers open",
				"  - 2 waiting for a trigger",
			}},
		{"undecided and expired", report.Report{
			Roots: []store.RootTotal{{Root: store.Root{Path: "/r"}}},
			Status: map[store.Status]int64{store.StatusUndated: 1200, store.StatusChanged: 2,
				store.StatusExpired: 1},
			Undecided:   1202,
			UndecidedIn: []report.DirGroup{{Root: "/r", Rel: "docs", Files: 1202, Bytes: 2048}},
		}, []string{
			"Retention   1,203 files and symlinks",
			"  [!] 1,202 need a retention (no retention 1,200, past retention, changed since it was set 2)",
			"    Where most need one (to depth 2)",
			"    files      size",
			"    1,202   2.0 KiB   docs",
			"    Next: filo export [DIR] -o FILE, then filo update FILE, or filo rules add --directory DIR --retention POLICY",
			"  [!] 1 past its retention: see filo dispose",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := reportSection(t, tc.r, "Retention")
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestRenderSnapshots(t *testing.T) {
	latest := time.Date(2026, 11, 13, 10, 0, 0, 0, time.Local)
	tests := []struct {
		name string
		sn   store.SnapshotInfo
		want []string
	}{
		{"none yet", store.SnapshotInfo{Dir: "/d"}, []string{"Register snapshots   none yet",
			"    one is written after each command that changes the register"}},
		{"current", store.SnapshotInfo{Dir: "/d", Count: 2, Latest: latest, LatestWrite: latest}, []string{
			"Register snapshots   2, latest 2026-11-13 10:00", "    /d"}},
		{"behind the latest write", store.SnapshotInfo{Dir: "/d", Count: 1, Latest: latest,
			LatestWrite: latest.Add(time.Hour)}, []string{"Register snapshots   1, latest 2026-11-13 10:00", "    /d",
			"  [!] the register changed at 2026-11-13 11:00, after the latest snapshot; see the warning after each " +
				"command"}},
		{"only future-dated ones", store.SnapshotInfo{Dir: "/d", Future: 2, LatestWrite: latest}, []string{
			"Register snapshots   none",
			"  [!] none in /d, though the register has changed; see the warning after each command",
			"  [!] 2 snapshots are dated in the future (was the clock ahead?); kept, but not counted as the latest"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := reportSection(t, report.Report{Snapshots: tc.sn}, "Register snapshots")
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestRenderDuplicatesAndEvents(t *testing.T) {
	var b strings.Builder
	renderReport(view.New(view.Options{Out: &b}), report.Report{Roots: []store.RootTotal{{Root: store.Root{Path: "/r"}}},
		Duplicates: store.Duplicates{NotCounted: store.NotCounted{Dirs: 1, Always: 2, RecordSets: 1}},
		Events:     []store.EventRow{{Event: store.Event{Kind: "error", Detail: "permission denied"}, ScanID: 4, RootPath: "/r"}},
	})
	for _, want := range []string{"Duplicates   no groups\n",
		"  [kept] 1 excluded directory, 2 contents marked always and 1 set of identical files kept as separate files, " +
			"these are not counted as duplicates (use \"filo duplicates\" to view)\n",
		"    scan #4   error   .   permission denied\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// TestnotCountedLine: only what there is is named, in order; nothing is no line.
func TestNotCountedLine(t *testing.T) {
	tests := []struct {
		n    store.NotCounted
		want string
	}{
		{store.NotCounted{}, ""},
		{store.NotCounted{Always: 1},
			`1 content marked always, these are not counted as duplicates (use "filo duplicates" to view)`},
		{store.NotCounted{RecordSets: 6}, `6 sets of identical files kept as separate files, these are not counted ` +
			`as duplicates (use "filo duplicates" to view)`},
		{store.NotCounted{Dirs: 2, RecordSets: 3}, `2 excluded directories and 3 sets of identical files kept as ` +
			`separate files, these are not counted as duplicates (use "filo duplicates" to view)`},
		{store.NotCounted{Dirs: 1, Always: 2, RecordSets: 1}, `1 excluded directory, 2 contents marked always and 1 ` +
			`set of identical files kept as separate files, these are not counted as duplicates (use "filo ` +
			`duplicates" to view)`},
	}
	for _, tc := range tests {
		if got := notCountedLine(tc.n); got != tc.want {
			t.Errorf("notCountedLine(%+v) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// TestRenderTriggers is scenario D1 in the report: the triggers line counts the triggers, and flags those due for
// review with what to answer, also when no file has a retention yet.
func TestRenderTriggers(t *testing.T) {
	car := store.Trigger{Name: "car-sold", Review: "3m"}
	terms := store.Trigger{Name: "terms-v2", Review: "1y"}
	kept := map[store.Status]int64{store.StatusKept: 1}
	tests := []struct {
		name string
		r    report.Report
		want []string
	}{
		{"none due", report.Report{Status: kept, Triggers: 2}, []string{
			"  - 2 triggers (filo triggers)",
		}},
		{"one due", report.Report{Status: kept, Triggers: 2, TriggersDue: []store.Trigger{car}}, []string{
			"  [!] 2 triggers, 1 due for review (filo triggers)",
			"    Next: has car-sold happened? filo triggers set car-sold --fired DATE, or if not yet, " +
				"filo triggers set car-sold --next-review 3m",
		}},
		{"two due, no files", report.Report{Triggers: 2, TriggersDue: []store.Trigger{car, terms}}, []string{
			"  [!] 2 triggers, 2 due for review (filo triggers)",
			"    Next: filo triggers --due; for each, filo triggers set NAME --fired DATE, or if not yet, " +
				"filo triggers set NAME --next-review PERIOD",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := reportSection(t, tc.r, "Retention")
			got = got[len(got)-len(tc.want):]
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestRenderEmptyRetention(t *testing.T) {
	if got := reportSection(t, report.Report{}, "Retention"); strings.Join(got, "\n") != "Retention   none" {
		t.Errorf("got %q, want one line", got)
	}
}
