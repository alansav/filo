package journal

import (
	"bytes"
	"crypto/ed25519"
	"path"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/device"
)

// FuzzParse reads any bytes as a journal line, and as a mark or status file: Parse, ReadRecord, Verify and the
// bodies return without a panic, and a line Parse accepts is the bytes given, of a device ID, from line 1. `go test`
// runs the seeds; `go test -fuzz FuzzParse ./internal/journal` fuzzes by hand.
func FuzzParse(f *testing.F) {
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	dev := strings.Repeat("a", device.IDLen)
	mark, err := NewMark(key, dev, strings.Repeat("b", device.IDLen-1)+"a", t0)
	if err != nil {
		f.Fatal(err)
	}
	status, err := NewStatus(key, dev, map[string]int64{dev: 3}, t0)
	if err != nil {
		f.Fatal(err)
	}
	line, err := Encode(key, Header{Dev: dev, Seq: 2, Prev: strings.Repeat("a", 64), Time: "2026-11-28T21:04:11Z",
		Kind: "test"}, testBody{Path: "bills/gas\tbill.pdf", N: 7})
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range [][]byte{
		mark, append(mark, '\n'), status, append(status, '\n'), line,
		[]byte(`{"v":99}` + "\t" + strings.Repeat("A", 88)),
		[]byte(`{"v":1,"v":1}` + "\t" + strings.Repeat("A", 88)),
		[]byte("{}\t"), []byte("\n"),
	} {
		f.Add(s)
	}
	pub := key.Public().(ed25519.PublicKey)
	f.Fuzz(func(t *testing.T, data []byte) {
		if l, err := Parse(data); err == nil {
			if !bytes.Equal(l.Raw, data) || !device.ValidID(l.Dev) || l.Seq < 1 {
				t.Fatalf("Parse(%q) = %+v", data, l.Header)
			}
			_ = l.Verify(pub)
			_ = l.Hash()
		}
		if l, err := ReadRecord(data, KindMark); err == nil {
			_, _ = l.Mark()
		}
		if l, err := ReadRecord(data, KindStatus); err == nil {
			_, _ = l.Status()
		}
	})
}

// FuzzCheckPath reads any text as a path in a line: one CheckPath accepts stays inside the synced directory.
func FuzzCheckPath(f *testing.F) {
	for _, s := range []string{"bills/gas bill.pdf", "../x", "a//b", "/etc/passwd", "./a", "a/..", "a\x00b", "é/ü"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if CheckPath(p) == nil && (path.Clean(p) != p || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../")) {
			t.Fatalf("CheckPath(%q) accepts a path outside the directory", p)
		}
	})
}
