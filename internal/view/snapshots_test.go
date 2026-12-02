package view

import "testing"

var testSnapshots = []Snapshot{
	{When: "2026-12-02T10:15:03", Age: "within the hour", Kind: KindBeforeRestore, Version: 24},
	{When: "2026-12-02T09:00:00", Age: "2 hours ago", Version: 24},
	{When: "2026-11-01T08:00:00", Age: "31 days ago", Kind: KindBeforeUpgrade, State: SnapUpgrade, Version: 20},
	{When: "2026-10-01T08:00:00", Age: "62 days ago", State: SnapTooOld, Version: 3},
	{When: "2026-12-02T11:00:00", Age: "within the hour", State: SnapNewer, Version: 25},
	{When: "2026-09-01T08:00:00", Age: "92 days ago", State: SnapNotFilo},
	{When: "2026-08-01T08:00:00", Age: "123 days ago", State: SnapUnreadable, Problem: "permission\x1b[2J denied"},
}

// TestSnapshots: the heading with the count and the directory, then a row each with time, age, kind and schema, and
// why one cannot be restored at its end; numbered rows when picking, with no number for those that cannot be
// restored; no snapshot is the heading alone; problems escaped.
func TestSnapshots(t *testing.T) {
	numbered := append([]Snapshot(nil), testSnapshots[:4]...)
	numbered[0].Number, numbered[1].Number, numbered[2].Number = 1, 2, 3
	tests := []struct {
		name string
		list []Snapshot
		want string
	}{
		{"none", nil, "No snapshots   ~/.local/share/filo/filo.db.snapshots\n"},
		{"listed", testSnapshots,
			"Snapshots   7 snapshots . ~/.local/share/filo/filo.db.snapshots\n" +
				"  2026-12-02T10:15:03   within the hour   before restore   schema 24\n" +
				"  2026-12-02T09:00:00   2 hours ago       snapshot         schema 24\n" +
				"  2026-11-01T08:00:00   31 days ago       before upgrade   schema 20, upgraded on restore\n" +
				"  2026-10-01T08:00:00   62 days ago       snapshot         schema 3                         " +
				"[!] too old for this filo: cannot be restored\n" +
				"  2026-12-02T11:00:00   within the hour   snapshot         schema 25                        " +
				"[!] made by a newer filo: cannot be restored\n" +
				"  2026-09-01T08:00:00   92 days ago       snapshot                                          " +
				"[!] not a filo register: cannot be restored\n" +
				"  2026-08-01T08:00:00   123 days ago      snapshot                                          " +
				"[!] cannot be read (permission\\x1b[2J denied): cannot be restored\n"},
		{"numbered", numbered,
			"Snapshots   4 snapshots . ~/.local/share/filo/filo.db.snapshots\n" +
				"  1   2026-12-02T10:15:03   within the hour   before restore   schema 24\n" +
				"  2   2026-12-02T09:00:00   2 hours ago       snapshot         schema 24\n" +
				"  3   2026-11-01T08:00:00   31 days ago       before upgrade   schema 20, upgraded on restore\n" +
				"      2026-10-01T08:00:00   62 days ago       snapshot         schema 3                         " +
				"[!] too old for this filo: cannot be restored\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Snapshots("/home/u/.local/share/filo/filo.db.snapshots", tt.list)
			if b.String() != tt.want {
				t.Errorf("got\n%q\nwant\n%q", b.String(), tt.want)
			}
		})
	}
}

// TestPickNumber: the question shows the range, a blank answer is none, a number in the range is taken, anything
// else is not understood and the reminder says what is.
func TestPickNumber(t *testing.T) {
	for _, tt := range []struct {
		answer string
		n      int
		want   int
		ok     bool
	}{
		{"", 3, 0, true}, {"  ", 3, 0, true}, {"1", 3, 1, true}, {" 3\n", 3, 3, true},
		{"0", 3, 0, false}, {"4", 3, 0, false}, {"-1", 3, 0, false}, {"+2", 3, 0, false}, {"02", 3, 0, false},
		{"y", 3, 0, false}, {"1 2", 3, 0, false},
	} {
		got, ok := PickNumber(tt.answer, tt.n)
		if got != tt.want || ok != tt.ok {
			t.Errorf("PickNumber(%q, %d) = %d, %v; want %d, %v", tt.answer, tt.n, got, ok, tt.want, tt.ok)
		}
	}
	for _, tt := range []struct {
		n        int
		ask, own string
	}{
		{12, "Restore which snapshot? [1-12, Enter for none] ", "  answer a number from 1 to 12, or Enter for none\n"},
		{1, "Restore which snapshot? [1, Enter for none] ", "  answer 1, or Enter for none\n"},
	} {
		r, b := plainView()
		r.AskNumber("Restore which snapshot?", tt.n)
		if b.String() != tt.ask {
			t.Errorf("AskNumber(%d) = %q, want %q", tt.n, b.String(), tt.ask)
		}
		b.Reset()
		r.AgainNumber(tt.n)
		if b.String() != tt.own {
			t.Errorf("AgainNumber(%d) = %q, want %q", tt.n, b.String(), tt.own)
		}
	}
}

// TestRestorePlan: the heading, the upgrade and its notes, the counts in the snapshot and now, a line for each of
// what is not restored and what comes back only when not zero, the new device, and where the current register is
// kept; with the current register unreadable or missing, one line in place of the counts now and what follows.
func TestRestorePlan(t *testing.T) {
	snap := Snapshot{When: "2026-11-01T08:00:00", Age: "31 days ago", Kind: KindBeforeUpgrade, State: SnapUpgrade,
		Version: 13}
	then := RestoreCounts{Roots: 2, Files: 52310, Retained: 40000, Tags: 120}
	now := RestoreCounts{Roots: 3, Files: 1052400, Retained: 41000, Tags: 9}
	kept := "/home/u/.local/share/filo/filo.db.snapshots/filo-before-restore-2026-12-02T101503Z.db"
	tests := []struct {
		name string
		p    RestorePlan
		want string
	}{
		{"everything", RestorePlan{Snapshot: snap, UpgradedFrom: 13, UpgradeNotes: []string{"a note\x1b[2J"},
			NewDevice: true, Then: then, CurrentRead: true, Now: now, Deleted: 3, Moved: 1, Synced: 12, KeptAs: kept},
			"Restore   2026-11-01T08:00:00 . 31 days ago . before upgrade\n" +
				"  - upgraded from schema 13\n" +
				"    a note\\x1b[2J\n" +
				"\n" +
				"                     snapshot         now\n" +
				"  roots                     2           3\n" +
				"  files                52,310   1,052,400\n" +
				"  with a retention     40,000      41,000\n" +
				"  tags                    120           9\n" +
				"  [!] 3 files filo deleted since stay deleted: they will be listed as missing\n" +
				"  [!] 1 file filo renamed or moved since stay so: the next scan pairs them by content\n" +
				"  [!] 12 decisions about files in synced directories since then will come back from their journals\n" +
				"  [!] this snapshot is from before devices had an identity: restored, this is a new device\n" +
				"  - the current register is kept as " +
				"~/.local/share/filo/filo.db.snapshots/filo-before-restore-2026-12-02T101503Z.db\n"},
		{"nothing lost", RestorePlan{Snapshot: Snapshot{When: "2026-12-02T09:00:00", Age: "2 hours ago"},
			Then: then, CurrentRead: true, Now: then, KeptAs: kept},
			"Restore   2026-12-02T09:00:00 . 2 hours ago . snapshot\n" +
				"\n" +
				"                     snapshot      now\n" +
				"  roots                     2        2\n" +
				"  files                52,310   52,310\n" +
				"  with a retention     40,000   40,000\n" +
				"  tags                    120      120\n" +
				"  - the current register is kept as " +
				"~/.local/share/filo/filo.db.snapshots/filo-before-restore-2026-12-02T101503Z.db\n"},
		{"unreadable", RestorePlan{Snapshot: Snapshot{When: "2026-12-02T09:00:00", Age: "2 hours ago"},
			Then: then, CurrentProblem: "made by a newer filo (schema 25)", Deleted: 9, KeptAs: kept},
			"Restore   2026-12-02T09:00:00 . 2 hours ago . snapshot\n" +
				"\n" +
				"                     snapshot\n" +
				"  roots                     2\n" +
				"  files                52,310\n" +
				"  with a retention     40,000\n" +
				"  tags                    120\n" +
				"  [!] the current register cannot be read (made by a newer filo (schema 25)): nothing to compare\n" +
				"  - the current register is kept as " +
				"~/.local/share/filo/filo.db.snapshots/filo-before-restore-2026-12-02T101503Z.db\n"},
		{"no register", RestorePlan{Snapshot: Snapshot{When: "2026-12-02T09:00:00", Age: "2 hours ago"},
			Then: RestoreCounts{}},
			"Restore   2026-12-02T09:00:00 . 2 hours ago . snapshot\n" +
				"\n" +
				"                     snapshot\n" +
				"  roots                     0\n" +
				"  files                     0\n" +
				"  with a retention          0\n" +
				"  tags                      0\n" +
				"  - there is no register now\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.RestorePlan(tt.p)
			if b.String() != tt.want {
				t.Errorf("got\n%s\nwant\n%s", b.String(), tt.want)
			}
		})
	}
}

// TestRestored: the outcome with the snapshot, then where the register it replaced is kept, when there was one.
func TestRestored(t *testing.T) {
	snap := Snapshot{When: "2026-12-02T09:00:00", Age: "2 hours ago"}
	for _, tt := range []struct {
		kept, want string
	}{
		{"/home/u/s/filo-before-restore-2026-12-02T101503Z.db", "Restored   2026-12-02T09:00:00 . 2 hours ago . " +
			"snapshot\n  - the register before it is kept as ~/s/filo-before-restore-2026-12-02T101503Z.db\n"},
		{"", "Restored   2026-12-02T09:00:00 . 2 hours ago . snapshot\n"},
	} {
		r, b := plainView()
		r.Restored(RestorePlan{Snapshot: snap, KeptAs: tt.kept})
		if b.String() != tt.want {
			t.Errorf("got %q, want %q", b.String(), tt.want)
		}
	}
}

// TestRestoreCountsInColour: the headers are dimmed, the numbers plain, in colour.
func TestRestoreCountsInColour(t *testing.T) {
	r, b := termView(80, true)
	r.restoreCounts(RestorePlan{Then: RestoreCounts{Roots: 1}})
	want := "  " + "                " + "   " + dim + "snapshot" + reset + "\n"
	if got := b.String(); len(got) < len(want) || got[:len(want)] != want {
		t.Errorf("got %q, want it to start with %q", got, want)
	}
}
