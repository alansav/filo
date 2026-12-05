package sheet

import (
	"slices"
	"strconv"
	"strings"

	"github.com/alansav/filo/internal/device"
	"github.com/alansav/filo/internal/next"
)

// An export ID names the device that exported it, then the register's own export number: export numbers are local to
// one register, so a CSV is read back only on the device it came from (docs/design/lifespan.md, "An export ID names
// its device").

// ExportCell is the export cell of a CSV exported by device as its export number export.
func ExportCell(dev string, export int64) string { return dev + "." + strconv.FormatInt(export, 10) }

// ReadExport reads an export cell: the device that exported it and its export number there, with ok false when the
// cell is not in that form (a plain number, a device ID that is not one, a number below 1).
func ReadExport(cell string) (dev string, export int64, ok bool) {
	dev, num, found := strings.Cut(cell, ".")
	if !found || !device.ValidID(dev) {
		return "", 0, false
	}
	export, err := strconv.ParseInt(num, 10, 64)
	if err != nil || export < 1 {
		return "", 0, false
	}
	return dev, export, true
}

// ForeignError is a CSV exported on another device: Device is its ID.
type ForeignError struct{ Device string }

func (e *ForeignError) Error() string {
	return "it was exported on another device (" + e.Device + "), not on this device"
}

var (
	// ErrMixedDevices is a CSV whose rows name exports of more than one device.
	ErrMixedDevices = next.New("it mixes rows exported on different devices", next.ExportAgain, "")
	// ErrNotThisDevice is a CSV with rows of which none names a device: exported before export IDs named one, or its
	// export column overwritten.
	ErrNotThisDevice = next.New("it is not an export of this device", next.ExportAgain, "")
)

// CheckDevice refuses data, a CSV with id and export columns, when its rows were not all exported by device this:
// a *ForeignError, ErrMixedDevices or ErrNotThisDevice. Every row whose export cell is in the form ExportCell writes
// counts; a row in another form is left to the row's own checks, unless no row is in that form. A CSV without those
// columns, or without rows, is left to the caller's other checks (nil). A broken quote ends the rows read: the rows
// before it still say whose CSV it is.
func CheckDevice(data []byte, this string) error {
	sh, _ := Open(data, "id", "export")
	if sh == nil {
		return nil
	}
	var devs []string
	rows := 0
	_ = sh.Each(func(row Row) {
		rows++
		if dev, _, ok := ReadExport(row.Get("export")); ok && !slices.Contains(devs, dev) {
			devs = append(devs, dev)
		}
	})
	switch {
	case rows == 0:
		return nil
	case len(devs) == 0:
		return ErrNotThisDevice
	case len(devs) > 1:
		return ErrMixedDevices
	case devs[0] != this:
		return &ForeignError{Device: devs[0]}
	}
	return nil
}
