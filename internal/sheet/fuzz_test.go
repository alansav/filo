package sheet

import (
	"testing"

	"github.com/alansav/filo/internal/device"
)

// FuzzOpen reads any bytes as an edited CSV, as a spreadsheet may have saved it: Open, every row's cells and
// CheckDevice return without a panic, and no row comes before the header. `go test` runs the
// seeds; `go test -fuzz FuzzOpen ./internal/sheet` fuzzes by hand.
func FuzzOpen(f *testing.F) {
	for _, s := range []string{
		"id,export,tags\n1," + devA + ".2,x\n",
		BOM + "Export;ID;mine\r\n2;7;x;extra\r\n;;\r\n3;8;\r\n",
		"id\texport\n\"1\"\t\"2\n3\"\n",
		"id,export\n\"broken,1\n",
		"id,export\n1,2,=cmd|' /c calc'!A1\n",
		"",
		"\n\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = CheckDevice(data, devA)
		sh, _ := Open(data, "id", "export")
		if sh == nil {
			return
		}
		_ = sh.Each(func(r Row) {
			if r.Line < 2 {
				t.Fatalf("a row on line %d, at or before the header", r.Line)
			}
			_, _, _ = ReadIDs(r, "tags")
			_, _, _ = r.Get("id"), r.Raw("export"), r.Beyond()
		})
	})
}

// FuzzReadExport reads any text as an export cell: what it accepts is a valid device ID and an export from 1.
func FuzzReadExport(f *testing.F) {
	for _, s := range []string{devA + ".18", devA + ".0", devA + ".+1", "18", "." + devA, devA + ".1.2"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, cell string) {
		if dev, ex, ok := ReadExport(cell); ok && (!device.ValidID(dev) || ex < 1) {
			t.Fatalf("ReadExport(%q) = %q, %d, true", cell, dev, ex)
		}
	})
}
