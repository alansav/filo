package report

import (
	"testing"

	"github.com/alansav/filo/internal/store"
)

func TestDirGroups(t *testing.T) {
	items := []store.FileItem{
		{RootPath: "/r", Path: "a.txt", Kind: "file", Size: 1},
		{RootPath: "/r", Path: "docs/x/y/z.txt", Kind: "file", Size: 10},
		{RootPath: "/r", Path: "docs/x/w.txt", Kind: "file", Size: 10},
		{RootPath: "/r", Path: "docs/x/link", Kind: "symlink", Size: 99},
		{RootPath: "/s", Path: "b", Kind: "file", Size: 5},
	}
	got := DirGroups(items, 2, 2)
	want := []DirGroup{{Root: "/r", Rel: "docs/x", Files: 3, Bytes: 20},
		{Root: "/r", Rel: ".", Files: 1, Bytes: 1}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("group %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestStatusLabel(t *testing.T) {
	tests := []struct {
		s    store.Status
		want string
	}{
		{store.StatusUnreadable, "unreadable"},
		{store.StatusPossibleMove, "possible moves"},
		{store.StatusNeedsFileDate, "no file_date for their policy"},
		{store.StatusUndated, "no retention"},
		{store.StatusChanged, "past retention, changed since it was set"},
		{store.StatusExpired, "past retention"},
		{store.StatusKept, "kept"},
		{store.StatusForever, "kept forever"},
		{store.StatusWaiting, "waiting for a trigger"},
		{store.StatusInForce, "in force, no end"},
		{store.Status("something-new"), "something-new"}, // an unknown status is shown as it is
	}
	for _, tc := range tests {
		if got := StatusLabel(tc.s); got != tc.want {
			t.Errorf("StatusLabel(%q) = %q, want %q", tc.s, got, tc.want)
		}
	}
}

func TestPolicyAttention(t *testing.T) {
	const today = "2026-12-09"
	tests := []struct {
		name string
		p    store.Policy
		want PolicyNeed
	}{
		{"no value", store.Policy{Value: "", Files: 3}, PolicyNoValue},
		{"date passed, no files", store.Policy{Value: "2026-01-01"}, PolicyPassedNone},
		{"date today, no files", store.Policy{Value: today}, PolicyPassedNone},
		{"date passed, files", store.Policy{Value: "2026-01-01", Files: 2}, PolicyPassed},
		{"date to come", store.Policy{Value: "2030-01-01", Files: 2}, PolicyFine},
		{"period, files without file_date", store.Policy{Value: "7y", Files: 2, NoFileDate: 1}, PolicyNoFileDate},
		{"period, all dated", store.Policy{Value: "7y", Files: 2}, PolicyFine},
		{"forever", store.Policy{Value: store.Forever, Files: 2}, PolicyFine},
		{"forever is never passed", store.Policy{Value: store.Forever}, PolicyFine},
	}
	for _, tc := range tests {
		if got := PolicyAttention(tc.p, today); got != tc.want {
			t.Errorf("%s: PolicyAttention(%+v) = %d, want %d", tc.name, tc.p, got, tc.want)
		}
	}
}

func TestEventParts(t *testing.T) {
	tests := []struct {
		e          store.Event
		word, from string
	}{
		{store.Event{Kind: "moved", OtherPath: "old/a.txt"}, "moved", "old/a.txt"},
		{store.Event{Kind: "possible_move", OtherPath: "old/b.txt"}, "possible move", "old/b.txt"},
		{store.Event{Kind: store.EventDeleted, OtherPath: "x"}, "deleted", ""},
		{store.Event{Kind: store.EventSameAsDeleted}, "new", ""},
		{store.Event{Kind: store.EventCopyTags}, "took tags", ""},
		{store.Event{Kind: store.EventOtherFS}, "other filesystem", ""},
		{store.Event{Kind: "missing", OtherPath: "x"}, "missing", ""}, // any other kind is its own word
	}
	for _, tc := range tests {
		word, from := EventParts(tc.e)
		if word != tc.word || from != tc.from {
			t.Errorf("EventParts(%+v) = %q, %q, want %q, %q", tc.e, word, from, tc.word, tc.from)
		}
	}
}
