package share

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alansav/filo/internal/device"
	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
)

// ErrNoDevice is a device name or ID that names no device met in a journal; ErrAmbiguous one that names several.
var (
	ErrNoDevice  = errors.New("no device of that name or ID")
	ErrAmbiguous = errors.New("more than one device has that name or an ID starting so")
)

// FingerprintOf is the fingerprint of a public key as the register keeps it (base64).
func FingerprintOf(key string) (string, error) {
	pub, err := device.DecodePublic(key)
	if err != nil {
		return "", err
	}
	return device.Fingerprint(pub), nil
}

// FindDevice finds a known device by its name (any case) or the start of its ID.
func FindDevice(ctx context.Context, s *store.Store, arg string) (store.KnownDevice, error) {
	list, err := s.KnownDevices(ctx)
	if err != nil {
		return store.KnownDevice{}, err
	}
	var hits []store.KnownDevice
	for _, d := range list {
		if strings.EqualFold(d.Name, arg) {
			hits = append(hits, d)
		}
	}
	if len(hits) == 0 && len(arg) >= 4 {
		for _, d := range list {
			if strings.HasPrefix(d.Dev, strings.ToLower(arg)) {
				hits = append(hits, d)
			}
		}
	}
	switch len(hits) {
	case 0:
		return store.KnownDevice{}, next.Wrap(fmt.Errorf("%s: %w", arg, ErrNoDevice), next.ListJournals, "")
	case 1:
		return hits[0], nil
	}
	return store.KnownDevice{}, next.Wrap(fmt.Errorf("%s: %w: give more of its ID", arg, ErrAmbiguous), next.ListJournals, "")
}

// Where returns the joined synced directories where device dev has a journal (as the register knows it, or on the
// disk now).
func Where(ctx context.Context, s *store.Store, dev string) ([]store.SyncedDir, error) {
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.SyncedDir
	for _, sd := range dirs {
		if sd.State != store.SyncedJoined {
			continue
		}
		if hasJournal(ctx, s, sd, dev) {
			out = append(out, sd)
		}
	}
	return out, nil
}

func hasJournal(ctx context.Context, s *store.Store, sd store.SyncedDir, dev string) bool {
	if js, err := s.Journals(ctx, sd.ID); err == nil {
		for _, j := range js {
			if j.Dev == dev && j.Seq > 0 { // a row with no line read is only its standing (vouched for here)
				return true
			}
		}
	}
	d, err := journal.Open(sd.Abs())
	if err != nil {
		return false
	}
	defer d.Close()
	ok, _ := d.Exists(journal.JournalName(dev))
	return ok
}

// DeviceIn is device kd (from FindDevice) with its standing in synced directory sd's journal.
func DeviceIn(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir) (store.KnownDevice, error) {
	devs, err := knownDevicesIn(ctx, s, sd.ID)
	if err != nil {
		return store.KnownDevice{}, err
	}
	if d, ok := devs[kd.Dev]; ok {
		return d, nil
	}
	return kd, nil
}

// Trust trusts device kd (met in a journal, with its standing in sd's journal from KnownDevicesIn) in synced
// directory sd only, and vouches for it there with a trust line in this device's journal, so the person's other
// devices trust it there too (docs/design/sharing.md, "Trust, per journal"). A device
// untrusted there is trusted again.
func Trust(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir, now time.Time) error {
	if kd.Trusted() {
		return fmt.Errorf("%s is trusted in %s already", kd.Name, sd.Abs())
	}
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	kd.TrustedUTC, kd.VouchedBy, kd.UntrustedUTC, kd.UntrustedBy, kd.UntrustedSeq = timeText(now), "", "", "", 0
	if _, err := s.ApplySynced(ctx, store.SyncedChange{SyncedID: sd.ID, Devices: []store.KnownDevice{kd}}); err != nil {
		return err
	}
	return AppendOwn(ctx, s, me, sd, KindTrust, TrustBody{Device: kd.Dev, Key: kd.Key, Name: kd.Name}, now)
}

// Untrust records that device kd is not trusted in synced directory sd, on purpose: its lines read so far stay, the
// later ones are refused, and it is no longer reported as waiting for a decision. An untrust line in this device's
// journal there carries it to the person's other devices. A device trusted there only through kd's vouch is no
// longer trusted either (it waits for a decision again); Untrust returns them.
func Untrust(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir,
	now time.Time) ([]store.KnownDevice, error) {
	me, err := s.Device(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case kd.Dev == me.ID:
		return nil, errors.New("this device cannot untrust itself")
	case kd.Retired():
		return nil, fmt.Errorf("%s is retired in %s: its later lines are refused already", kd.Name, sd.Abs())
	case kd.Untrusted() && kd.UntrustedBy == me.ID:
		// Untrusted here already: write the line again, for a run that recorded it but could not write it (an extra
		// untrust line is read as the first one).
		if err := AppendOwn(ctx, s, me, sd, KindUntrust, UntrustBody{Device: kd.Dev, Last: kd.UntrustedSeq}, now); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrLineNotWritten, err)
		}
		return nil, nil
	case kd.Untrusted():
		return nil, fmt.Errorf("%s is untrusted in %s already", kd.Name, sd.Abs())
	}
	js, err := s.Journals(ctx, sd.ID)
	if err != nil {
		return nil, err
	}
	last := int64(0)
	for _, j := range js {
		if j.Dev == kd.Dev {
			last = j.Seq
		}
	}
	devs, err := knownDevicesIn(ctx, s, sd.ID)
	if err != nil {
		return nil, err
	}
	kd.UntrustedUTC, kd.UntrustedBy, kd.UntrustedSeq = timeText(now), me.ID, last
	devs[kd.Dev] = kd
	lost := unvouch(devs, kd.Dev)
	ch := store.SyncedChange{SyncedID: sd.ID, Devices: append([]store.KnownDevice{kd}, lost...)}
	if _, err := s.ApplySynced(ctx, ch); err != nil {
		return nil, err
	}
	if err := AppendOwn(ctx, s, me, sd, KindUntrust, UntrustBody{Device: kd.Dev, Last: last}, now); err != nil {
		return lost, fmt.Errorf("%w: %w", ErrLineNotWritten, err)
	}
	return lost, nil
}

// ErrLineNotWritten is a change recorded in the register whose line could not be written to this device's journal:
// the other devices do not follow it until it is; doing it again writes the line.
var ErrLineNotWritten = errors.New("recorded here, but its line was not written to this device's journal")

// unvouch takes the trust away, in devs, from every device trusted only through dev's vouch, and from those trusted
// only through theirs, and returns them.
func unvouch(devs map[string]store.KnownDevice, dev string) []store.KnownDevice {
	var lost []store.KnownDevice
	for gone := []string{dev}; len(gone) > 0; {
		by := gone[0]
		gone = gone[1:]
		for id, d := range devs {
			if d.VouchedBy == by && d.Trusted() {
				d.TrustedUTC, d.VouchedBy = "", ""
				devs[id] = d
				lost = append(lost, d)
				gone = append(gone, id)
			}
		}
	}
	return lost
}

// Retire retires device kd (not this device) in synced directory sd, with a retire line in this device's journal
// there naming the last of kd's lines read there: those count, anything kd writes after is refused, here and on
// every device that reads the line.
func Retire(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir, now time.Time) error {
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	switch {
	case kd.Dev == me.ID:
		return errors.New("this device cannot retire itself: retire it from another device")
	case kd.Retired():
		return fmt.Errorf("%s is retired in %s already", kd.Name, sd.Abs())
	}
	kd.RetiredUTC, kd.RetiredBy = timeText(now), me.ID
	js, err := s.Journals(ctx, sd.ID)
	if err != nil {
		return err
	}
	var st store.JournalState
	for _, j := range js {
		if j.Dev == kd.Dev {
			st = j
		}
	}
	last := max(st.Seq, 1)
	if _, err := s.ApplySynced(ctx, store.SyncedChange{SyncedID: sd.ID, Devices: []store.KnownDevice{kd},
		Journals: []store.JournalUpdate{{Dev: kd.Dev, Seq: st.Seq, Offset: st.Offset, Problem: st.Problem,
			RetiredSeq: last}}}); err != nil {
		return err
	}
	return AppendOwn(ctx, s, me, sd, KindRetire, RetireBody{Device: kd.Dev, Last: last}, now)
}

// Rename writes a name line in this device's journal in every joined synced directory, after the register renamed
// it, so the other devices show the new name.
func Rename(ctx context.Context, s *store.Store, now time.Time) error {
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, sd := range dirs {
		if sd.State != store.SyncedJoined || !dirExists(sd.Abs()) {
			continue // not reachable now: Import reports it; the name follows in the next line written there
		}
		err := AppendOwn(ctx, s, me, sd, KindName, NameBody{Name: me.Name}, now)
		if err != nil && !errors.Is(err, ErrRetiredHere) {
			errs = append(errs, err)
		}
	}
	known, err := knownDevices(ctx, s)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	if _, err := s.ApplySynced(ctx, store.SyncedChange{Devices: []store.KnownDevice{selfFrom(known, me, now)}}); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
