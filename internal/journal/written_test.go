package journal

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
)

func TestWrittenRoundTrip(t *testing.T) {
	dev, key := testDevice(t)
	pub := key.Public().(ed25519.PublicKey)
	h := strings.Repeat("ab", 32)
	indexes := map[string]WrittenIndex{
		"//index": {At: "2026-11-28T14:03:00Z",
			Files: map[string]string{"index.html": h, ".index": "", ".index/style.css": h}},
		"bills/2026//tax": {At: "2026-11-27T09:00:00Z", Files: map[string]string{"tax.html": h}},
		"empty//none":     {At: "", Files: map[string]string{}},
	}
	lines, err := NewWritten(key, dev, indexes, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 {
		t.Fatalf("%d lines, want the header and one an index", len(lines))
	}
	got, err := ReadWritten(joinLines(lines), dev, pub)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(indexes) {
		t.Fatalf("read %v, want %v", got, indexes)
	}
	for k, w := range indexes {
		if got[k].At != w.At || !maps.Equal(got[k].Files, w.Files) {
			t.Errorf("%s = %+v, want %+v", k, got[k], w)
		}
	}
	if WrittenName(dev) != "written."+dev || classify(WrittenName(dev)).Kind != Written ||
		classify(WrittenName(dev)).Dev != dev {
		t.Errorf("written file name: %q is %+v", WrittenName(dev), classify(WrittenName(dev)))
	}
	if e := classify(WrittenName(dev) + ".sync-conflict-1"); e.Kind != Other || !strings.Contains(e.Note, "copy") {
		t.Errorf("a conflict copy of a written file: %+v", e)
	}
}

// TestWrittenSplit: an index with more files than one line holds is split over several lines, read back as one.
func TestWrittenSplit(t *testing.T) {
	old := newWrittenLimit
	newWrittenLimit = 1 << 10
	t.Cleanup(func() { newWrittenLimit = old })
	dev, key := testDevice(t)
	files := map[string]string{}
	for i := range 200 {
		files[fmt.Sprintf(".index/key/value-%03d.html", i)] = strings.Repeat("cd", 32)
	}
	lines, err := NewWritten(key, dev, map[string]WrittenIndex{"//index": {At: "x", Files: files}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) < 4 {
		t.Fatalf("%d lines, want the files split over several", len(lines))
	}
	got, err := ReadWritten(joinLines(lines), dev, key.Public().(ed25519.PublicKey))
	if err != nil || !maps.Equal(got["//index"].Files, files) {
		t.Fatalf("read back %d files, %v; want %d", len(got["//index"].Files), err, len(files))
	}
}

// TestWrittenRefused: a written file that is not whole, not signed by its device, out of order, or naming what a
// line may not is refused as a whole, as is one that cannot be made.
func TestWrittenRefused(t *testing.T) {
	dev, key := testDevice(t)
	other, otherKey := testDevice(t)
	pub := key.Public().(ed25519.PublicKey)
	h := strings.Repeat("ab", 32)
	good, err := NewWritten(key, dev, map[string]WrittenIndex{
		"//index": {Files: map[string]string{"index.html": h}},
		"a//b":    {Files: map[string]string{"b.html": h}},
	}, t0)
	if err != nil {
		t.Fatal(err)
	}
	signedByOther, err := NewWritten(otherKey, dev, map[string]WrittenIndex{"//index": {}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	ofOther, err := NewWritten(otherKey, other, map[string]WrittenIndex{"//index": {}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	journalLine, err := Encode(key, Header{Dev: dev, Seq: 1, Time: "x", Kind: KindDevice}, nil)
	if err != nil {
		t.Fatal(err)
	}
	full := joinLines(good)
	for name, data := range map[string][]byte{
		"empty":              nil,
		"last line cut":      full[:len(full)-1],
		"a line left out":    joinLines([][]byte{good[0], good[2]}),
		"lines swapped":      joinLines([][]byte{good[0], good[2], good[1]}),
		"signed by another":  joinLines(signedByOther),
		"of another device":  joinLines(ofOther),
		"not a written file": joinLines([][]byte{journalLine}),
		"junk":               []byte("not a line\n"),
	} {
		if got, err := ReadWritten(data, dev, pub); err == nil {
			t.Errorf("%s: read %v, want refused", name, got)
		}
	}
	for name, ix := range map[string]map[string]WrittenIndex{
		"an absolute path":  {"//index": {Files: map[string]string{"/etc/passwd": h}}},
		"a .. part":         {"//index": {Files: map[string]string{"../x": h}}},
		"not a hash":        {"//index": {Files: map[string]string{"index.html": "abc"}}},
		"no index name":     {"bills//": {}},
		"a name with a /":   {"//a/b": {}},
		"not an index key":  {"index": {}},
		"a bad index's dir": {"../up//index": {}},
	} {
		if _, err := NewWritten(key, dev, ix, t0); err == nil {
			t.Errorf("NewWritten with %s: want refused", name)
		}
	}
	if _, err := NewWritten(key, "not a device", nil, t0); err == nil {
		t.Error("NewWritten for no device: want refused")
	}
}

// TestWrittenLongNames: names whose JSON escapes are long are split over more lines all the same, never past
// MaxLine.
func TestWrittenLongNames(t *testing.T) {
	dev, key := testDevice(t)
	files := map[string]string{}
	for i := range 2000 {
		files[fmt.Sprintf(".index/k/%s-%04d.html", strings.Repeat("<>&", 10), i)] = strings.Repeat("cd", 32)
	}
	lines, err := NewWritten(key, dev, map[string]WrittenIndex{"//index": {Files: files}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadWritten(joinLines(lines), dev, key.Public().(ed25519.PublicKey))
	if err != nil || len(got["//index"].Files) != len(files) {
		t.Fatalf("read back %d files, %v; want %d", len(got["//index"].Files), err, len(files))
	}
}

// TestWrittenRepeats: a signed written file that lists a path twice, or one index at two times, is refused; one
// signed with another key says so.
func TestWrittenRepeats(t *testing.T) {
	dev, key := testDevice(t)
	h := strings.Repeat("ab", 32)
	line := func(seq int64, prev []byte, b writtenBody) []byte {
		t.Helper()
		hd := Header{Dev: dev, Seq: seq, Time: "x", Kind: KindWrittenIndex}
		if prev != nil {
			hd.Prev = HashOf(prev)
		}
		raw, err := Encode(key, hd, b)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first, err := Encode(key, Header{Dev: dev, Seq: 1, Time: "x", Kind: KindWritten}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, bodies := range map[string][2]writtenBody{
		"a path twice":  {{Index: "//index", Files: [][2]string{{"index.html", h}}}, {Index: "//index", Files: [][2]string{{"index.html", h}}}},
		"two times":     {{Index: "//index", At: "1"}, {Index: "//index", At: "2"}},
		"a path twice!": {{Index: "//index", Files: [][2]string{{"index.html", h}, {"index.html", ""}}}, {Index: "a//b"}},
	} {
		l2 := line(2, first, bodies[0])
		l3 := line(3, l2, bodies[1])
		if _, err := ReadWritten(joinLines([][]byte{first, l2, l3}), dev, key.Public().(ed25519.PublicKey)); err == nil {
			t.Errorf("%s: read, want refused", name)
		}
	}
	_, other := testDevice(t)
	lines, _ := NewWritten(key, dev, map[string]WrittenIndex{"//index": {}}, t0)
	if _, err := ReadWritten(joinLines(lines), dev, other.Public().(ed25519.PublicKey)); !errors.Is(err, ErrNotSigned) {
		t.Errorf("signed with another key: %v, want ErrNotSigned", err)
	}
}
