package view

import "testing"

// TestIgnoreWarning: the heading and notes, then the warning with a line only for each kind of work that has
// something, the tags as the three with the most files and how many more, a line for each synced directory left,
// and that it cannot be undone; entries and names escaped.
func TestIgnoreWarning(t *testing.T) {
	tags := []TagFiles{{"bills/gas", 1412}, {"car", 12}, {"household", 9}, {"a", 1}, {"b", 1}}
	tests := []struct {
		name string
		g    Ignore
		want string
	}{
		{"all", Ignore{Root: "/home/u/Documents", Entry: "Projects/old-vm", Files: 783, Retentions: 345, Tagged: 123,
			Tags: tags, FileDates: 40, Covers: 12, Rules: 2, Duplicates: 1, Synced: []string{"/home/u/Documents/Projects/old-vm/s"},
			Notes: []Overlap{{Covers, "Projects/old-vm/sub"}}},
			"Ignore   Projects/old-vm . ~/Documents\n" +
				"  - covers Projects/old-vm/sub\n" +
				"\n" +
				"[!] WARNING: 783 files will be removed from Filo, with your work on them:\n" +
				"    345 with a retention\n" +
				"    123 with tags: bills/gas 1,412 . car 12 . household 9 . and 2 more tags\n" +
				"    40 with a file date you set\n" +
				"    12 with a cover\n" +
				"    2 directory rules\n" +
				"    1 duplicates decision\n" +
				"    synced directory ~/Documents/Projects/old-vm/s: this device leaves it and writes nothing to its " +
				"journal, so the other devices keep their decisions\n" +
				"    This cannot be undone from Filo; the register as it is now is kept as a snapshot.\n"},
		{"only tags, one more", Ignore{Root: "/r", Entry: "bin", Files: 1, Tagged: 1, Tags: tags[:4]},
			"Ignore   bin . /r\n" +
				"\n" +
				"[!] WARNING: 1 file will be removed from Filo, with your work on them:\n" +
				"    1 with tags: bills/gas 1,412 . car 12 . household 9 . and 1 more tag\n" +
				"    This cannot be undone from Filo; the register as it is now is kept as a snapshot.\n"},
		{"no file, only other work", Ignore{Root: "/r", Entry: "empty", Rules: 2},
			"Ignore   empty . /r\n" +
				"\n" +
				"[!] WARNING: Your work there will be removed from Filo:\n" +
				"    2 directory rules\n" +
				"    This cannot be undone from Filo; the register as it is now is kept as a snapshot.\n"},
		{"escaped", Ignore{Root: "/r", Entry: "a\x1b[2J", Files: 2, Tagged: 2, Tags: []TagFiles{{"x\ty", 2}}},
			"Ignore   a\\x1b[2J . /r\n" +
				"\n" +
				"[!] WARNING: 2 files will be removed from Filo, with your work on them:\n" +
				"    2 with tags: x\\ty 2\n" +
				"    This cannot be undone from Filo; the register as it is now is kept as a snapshot.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.IgnoreWarning(tt.g)
			if b.String() != tt.want {
				t.Errorf("got\n%q\nwant\n%q", b.String(), tt.want)
			}
		})
	}
	for _, q := range []struct {
		g    Ignore
		want string
	}{
		{Ignore{Files: 783, Rules: 2}, "Remove 783 files and your work on them from Filo?"},
		{Ignore{Rules: 2}, "Remove 2 directory rules from Filo?"},
		{Ignore{Rules: 1, Duplicates: 3, Synced: []string{"/r/s"}},
			"Remove 1 directory rule, 3 duplicates decisions and 1 synced directory from Filo?"},
	} {
		if got := IgnoreQuestion(q.g); got != q.want {
			t.Errorf("IgnoreQuestion(%+v) = %q, want %q", q.g, got, q.want)
		}
	}
}

// TestIgnored: the outcome with the files removed, without a count when there were none, or already in the list;
// the notes only when asked for (not after the warning, which had them).
func TestIgnored(t *testing.T) {
	notes := []Overlap{{Inside, "Projects/old-vm"}, {AlsoMatch, "bin"}}
	tests := []struct {
		name  string
		g     Ignore
		notes bool
		want  string
	}{
		{"files", Ignore{Root: "/home/u/D", Entry: "Projects/old-vm", Files: 783}, true,
			"Ignored   Projects/old-vm . 783 files removed from Filo . ~/D\n"},
		{"none, notes", Ignore{Root: "/home/u/D", Entry: "Projects/old-vm/bin", Notes: notes}, true,
			"Ignored   Projects/old-vm/bin . ~/D\n" +
				"  - inside Projects/old-vm, already ignored\n" +
				"  - also matched by bin\n"},
		{"after the warning", Ignore{Root: "/r", Entry: "x/", Files: 1, Notes: notes}, false,
			"Ignored   x/ . 1 file removed from Filo . /r\n"},
		{"already", Ignore{Root: "/r", Entry: "bin", Already: true, Notes: notes}, true,
			"Already in the ignore list   bin . /r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Ignored(tt.g, tt.notes)
			if b.String() != tt.want {
				t.Errorf("got\n%q\nwant\n%q", b.String(), tt.want)
			}
		})
	}
}

// TestIgnorePreview: the dry run of an ignore with no work lost: the heading with the files that would go, without a
// count when there are none, then the notes.
func TestIgnorePreview(t *testing.T) {
	tests := []struct {
		name string
		g    Ignore
		want string
	}{
		{"files", Ignore{Root: "/home/u/D", Entry: "Projects/old-vm", Files: 783},
			"Ignore   Projects/old-vm . 783 files will be removed from Filo . ~/D\n"},
		{"none, notes", Ignore{Root: "/r", Entry: "x/bin", Notes: []Overlap{{AlsoMatch, "bin"}}},
			"Ignore   x/bin . /r\n" +
				"  - also matched by bin\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.IgnorePreview(tt.g)
			if b.String() != tt.want {
				t.Errorf("got\n%q\nwant\n%q", b.String(), tt.want)
			}
		})
	}
}

// TestIncluded: the outcome, the notes, and what comes back and what does not; or not in the list.
func TestIncluded(t *testing.T) {
	r, b := plainView()
	r.Included("/home/u/D", "Projects/old-vm", true, []Overlap{{StillBy, "Projects"}})
	want := "Included   Projects/old-vm . ~/D\n" + // still ignored, so not scanned again
		"  - still ignored by Projects\n" +
		"  - work removed by the ignore is only in the snapshot from before it (filo snapshots restore)\n"
	if b.String() != want {
		t.Errorf("got\n%q\nwant\n%q", b.String(), want)
	}
	r, b = plainView()
	r.Included("/home/u/D", "Projects/old-vm", true, nil)
	want = "Included   Projects/old-vm . ~/D\n" +
		"  - its files are scanned again from the next scan, as new files\n" +
		"  - work removed by the ignore is only in the snapshot from before it (filo snapshots restore)\n"
	if b.String() != want {
		t.Errorf("got\n%q\nwant\n%q", b.String(), want)
	}
	r, b = plainView()
	r.Included("/r", "bin", false, nil)
	if want := "Not in the ignore list   bin . /r\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}
