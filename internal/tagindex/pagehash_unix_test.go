//go:build unix

package tagindex

import (
	"syscall"
	"testing"
)

// TestPageHashFIFO: a FIFO at the main page is never opened, so a listing never blocks on it.
func TestPageHashFIFO(t *testing.T) {
	ix := fixture(t)
	if err := syscall.Mkfifo(ix.Abs("index.html"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := PageHash(ix); ok {
		t.Error("a FIFO was read")
	}
}
