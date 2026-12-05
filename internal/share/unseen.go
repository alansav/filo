package share

import (
	"context"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/store"
)

// NotSeenAfter is how long a trusted device may go unseen in its synced directories before every command warns about
// it, and how long a "no" to retiring it lasts (docs/design/sharing.md, Timing).
const NotSeenAfter = 30 * 24 * time.Hour

// Unseen is a trusted device not seen in its synced directories for NotSeenAfter.
type Unseen struct {
	Device store.KnownDevice
	Seen   time.Time // its latest sign of life, in any synced directory
}

// NotSeen returns each trusted device (not this one, not retired) not seen for NotSeenAfter in any synced directory of
// rep, unless the question of retiring it was put off (PutOff) until after now. A device with no known time at all is
// never one.
func NotSeen(ctx context.Context, s *store.Store, rep Report, now time.Time) ([]Unseen, error) {
	if len(rep.Dirs) == 0 {
		return nil, nil
	}
	me, err := s.Device(ctx)
	if err != nil {
		return nil, err
	}
	last := map[string]time.Time{} // each device's latest sign of life, in any synced directory
	for _, dr := range rep.Dirs {
		for _, j := range dr.Journals {
			if j.Dev == me.ID || j.RetiredSeq > 0 {
				continue
			}
			if t, ok := LastSign(dr, j); ok && t.After(last[j.Dev]) {
				last[j.Dev] = t
			}
		}
	}
	devs, err := s.KnownDevices(ctx)
	if err != nil {
		return nil, err
	}
	var out []Unseen
	for _, kd := range devs {
		seen, ok := last[kd.Dev]
		if !ok || !kd.Trusted() || kd.Retired() || now.Sub(seen) < NotSeenAfter {
			continue
		}
		if until, err := time.Parse(time.RFC3339, kd.SnoozedUntil); err == nil && now.Before(until) {
			continue
		}
		out = append(out, Unseen{Device: kd, Seen: seen})
	}
	return out, nil
}

// LastSign is the latest sign of life of journal j's device in synced directory dr: its status file's time, or else
// its last line's; false when neither can be read.
func LastSign(dr DirReport, j store.JournalState) (time.Time, bool) {
	if st, ok := dr.Status[j.Dev]; ok {
		if t, err := time.Parse(time.RFC3339, st.Seen); err == nil {
			return t, true
		}
	}
	if l, err := journal.Parse(j.Last); err == nil {
		if t, err := time.Parse(time.RFC3339, l.Time); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// RetireEverywhere retires device kd in every synced directory where it has a journal and is not retired yet: a device
// gone is retired everywhere at once.
func RetireEverywhere(ctx context.Context, s *store.Store, kd store.KnownDevice, now time.Time) error {
	in, err := Where(ctx, s, kd.Dev)
	if err != nil {
		return err
	}
	for _, sd := range in {
		d, err := DeviceIn(ctx, s, kd, sd)
		if err != nil {
			return err
		}
		if d.Retired() {
			continue
		}
		if err := Retire(ctx, s, d, sd, now); err != nil {
			return err
		}
	}
	return nil
}

// PutOff puts off the question of retiring kd for NotSeenAfter on this device: NotSeen leaves it out until then.
func PutOff(ctx context.Context, s *store.Store, kd store.KnownDevice, now time.Time) error {
	kd.SnoozedUntil = now.Add(NotSeenAfter).UTC().Format(time.RFC3339)
	_, err := s.ApplySynced(ctx, store.SyncedChange{Devices: []store.KnownDevice{kd}})
	return err
}
