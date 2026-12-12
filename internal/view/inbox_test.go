package view

import "testing"

// TestInboxes: each inbox's waiting line, a count of none left out, the inbox relative to the heading's root.
func TestInboxes(t *testing.T) {
	r, b := plainView()
	r.Heading("Report", Where{Roots: []string{"/home/u/Documents"}})
	b.Reset()
	r.Inboxes([]InboxLine{
		{Root: "/home/u/Documents", Dir: "inbox", ToFile: 2, NoRule: 5, OldestDays: 41, Questions: 2,
			Hint: "filo rules apply"},
		{Root: "/home/u/Documents", Dir: "scans", Stuck: 1, OldestDays: 1},
		{Root: "/home/u/Documents", Dir: "new", NoRule: 1},
		{Root: "/media/archive", Questions: 1},
	})
	want := "" +
		"  [!] inbox/: 2 to file, 5 no rule matches, the oldest 41 days; 2 waiting for an answer (filo rules apply)\n" +
		"  [!] scans/: 1 that cannot be filed, the oldest 1 day\n" +
		"  [!] new/: 1 no rule matches, the oldest under a day\n" +
		"  [!] /media/archive/: 1 waiting for an answer\n"
	if got := b.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
