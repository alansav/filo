package share

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
)

// Scanned is what AfterScan needs of one scan: its root's path, the directory it covered ("" for the whole root),
// and the directories it found holding .filo.
type Scanned struct {
	Root, Scope string
	FiloDirs    []string
}

// AfterScan notes the marks the scans found, then reads every joined synced directory's journals. A root no longer
// in the register is passed over; a mark that could not be noted is in noteErrs, and the rest goes on: a problem
// here never fails a scan.
func AfterScan(ctx context.Context, s *store.Store, scans []Scanned, now time.Time) (rep Report, noteErrs []error,
	err error) {
	for _, sc := range scans {
		root, err := s.RootAt(ctx, sc.Root)
		if err != nil {
			continue
		}
		if err := NoteMarks(ctx, s, root, sc.Scope, sc.FiloDirs, now); err != nil {
			noteErrs = append(noteErrs, err)
		}
	}
	rep, err = Import(ctx, s, now)
	return rep, noteErrs, err
}

// Strange counts the devices not trusted whose journals are in the synced directories.
func (r Report) Strange() int {
	n := 0
	for _, d := range r.Dirs {
		n += len(d.Strange)
	}
	return n
}

// Conflicts counts the decisions in conflict in the synced directories.
func (r Report) Conflicts() int {
	n := 0
	for _, d := range r.Dirs {
		n += d.Conflicts
	}
	return n
}

// Ahead is the synced directories where this device's journal holds lines its register does not.
func (r Report) Ahead() []store.SyncedDir {
	var out []store.SyncedDir
	for _, d := range r.Dirs {
		if d.Ahead {
			out = append(out, d.Dir)
		}
	}
	return out
}

// TakenIn is what TakeOwnRestored did in one synced directory: how many of this device's lines it took in, with the
// problems of the lines, or why it could not (a fork: two machines write as this device).
type TakenIn struct {
	Dir      store.SyncedDir
	Lines    int
	Problems []next.Reason
	Err      error
}

// takeOwn is TakeOwn, a variable so a test can make it fail (SetTakeOwnForTest).
var takeOwn = TakeOwn

// SetTakeOwnForTest makes TakeOwnRestored take lines in through f until the returned function is called. Only for
// tests of other packages.
func SetTakeOwnForTest(f func(context.Context, *store.Store, store.SyncedDir, time.Time) (int, []next.Reason, error)) func() {
	old := takeOwn
	takeOwn = f
	return func() { takeOwn = old }
}

// TakeOwnRestored takes this device's own newer journal lines in without asking in each synced directory of rep
// whose restored mark the register carries (put back by filo snapshots restore; docs/design/sharing.md, Identity
// cases), and clears a directory's mark once this run has read it: only the first sync that reads it after a restore
// is spared the question of whether the register was restored or copied. A directory not read (not found, not
// mounted) keeps its mark; a mark of a directory no longer joined is cleared. A directory where the lines cannot be
// taken in is returned with its Err, and left as it is. rep is as it was before: read the journals again when any
// lines were taken in.
func TakeOwnRestored(ctx context.Context, s *store.Store, rep Report, now time.Time) ([]TakenIn, error) {
	marked, err := s.Restored(ctx)
	if err != nil || len(marked) == 0 {
		return nil, err
	}
	var out []TakenIn
	joined := map[string]bool{}
	for _, dr := range rep.Dirs {
		id := dr.Dir.SyncID
		joined[id] = true
		if !marked[id] || !dr.Read {
			continue
		}
		if dr.Ahead {
			n, problems, err := takeOwn(ctx, s, dr.Dir, now)
			out = append(out, TakenIn{Dir: dr.Dir, Lines: n, Problems: problems, Err: err})
		}
		if err := s.ClearRestored(ctx, id); err != nil {
			return out, err
		}
	}
	for id := range marked {
		if !joined[id] {
			if err := s.ClearRestored(ctx, id); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// SeveralDirsError is a device with a journal in more than one synced directory, where one must be named.
type SeveralDirsError struct {
	Device string
	N      int
}

func (e SeveralDirsError) Error() string {
	return fmt.Sprintf("%s has a journal in %d synced directories: say which (trust is per synced directory)",
		e.Device, e.N)
}

// DeviceDir is the synced directory a trust, untrust or retire of kd acts in: the one at abs when given (a synced
// directory this device joined), or else the one synced directory where kd has a journal (SeveralDirsError when it
// has more).
func DeviceDir(ctx context.Context, s *store.Store, kd store.KnownDevice, abs string) (store.SyncedDir, error) {
	if abs != "" {
		dirs, err := s.SyncedDirs(ctx)
		if err != nil {
			return store.SyncedDir{}, err
		}
		for _, d := range dirs {
			if d.Abs() == abs && d.State == store.SyncedJoined {
				return d, nil
			}
		}
		return store.SyncedDir{}, next.Wrap(fmt.Errorf("%s is not a synced directory this device joined", abs),
			next.ListJournals, "")
	}
	in, err := Where(ctx, s, kd.Dev)
	if err != nil {
		return store.SyncedDir{}, err
	}
	switch len(in) {
	case 0:
		return store.SyncedDir{}, fmt.Errorf("%s has no journal in a synced directory this device joined", kd.Name)
	case 1:
		return in[0], nil
	}
	return store.SyncedDir{}, SeveralDirsError{Device: kd.Name, N: len(in)}
}

// JournalOrder is the order a synced directory's devices are listed in (docs/design/sharing.md, "Commands"): this
// device (me) first, then the others by name, by ID where names are the same. It sorts a copy.
func JournalOrder(js []store.JournalState, me string, byDev map[string]store.KnownDevice) []store.JournalState {
	out := slices.Clone(js)
	slices.SortFunc(out, func(a, b store.JournalState) int {
		switch {
		case a.Dev == b.Dev:
			return 0
		case a.Dev == me:
			return -1
		case b.Dev == me:
			return 1
		}
		if c := strings.Compare(byDev[a.Dev].Name, byDev[b.Dev].Name); c != 0 {
			return c
		}
		return strings.Compare(a.Dev, b.Dev)
	})
	return out
}
