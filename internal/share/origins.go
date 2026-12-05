package share

import (
	"context"
	"time"

	"github.com/alansav/filo/internal/store"
)

// RetentionFrom is another device's decision of a candidate's retention: its name, and when (the line's time).
type RetentionFrom struct {
	Dev     string // the device's ID; "" when the retention is this device's own, or no device decided it
	Device  string // its name, as this register knows it
	Decided string
}

// Unknown is a trusted device sharing a synced directory some candidates are in, whose decisions since it was last
// seen there are not known here.
type Unknown struct {
	Device string // its name
	Dir    store.SyncedDir
	Seen   time.Time
	Known  bool // Seen is known; false: never seen there
}

// Origins says, for filo dispose's list, where each candidate's retention came from (aligned with cands), and which
// other trusted devices share the synced directories the candidates are in. It uses the report of the import already
// made: importing again could apply a decision the candidates, chosen already, do not reflect.
func Origins(ctx context.Context, s *store.Store, rep Report, cands []store.Candidate) ([]RetentionFrom, []Unknown,
	error) {
	from := make([]RetentionFrom, len(cands))
	if len(rep.Dirs) == 0 {
		return from, nil, nil
	}
	me, err := s.Device(ctx)
	if err != nil {
		return nil, nil, err
	}
	devs, err := s.KnownDevices(ctx)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	for _, d := range devs {
		names[d.Dev] = d.Name
	}
	inDir := map[int64]bool{}
	for i, c := range cands {
		ds, err := s.FileDecisions(ctx, c.FileID)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range ds {
			if d.Key == "retention" && d.Dev != me.ID {
				from[i] = RetentionFrom{Dev: d.Dev, Device: names[d.Dev], Decided: d.Decided}
			}
		}
		for _, dr := range rep.Dirs {
			if dr.Dir.Contains(c.RootID, c.Path) {
				inDir[dr.Dir.ID] = true
			}
		}
	}
	var unknown []Unknown
	for _, dr := range rep.Dirs {
		if !inDir[dr.Dir.ID] {
			continue
		}
		in, err := s.KnownDevicesIn(ctx, dr.Dir.ID) // trusted in this synced directory's journal
		if err != nil {
			return nil, nil, err
		}
		trusted := map[string]bool{}
		for _, d := range in {
			trusted[d.Dev] = d.Trusted() && !d.Retired()
		}
		for _, j := range dr.Journals {
			if j.Dev == me.ID || j.RetiredSeq > 0 || !trusted[j.Dev] {
				continue
			}
			u := Unknown{Device: names[j.Dev], Dir: dr.Dir}
			u.Seen, u.Known = LastSign(dr, j)
			unknown = append(unknown, u)
		}
	}
	return from, unknown, nil
}
