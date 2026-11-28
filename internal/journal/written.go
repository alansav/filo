package journal

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/device"
)

// A device's written file, written.<device-id> (docs/design.md, Tag index pages, "A tag index in a synced
// directory"): the files of every tag index in the synced directory that the device last wrote, each with its
// SHA-256 (hex; "" for a directory), so the other devices may replace or remove them. It is a short chain of signed
// lines in the journal's form: line 1 says what the file is, and each next line holds (a part of) one index's files,
// so no line passes MaxLine. It is written whole, every time.

// Kinds of a written file's lines.
const (
	KindWritten      = "written"       // line 1
	KindWrittenIndex = "written-index" // the lines after it
)

// WrittenName is the name of the written file of device dev.
func WrittenName(dev string) string { return "written." + dev }

// WrittenIndex is one index's part of a written file: when the device last wrote it, and its files and directories,
// by path relative to the index's directory ('/'-separated): a file's SHA-256, hex, "" for a directory.
type WrittenIndex struct {
	At    string
	Files map[string]string
}

// writtenBody is the body of a written-index line: one index (DIR//NAME, DIR relative to the synced directory's
// top, "" for the top itself) and some of its files, as [path, hash] pairs. An index too large for one line has
// several, each with its part of the files.
type writtenBody struct {
	Index string      `json:"index"`
	At    string      `json:"at"`
	Files [][2]string `json:"files"`
}

// ErrNotSigned is a written file whose lines are not signed with the key it was checked with: under this device's
// ID, another machine using the same ID wrote it, and it is left alone.
var ErrNotSigned = errors.New("the signature is not the device's")

// newWrittenLimit is the most bytes the files of one line are let hold before the next line starts: well under
// MaxLine, with room for the header, the signature and JSON's escapes. A test lowers it.
var newWrittenLimit = 48 << 10

// NewWritten makes the written file of device dev, holding indexes (by DIR//NAME): its lines, without their
// newlines, for Dir.Replace. It refuses a path a line may not name and a hash that is not one.
func NewWritten(key ed25519.PrivateKey, dev string, indexes map[string]WrittenIndex, now time.Time) ([][]byte, error) {
	if !device.ValidID(dev) {
		return nil, errors.New("not a device ID")
	}
	at := now.UTC().Format(timeFormat)
	first, err := Encode(key, Header{Dev: dev, Seq: 1, Time: at, Kind: KindWritten}, nil)
	if err != nil {
		return nil, err
	}
	lines := [][]byte{first}
	prev := first
	// add adds the line of b, or, should it pass MaxLine all the same (names whose JSON escapes are long), the
	// lines of each half of its files.
	var add func(b writtenBody) error
	add = func(b writtenBody) error {
		raw, err := Encode(key, Header{Dev: dev, Seq: int64(len(lines) + 1), Prev: HashOf(prev), Time: at,
			Kind: KindWrittenIndex}, b)
		if err != nil && len(b.Files) > 1 {
			half := len(b.Files) / 2
			first, second := b, b
			first.Files, second.Files = b.Files[:half], b.Files[half:]
			if err := add(first); err != nil {
				return err
			}
			return add(second)
		}
		if err != nil {
			return err
		}
		lines, prev = append(lines, raw), raw
		return nil
	}
	for _, ix := range slices.Sorted(maps.Keys(indexes)) {
		if err := checkIndexKey(ix); err != nil {
			return nil, fmt.Errorf("index %q: %w", ix, err)
		}
		w := indexes[ix]
		b := writtenBody{Index: ix, At: w.At, Files: [][2]string{}}
		size := 0
		for _, p := range slices.Sorted(maps.Keys(w.Files)) {
			h := w.Files[p]
			if err := CheckPath(p); err != nil {
				return nil, fmt.Errorf("index %q: %w", ix, err)
			}
			if h != "" && !validHash(h) {
				return nil, fmt.Errorf("index %q: %s: not a SHA-256", ix, p)
			}
			if size > 0 && size+len(p)+len(h)+8 > newWrittenLimit {
				if err := add(b); err != nil {
					return nil, err
				}
				b.Files, size = [][2]string{}, 0
			}
			b.Files = append(b.Files, [2]string{p, h})
			size += len(p) + len(h) + 8
		}
		if err := add(b); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// ReadWritten reads the written file of device dev (data, the whole file), checking every line's signature with
// pub and the chain, and returns its indexes by DIR//NAME. A file that is not whole (its last line not complete: a
// sync service part way through), a line that does not check, or a path or hash that is not one refuses the file
// as a whole: none of it is trusted.
func ReadWritten(data []byte, dev string, pub ed25519.PublicKey) (map[string]WrittenIndex, error) {
	var lines []Line
	for len(data) > 0 {
		raw, rest, ok := nextLine(data)
		if !ok {
			return nil, errors.New("its last line is not complete")
		}
		l, err := Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", len(lines)+1, err)
		}
		n := int64(len(lines) + 1)
		switch {
		case l.Dev != dev:
			return nil, fmt.Errorf("line %d names another device", n)
		case l.Seq != n:
			return nil, fmt.Errorf("line %d is numbered %d", n, l.Seq)
		case n > 1 && l.Prev != lines[n-2].Hash():
			return nil, fmt.Errorf("line %d does not follow line %d", n, n-1)
		case n == 1 && l.Kind != KindWritten, n > 1 && l.Kind != KindWrittenIndex:
			return nil, fmt.Errorf("line %d is not a written file's", n)
		case !l.Verify(pub):
			return nil, fmt.Errorf("line %d: %w", n, ErrNotSigned)
		}
		lines = append(lines, l)
		data = rest
	}
	if len(lines) == 0 {
		return nil, errors.New("it is empty")
	}
	out := map[string]WrittenIndex{}
	for _, l := range lines[1:] {
		var b writtenBody
		if err := l.Body(&b); err != nil {
			return nil, fmt.Errorf("line %d: %w", l.Seq, err)
		}
		if err := checkIndexKey(b.Index); err != nil {
			return nil, fmt.Errorf("line %d: %w", l.Seq, err)
		}
		w, ok := out[b.Index]
		if !ok {
			w = WrittenIndex{At: b.At, Files: map[string]string{}}
		} else if w.At != b.At {
			return nil, fmt.Errorf("line %d: index %s written at two times", l.Seq, b.Index)
		}
		for _, f := range b.Files {
			if err := CheckPath(f[0]); err != nil {
				return nil, fmt.Errorf("line %d: %w", l.Seq, err)
			}
			if _, twice := w.Files[f[0]]; twice {
				return nil, fmt.Errorf("line %d: %s listed twice", l.Seq, f[0])
			}
			if f[1] != "" && !validHash(f[1]) {
				return nil, fmt.Errorf("line %d: %s: not a SHA-256", l.Seq, f[0])
			}
			w.Files[f[0]] = f[1]
		}
		out[b.Index] = w
	}
	return out, nil
}

// checkIndexKey checks an index's key, DIR//NAME: DIR a path a line may name, or "" for the synced directory's top,
// and NAME one part of a path.
func checkIndexKey(k string) error {
	i := strings.LastIndex(k, "//")
	if i < 0 {
		return errors.New("not an index (DIR//NAME)")
	}
	dir, name := k[:i], k[i+2:]
	if err := CheckPath(name); err != nil || strings.Contains(name, "/") {
		return errors.New("not an index's name")
	}
	if dir == "" {
		return nil
	}
	return CheckPath(dir)
}
