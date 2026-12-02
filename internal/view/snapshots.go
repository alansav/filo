package view

import (
	"strconv"
	"strings"
)

// The output of filo snapshots and filo snapshots restore (docs/design/register-snapshots.md, "Restoring"): the
// list of snapshots, numbered when the person picks one, the question that picks it, what a restore will do before
// it asks, and what it did. Times and ages come formatted: the view only lays them out.

// SnapshotKind is which kind of copy of the register a snapshot is.
type SnapshotKind int

const (
	KindSnapshot      SnapshotKind = iota // a rotated snapshot
	KindBeforeUpgrade                     // kept before a schema upgrade
	KindBeforeRestore                     // the register as it was before a restore
)

// text is the kind as listed: "snapshot", "before upgrade", "before restore".
func (k SnapshotKind) text() string {
	switch k {
	case KindBeforeUpgrade:
		return "before upgrade"
	case KindBeforeRestore:
		return "before restore"
	}
	return "snapshot"
}

// SnapshotState is what this filo can do with a snapshot's schema.
type SnapshotState int

const (
	SnapCurrent    SnapshotState = iota // the schema this filo uses
	SnapUpgrade                         // older, upgraded as part of the restore
	SnapTooOld                          // older, with no migration path: cannot be restored
	SnapNewer                           // made by a newer filo: cannot be restored
	SnapNotFilo                         // not a register, or its version cannot be read
	SnapUnreadable                      // the file could not be read at all (Problem says why)
)

// Snapshot is one snapshot as listed: its time (local, as the person types it to restore it: 2026-12-02T10:15:03),
// its age ("3 hours ago"), its kind, and its schema's state and version, with Problem when it could not be read.
// Number is its number in a list to pick from (0: not offered, since it cannot be restored).
type Snapshot struct {
	When, Age string
	Kind      SnapshotKind
	State     SnapshotState
	Version   int
	Problem   string
	Number    int
}

// schema is the snapshot's schema as listed, and why it cannot be restored ("" when it can).
func (s Snapshot) schema() (cell, attention string) {
	v := "schema " + strconv.Itoa(s.Version)
	switch s.State {
	case SnapCurrent:
		return v, ""
	case SnapUpgrade:
		return v + ", upgraded on restore", ""
	case SnapTooOld:
		return v, "too old for this filo: cannot be restored"
	case SnapNewer:
		return v, "made by a newer filo: cannot be restored"
	case SnapNotFilo:
		return "", "not a filo register: cannot be restored"
	}
	return "", "cannot be read (" + s.Problem + "): cannot be restored"
}

// Snapshots writes the snapshots of the register in dir, newest first as given, under a heading: "Snapshots   12
// snapshots · ~/.local/share/filo/filo.db.snapshots", then one row each: time, age, kind and schema, with why one
// cannot be restored at the end of its row. When any row has a Number, every row starts with its number (blank for
// one not offered), for the person to pick from. No snapshot is the heading "No snapshots" alone.
func (r *Renderer) Snapshots(dir string, list []Snapshot) {
	if len(list) == 0 {
		r.Heading("No snapshots", Where{}, r.Tilde(dir))
		return
	}
	r.Heading("Snapshots", Where{}, Plural(int64(len(list)), "snapshot", "snapshots"), r.Tilde(dir))
	numbered := false
	for _, s := range list {
		numbered = numbered || s.Number > 0
	}
	rows := make([]TableRow, len(list))
	for i, s := range list {
		cell, attention := s.schema()
		cells := []string{s.Age, s.Kind.text(), cell}
		name := s.When
		if numbered {
			n := ""
			if s.Number > 0 {
				n = strconv.Itoa(s.Number)
			}
			name, cells = n, append([]string{s.When}, cells...)
		}
		rows[i] = TableRow{Name: name, Cells: cells, Attention: attention}
	}
	r.Table(rows)
}

// AskNumber writes the question that picks one of n numbered entries, without a newline, for the answer to follow:
// "Restore which snapshot? [1-12, Enter for none] ".
func (r *Renderer) AskNumber(question string, n int) {
	r.prompt(styled(question, bold), plain(" ["+numberRange(n)+", Enter for none] "))
}

// AgainNumber says which answers AskNumber's question takes, after one it did not understand: "  answer a number
// from 1 to 12, or Enter for none".
func (r *Renderer) AgainNumber(n int) {
	text := "a number from 1 to " + strconv.Itoa(n)
	if n == 1 {
		text = "1"
	}
	r.write(spaces(2), styled("answer "+text+", or Enter for none", yellow))
}

// PickNumber reads the answer to AskNumber's question: a number from 1 to n, with spaces around it ignored; a blank
// answer is 0, none. ok is false for any other answer.
func PickNumber(answer string, n int) (number int, ok bool) {
	a := strings.TrimSpace(answer)
	if a == "" {
		return 0, true
	}
	v, err := strconv.Atoi(a)
	if err != nil || v < 1 || v > n || strconv.Itoa(v) != a {
		return 0, false
	}
	return v, true
}

// numberRange is "1-12", or "1" for one entry.
func numberRange(n int) string {
	if n == 1 {
		return "1"
	}
	return "1-" + strconv.Itoa(n)
}

// RestoreCounts are a register's numbers a restore compares.
type RestoreCounts struct {
	Roots, Files, Retained, Tags int64
}

// RestorePlan is what a prepared restore will do, for the lines before its question.
type RestorePlan struct {
	Snapshot     Snapshot
	UpgradedFrom int      // the schema the snapshot was upgraded from; 0 when it was current
	UpgradeNotes []string // what that upgrade dropped or changed
	NewDevice    bool     // the snapshot predates device identities: restored, this is a new device
	Then         RestoreCounts

	// The current register: CurrentRead when it could be read, and then Now, Deleted, Moved and Synced are known;
	// otherwise CurrentProblem says why it could not be ("" when there is none).
	CurrentRead    bool
	CurrentProblem string
	Now            RestoreCounts
	Deleted        int64 // files filo deleted since the snapshot
	Moved          int64 // files filo renamed or moved since
	Synced         int64 // decisions about files in synced directories since, which come back from their journals

	KeptAs string // where the current register will be kept, absolute; "" when there is none
}

// RestorePlan writes what a restore will do, before its question: the heading with the snapshot ("Restore
// 2026-12-02T10:15:03 · 3 hours ago · snapshot"), the upgrade it needed, the counts in the snapshot and now, what is
// not restored (files deleted, renamed or moved since), the decisions coming back from synced directories, a new
// device identity, and where the current register is kept. When the current register cannot be read (or there is
// none), one line says so in place of the counts now and what follows from them.
func (r *Renderer) RestorePlan(p RestorePlan) {
	s := p.Snapshot
	r.Heading("Restore", Where{}, s.When, s.Age, s.Kind.text())
	if p.UpgradedFrom > 0 {
		r.Count(Neutral, "upgraded from schema "+strconv.Itoa(p.UpgradedFrom))
		for _, n := range p.UpgradeNotes {
			r.write(spaces(4), plain(n))
		}
	}
	r.Blank()
	r.restoreCounts(p)
	switch {
	case p.CurrentRead:
		if p.Deleted > 0 {
			r.Count(Attention, Plural(p.Deleted, "file", "files")+" filo deleted since stay deleted: they will be "+
				"listed as missing")
		}
		if p.Moved > 0 {
			r.Count(Attention, Plural(p.Moved, "file", "files")+" filo renamed or moved since stay so: the next "+
				"scan pairs them by content")
		}
		if p.Synced > 0 {
			r.Count(Attention, Plural(p.Synced, "decision", "decisions")+" about files in synced directories "+
				"since then will come back from their journals")
		}
	case p.CurrentProblem != "":
		r.Count(Attention, "the current register cannot be read ("+p.CurrentProblem+"): nothing to compare")
	default:
		r.Count(Neutral, "there is no register now")
	}
	if p.NewDevice {
		r.Count(Attention, "this snapshot is from before devices had an identity: restored, this is a new device")
	}
	if p.KeptAs != "" {
		r.Count(Neutral, "the current register is kept as "+r.Tilde(p.KeptAs))
	}
}

// restoreCounts writes the counts in the snapshot and, when the current register was read, now: a label column,
// then a right-aligned column for each, under its header.
func (r *Renderer) restoreCounts(p RestorePlan) {
	labels := []string{"roots", "files", "with a retention", "tags"}
	cols := [][]string{{"snapshot", Count(p.Then.Roots), Count(p.Then.Files), Count(p.Then.Retained),
		Count(p.Then.Tags)}}
	if p.CurrentRead {
		cols = append(cols, []string{"now", Count(p.Now.Roots), Count(p.Now.Files), Count(p.Now.Retained),
			Count(p.Now.Tags)})
	}
	lw := 0
	for _, l := range labels {
		lw = max(lw, columns(l))
	}
	widths := make([]int, len(cols))
	for i, c := range cols {
		for _, v := range c {
			widths[i] = max(widths[i], columns(v))
		}
	}
	for row := range len(labels) + 1 {
		spans := []span{spaces(2)}
		if row == 0 {
			spans = append(spans, spaces(lw))
		} else {
			spans = append(spans, plain(labels[row-1]), spaces(lw-columns(labels[row-1])))
		}
		for i, c := range cols {
			st := ""
			if row == 0 {
				st = dim
			}
			spans = append(spans, spaces(3+widths[i]-columns(c[row])), styled(c[row], st))
		}
		r.write(spans...)
	}
}

// RestoreQuestion is the question after the plan.
const RestoreQuestion = "Restore this snapshot as the register?"

// Restored writes what a restore did: "Restored   2026-12-02T10:15:03 · 3 hours ago · snapshot", then where the
// register it replaced is kept.
func (r *Renderer) Restored(p RestorePlan) {
	s := p.Snapshot
	r.Outcome("Restored", s.When, s.Age, s.Kind.text())
	if p.KeptAs != "" {
		r.Count(Neutral, "the register before it is kept as "+r.Tilde(p.KeptAs))
	}
}
