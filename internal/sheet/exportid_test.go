package sheet

import (
	"errors"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/device"
)

// Two device IDs in the form device.NewID makes.
var (
	devA = strings.Repeat("a", device.IDLen)
	devB = strings.Repeat("b", device.IDLen-1) + "a"
)

func TestTestDevicesAreValid(t *testing.T) {
	if !device.ValidID(devA) || !device.ValidID(devB) {
		t.Fatal("the test device IDs are not valid")
	}
}

func TestExportCell(t *testing.T) {
	cell := ExportCell(devA, 18)
	if cell != devA+".18" {
		t.Fatalf("ExportCell = %q", cell)
	}
	if dev, ex, ok := ReadExport(cell); !ok || dev != devA || ex != 18 {
		t.Errorf("ReadExport(%q) = %q, %d, %v", cell, dev, ex, ok)
	}
	if Cell(cell) != cell {
		t.Errorf("an export cell is escaped as a formula: %q", Cell(cell))
	}
}

func TestReadExport(t *testing.T) {
	for _, cell := range []string{
		"", "18", ".18", devA, devA + ".", devA + ".0", devA + ".-1", devA + ".x", devA + ".1.2",
		strings.ToUpper(devA) + ".1", devA[1:] + ".1", devA + "a.1", devA + ". 1",
		"z" + devA[1:len(devA)-1] + "b.1", // the last character carries bits past the 16 bytes
	} {
		if dev, ex, ok := ReadExport(cell); ok {
			t.Errorf("ReadExport(%q) = %q, %d, true; want refused", cell, dev, ex)
		}
	}
}

func TestCheckDevice(t *testing.T) {
	head := "id,export,tags\n"
	tests := []struct {
		name, csv string
		want      error // a *ForeignError is compared by its device
	}{
		{"this device", head + "1,A.2,x\n2,A.3,\n", nil},
		{"this device, a row of the person's own", head + "1,A.2,x\n2,18,\n3,,\n", nil},
		{"another device", head + "1,B.2,x\n2,B.2,\n", &ForeignError{Device: devB}},
		{"another device and a plain number", head + "1,18,x\n2,B.2,\n", &ForeignError{Device: devB}},
		{"two devices", head + "1,A.2,x\n2,B.2,\n", ErrMixedDevices},
		{"plain numbers", head + "1,2,x\n2,2,\n", ErrNotThisDevice},
		{"export column emptied", head + "1,,x\n", ErrNotThisDevice},
		{"no rows", head + "\n\n", nil},
		{"no export column", "id,tags\n1,x\n", nil},
		{"broken quote after another device", head + "1,B.2,\n2,A.2,\"x\n", &ForeignError{Device: devB}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			csv := strings.NewReplacer("A.", devA+".", "B.", devB+".").Replace(tt.csv)
			err := CheckDevice([]byte(csv), devA)
			var fe, want *ForeignError
			switch {
			case errors.As(tt.want, &want):
				if !errors.As(err, &fe) || fe.Device != want.Device {
					t.Errorf("CheckDevice = %v, want %v", err, tt.want)
				}
			case !errors.Is(err, tt.want) || (tt.want == nil && err != nil):
				t.Errorf("CheckDevice = %v, want %v", err, tt.want)
			}
		})
	}
}
