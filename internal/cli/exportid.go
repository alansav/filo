package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/duplicates"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
)

// csvDevice checks whose export the CSV at path (data) is (docs/design.md, Lifespan, "An export ID names its
// device"): export numbers are the register's own, so a CSV from another device would be read against this one's
// exports. It is run before the CSV is parsed, so the person is told first. refused is the CSV refused as a whole:
// exported on another device (named when this register met it in a synced directory's journal, then its ID; the
// name comes from that journal, and errorLine escapes it as every text), with what to do there by the kind of CSV, or mixing
// devices. noDevice is a CSV with rows of which none names a device, which the caller refuses with notThisDevice
// once it knows the CSV is one of filo's exports (otherwise its columns say what it is not).
func csvDevice(ctx context.Context, s *store.Store, path string, data []byte) (refused error, noDevice bool,
	err error) {
	me, err := s.Device(ctx)
	if err != nil {
		return nil, false, err
	}
	check := sheet.CheckDevice(data, me.ID)
	var foreign *sheet.ForeignError
	switch {
	case errors.As(check, &foreign):
		where := "another device (" + foreign.Device + ")"
		devs, err := s.KnownDevices(ctx)
		if err != nil {
			return nil, false, err
		}
		for _, d := range devs {
			if d.Dev == foreign.Device { // the ID too: two devices may share a name, and a journal makes it up
				where = d.Name + " (" + d.Dev + ")"
			}
		}
		verb := "update"
		if duplicates.IsDuplicatesCSV(data) {
			verb = "duplicates apply"
		}
		return fmt.Errorf("%s was exported on %s, not on this device: filo %s it there", path, where, verb), false, nil
	case errors.Is(check, sheet.ErrMixedDevices):
		return fmt.Errorf("%s mixes rows exported on different devices: export again", path), false, nil
	}
	return nil, errors.Is(check, sheet.ErrNotThisDevice), nil
}

// notThisDevice refuses one of filo's CSVs whose rows name no device: exported before export IDs named one, or its
// export column overwritten.
func notThisDevice(path string) error {
	return fmt.Errorf("%s is not an export of this device: export again", path)
}
