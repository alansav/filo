package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
)

// fromThisDevice refuses the CSV at path (data) as a whole unless its rows were exported by this register's device
// (docs/design.md, Lifespan, "An export ID names its device"): export numbers are the register's own, so a CSV from
// another device would be read against this one's exports. verb is what the person does with the CSV on the device it
// came from ("update", "delete"). The other device is named when this register met it in a synced directory's
// journal; its name comes from that journal, and errorLine escapes it as every text. A CSV whose rows name no device
// is refused too, unless named is false: then it is left to the caller's other checks (a CSV that is not a combined
// one is told by its columns, "not a filo CSV", whatever its export cells hold).
func fromThisDevice(ctx context.Context, s *store.Store, path string, data []byte, verb string, named bool) error {
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	err = sheet.CheckDevice(data, me.ID)
	var foreign *sheet.ForeignError
	switch {
	case err == nil, errors.Is(err, sheet.ErrNotThisDevice) && !named:
		return nil
	case errors.As(err, &foreign):
		where := "another device (" + foreign.Device + ")"
		devs, err := s.KnownDevices(ctx)
		if err != nil {
			return err
		}
		for _, d := range devs {
			if d.Dev == foreign.Device {
				where = d.Name
			}
		}
		return fmt.Errorf("%s was exported on %s, not on this device: %s it there", path, where, verb)
	case errors.Is(err, sheet.ErrMixedDevices):
		return fmt.Errorf("%s mixes rows exported on different devices: export again", path)
	}
	return fmt.Errorf("%s is not an export of this device: export again", path)
}
