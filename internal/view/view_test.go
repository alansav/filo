package view

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// plainView renders into a buffer as when piped: no colour, no width.
func plainView() (*Renderer, *bytes.Buffer) {
	var b bytes.Buffer
	return New(Options{Out: &b, Home: "/home/u"}), &b
}

// termView renders into a buffer as in a terminal of the given width, with or without colour.
func termView(width int, color bool) (*Renderer, *bytes.Buffer) {
	var b bytes.Buffer
	return New(Options{Out: &b, Terminal: true, Color: color, Width: width, Home: "/home/u"}), &b
}

func TestHeading(t *testing.T) {
	tests := []struct {
		name  string
		where Where
		want  string
	}{
		{"one root", Where{Roots: []string{"/home/u/Documents"}}, "Ready   5 files . ~/Documents\n"},
		{"under", Where{Roots: []string{"/home/u/Documents", "/home/u/Documents"}, Under: "video"},
			"Ready   5 files . ~/Documents, under video/\n"},
		{"several roots", Where{Roots: []string{"/home/u/Documents", "/media/archive"}}, "Ready   5 files . 2 roots\n"},
		{"home itself", Where{Roots: []string{"/home/u"}}, "Ready   5 files . ~\n"},
		{"outside home", Where{Roots: []string{"/home/user2/x"}}, "Ready   5 files . /home/user2/x\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Heading("Ready", tt.where, "5 files")
			if b.String() != tt.want {
				t.Errorf("got %q, want %q", b.String(), tt.want)
			}
		})
	}
}

func TestSection(t *testing.T) {
	tests := []struct {
		name  string
		width int
		want  string
	}{
		{"piped", 0, "Past   5 files . 820 MB\n"},
		{"one column short of the right edge", 30, "Past         5 files · 820 MB\n"},
		{"wider than the terminal", 10, "Past   5 files · 820 MB\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r *Renderer
			var b *bytes.Buffer
			if tt.width == 0 {
				r, b = plainView()
			} else {
				r, b = termView(tt.width, false)
				r.o.Color = false // the width without the colour codes, so the line can be compared
			}
			r.Section("Past", "5 files", "820 MB")
			got := b.String()
			if tt.width > 0 {
				got = strings.ReplaceAll(got, " . ", " · ")
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFiles(t *testing.T) {
	cols := []Column{{Header: "until"}, {Header: "size", Right: true}}
	rows := func(rels ...string) []FileRow {
		var out []FileRow
		for i, rel := range rels {
			size := "3 KB"
			if i == 1 {
				size = "640 MB"
			}
			out = append(out, FileRow{Root: "/home/u/Documents", Rel: rel, Cells: []string{"2025-06-30", size}})
		}
		return out
	}
	tests := []struct {
		name  string
		width int
		list  FileList
		roots []string
		want  string
	}{
		{"aligned", 0, FileList{Columns: cols, Rows: rows("notes/a.txt", "video/b.mp4")},
			[]string{"/home/u/Documents"}, "" +
				"    until          size\n" +
				"    2025-06-30     3 KB   notes/a.txt\n" +
				"    2025-06-30   640 MB   video/b.mp4\n"},
		{"cut after Max", 0, FileList{Columns: cols, Rows: rows("a", "b", "c"), Max: 2, More: "files"},
			[]string{"/home/u/Documents"}, "" +
				"    until          size\n" +
				"    2025-06-30     3 KB   a\n" +
				"    2025-06-30   640 MB   b\n" +
				"    ... 1 more files\n"},
		{"a long path goes on its own line", 40, FileList{Columns: cols,
			Rows: rows("short.txt", "video/2015/summer holiday, day 3.mp4")},
			[]string{"/home/u/Documents"}, "" +
				"    until          size\n" +
				"    2025-06-30     3 KB   short.txt\n" +
				"    2025-06-30   640 MB\n" +
				"      video/2015/summer holiday, day 3.mp4\n"},
		{"piped never wraps", 0, FileList{Columns: cols, Rows: rows("x", "video/2015/summer holiday, day 3.mp4")},
			[]string{"/home/u/Documents"}, "" +
				"    until          size\n" +
				"    2025-06-30     3 KB   x\n" +
				"    2025-06-30   640 MB   video/2015/summer holiday, day 3.mp4\n"},
		{"several roots", 0, FileList{Columns: []Column{{}}, ByRoot: true, Rows: []FileRow{
			{Root: "/home/u/Documents", Rel: "a", Cells: []string{"1"}},
			{Root: "/media/archive", Rel: "b", Cells: []string{"2"}}}},
			[]string{"/home/u/Documents", "/media/archive"}, "" +
				"  ~/Documents\n" +
				"    1   a\n" +
				"  /media/archive\n" +
				"    2   b\n"},
		{"names escaped", 0, FileList{Rows: []FileRow{{Root: "/home/u/Documents", Rel: "evil\x1b[2K\n.txt"}}},
			[]string{"/home/u/Documents"}, "    evil\\x1b[2K\\n.txt\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r *Renderer
			var b *bytes.Buffer
			if tt.width == 0 {
				r, b = plainView()
			} else {
				r, b = termView(tt.width, false)
			}
			r.Heading("H", Where{Roots: tt.roots})
			b.Reset()
			r.Files(tt.list)
			if b.String() != tt.want {
				t.Errorf("got\n%s\nwant\n%s", b.String(), tt.want)
			}
		})
	}
}

func TestDup(t *testing.T) {
	tests := []struct {
		name  string
		group DupGroup
		want  string
	}{
		{"in the heading's root", DupGroup{Name: "contract.pdf", Each: "8 MB",
			Keep:   []Copy{{Root: "/home/u/Documents", Rel: "a/contract.pdf", Note: "forever"}},
			Delete: []Copy{{Root: "/home/u/Documents", Rel: "b/contract.pdf", Symlinks: []string{"/home/u/Desktop/c"}}}},
			"" +
				"    contract.pdf . 8 MB each\n" +
				"      keep     a/contract.pdf   forever\n" +
				"      delete   b/contract.pdf\n" +
				"               -> the symlink ~/Desktop/c points here and would break\n"},
		{"spanning roots: full paths", DupGroup{Name: "m", Each: "1 B",
			Keep:   []Copy{{Root: "/home/u/Documents", Rel: "m"}},
			Delete: []Copy{{Root: "/media/archive", Rel: "old/m"}}},
			"" +
				"    m . 1 B each\n" +
				"      keep     ~/Documents/m\n" +
				"      delete   /media/archive/old/m\n"},
		{"no copy kept", DupGroup{Name: "m", Each: "1 B", NoKeep: "no other copy is left",
			Delete: []Copy{{Root: "/home/u/Documents", Rel: "m"}}},
			"" +
				"    m . 1 B each\n" +
				"      keep     no other copy is left\n" +
				"      delete   m\n"},
		{"a copy kept takes tags", DupGroup{Name: "m", Each: "1 B",
			Keep: []Copy{{Root: "/home/u/Documents", Rel: "a/m", Takes: []string{"type:bill", "urgent"}},
				{Root: "/home/u/Documents", Rel: "b/m", Takes: []string{"urgent"}}},
			Delete: []Copy{{Root: "/home/u/Documents", Rel: "c/m"}}},
			"" +
				"    m . 1 B each\n" +
				"      keep     a/m\n" +
				"               -> takes the tags type:bill; urgent from the copies deleted\n" +
				"      keep     b/m\n" +
				"               -> takes the tag urgent from the copies deleted\n" +
				"      delete   c/m\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Heading("H", Where{Roots: []string{"/home/u/Documents"}})
			b.Reset()
			r.Dup(tt.group)
			if b.String() != tt.want {
				t.Errorf("got\n%s\nwant\n%s", b.String(), tt.want)
			}
		})
	}
}

// TestItemTakes: under a kept copy in a select-mode item, the tags it takes; nothing when it takes none.
func TestItemTakes(t *testing.T) {
	r, b := plainView()
	r.ItemTakes(nil)
	r.ItemTakes([]string{"type:bill", "urgent"})
	want := "                   -> takes the tags type:bill; urgent from the copies deleted\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestProblems(t *testing.T) {
	many := func(n int) []Problem {
		var ps []Problem
		for i := range n {
			ps = append(ps, Problem{Line: i + 2, Root: "/home/u/Documents", Rel: "f", Reason: Says("in the wrong group")})
		}
		return ps
	}
	tests := []struct {
		name string
		ps   []Problem
		want string
	}{
		{"one by one", []Problem{
			{Line: 7, Root: "/home/u/Documents", Rel: "invoices/2019.pdf", Reason: Says("retention 7y needs a file_date")},
			{Line: 31, Root: "/home/u/Documents", Rel: "notes/old.txt", Reason: Says("changed since the export")}},
			"" +
				"Refused\n" +
				"  [refused] line 7    invoices/2019.pdf: retention 7y needs a file_date\n" +
				"  [refused] line 31   notes/old.txt: changed since the export\n"},
		{"ten with one reason stay listed", many(10), ""},
		{"more than ten collapse", append(many(11), Problem{Line: 40, Root: "/home/u/Documents", Rel: "g",
			Reason: Says("other")}), "" +
			"Refused\n" +
			"  [refused] lines 2-12   11 rows   in the wrong group\n" +
			"  [refused] line 40   g: other\n"},
		{"no line or group", []Problem{{Root: "/home/u/Documents", Rel: "tax/2017.pdf", Reason: Says("changed")}},
			"Refused\n  [refused] tax/2017.pdf: changed\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Heading("H", Where{Roots: []string{"/home/u/Documents"}})
			b.Reset()
			r.Problems("Refused", Refused, tt.ps)
			if tt.want == "" {
				if n := strings.Count(b.String(), "\n"); n != len(tt.ps)+1 {
					t.Errorf("%d lines, want %d:\n%s", n, len(tt.ps)+1, b.String())
				}
				return
			}
			if b.String() != tt.want {
				t.Errorf("got\n%s\nwant\n%s", b.String(), tt.want)
			}
		})
	}
}

func TestPick(t *testing.T) {
	choices := []Choice{{Key: "a", Word: "all"}, {Key: "s", Word: "select"}, {Key: "n", Word: "none"}}
	tests := []struct {
		answer, key string
		ok          bool
	}{
		{"a", "a", true},
		{"ALL", "a", true},
		{"  select ", "s", true},
		{"", "n", true},
		{"al", "", false},
		{"delete this", "", false},
	}
	for _, tt := range tests {
		key, ok := Pick(tt.answer, choices, "n")
		if key != tt.key || ok != tt.ok {
			t.Errorf("Pick(%q) = %q, %v; want %q, %v", tt.answer, key, ok, tt.key, tt.ok)
		}
	}
}

func TestPrompts(t *testing.T) {
	choices := []Choice{{Key: "a", Word: "all", Label: "do all"}, {Key: "s", Word: "select", Label: "select"},
		{Key: "n", Word: "none", Label: "none"}}
	r, b := plainView()
	r.Ask("Delete %c 5, %c one by one, or %c?", choices, "n")
	if got, want := b.String(), "Delete all 5, select one by one, or none? [a/s/N] "; got != want {
		t.Errorf("Ask = %q, want %q", got, want)
	}
	b.Reset()
	r.Again(choices)
	if got, want := b.String(), "  answer a (all), s (select) or n (none)\n"; got != want {
		t.Errorf("Again = %q, want %q", got, want)
	}
	b.Reset()
	r.Choose(choices)
	if got, want := b.String(), "        a do all . s select . n none  > "; got != want {
		t.Errorf("Choose = %q, want %q", got, want)
	}
}

// TestAsk: each choice's word is put where its %c is, its key underlined in colour (and not plain), the first
// capitalised when it starts the question; a template that does not match its choices panics, and Confirm shows its
// question as it is.
func TestAsk(t *testing.T) {
	dri := []Choice{{Key: "d", Word: "delete"}, {Key: "r", Word: "retention"}, {Key: "n", Word: "neither"}}
	const u, bo, rs = "\x1b[1m\x1b[4m", "\x1b[1m", "\x1b[0m"
	tests := []struct {
		name, template string
		color          bool
		want           string
	}{
		{"plain", "%c it, give it a new %c, or %c?", false,
			"Delete it, give it a new retention, or neither? [d/r/N] "},
		{"colour", "%c it, give it a new %c, or %c?", true,
			u + "D" + rs + bo + "elete" + rs + bo + " it, give it a new " + rs + u + "r" + rs + bo + "etention" + rs +
				bo + ", or " + rs + u + "n" + rs + bo + "either" + rs + bo + "?" + rs + " [d/r/N] "},
		{"escaped", "%c \x1b[31m, %c, or %c?", false,
			"Delete \\x1b[31m, retention, or neither? [d/r/N] "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := termView(80, tt.color)
			r.Ask(tt.template, dri, "n")
			if got := b.String(); got != tt.want {
				t.Errorf("Ask = %q, want %q", got, tt.want)
			}
		})
	}

	panics := []struct {
		name, template string
		choices        []Choice
	}{
		{"too few markers", "%c it, or %c?", dri},
		{"too many markers", "%c %c %c %c?", dri},
		{"no markers", "Delete it?", dri},
		{"word not starting with its key", "%c or %c?", []Choice{{Key: "a", Word: "all"}, {Key: "l", Word: "every"}}},
	}
	for _, tt := range panics {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("Ask(%q) did not panic", tt.template)
				}
			}()
			r, _ := plainView()
			r.Ask(tt.template, tt.choices, "n")
		})
	}

	r, b := plainView()
	r.Confirm("Replace 100%c.csv?", []Choice{{Key: "y", Word: "yes"}, {Key: "n", Word: "no"}}, "n")
	if got, want := b.String(), "Replace 100%c.csv? [y/N] "; got != want {
		t.Errorf("Confirm = %q, want %q", got, want)
	}
}

// ansi matches the colour codes the renderer writes.
var ansi = regexp.MustCompile("\x1b\\[[0-9]+m")

// TestRichDiffersOnlyInMarkers renders the same components plain and rich: once the colour codes are taken out and
// the rich symbols turned into their plain markers, the text is the same.
func TestRichDiffersOnlyInMarkers(t *testing.T) {
	draw := func(r *Renderer) {
		r.Heading("Ready to delete", Where{Roots: []string{"/home/u/Documents"}}, "2 files")
		r.Section("Past their retention", "2 files")
		r.Files(FileList{Columns: []Column{{Header: "until"}}, Rows: []FileRow{
			{Root: "/home/u/Documents", Rel: "a", Cells: []string{"2025-01-01"}},
			{Root: "/home/u/Documents", Rel: "b", Cells: []string{"2025-01-02"}}}, Max: 1, More: "files"})
		r.Dup(DupGroup{Name: "m", Each: "1 B", Keep: []Copy{{Root: "/home/u/Documents", Rel: "x", Takes: []string{"a"}}},
			Delete: []Copy{{Root: "/home/u/Documents", Rel: "y", Symlinks: []string{"/home/u/l"}}}})
		r.Count(Done, "1 done")
		r.Count(Neutral, "1 left")
		r.Note(Attention, "look")
		r.Problems("Skipped", Attention, []Problem{{Root: "/home/u/Documents", Rel: "z", Reason: Says("changed")}})
		r.Item(1, 2, "past its retention", "1 B")
		r.ItemPath("keep", "/home/u/Documents", "x", "")
		r.ItemTakes([]string{"urgent"})
		r.ItemPath("delete", "/home/u/Documents", "z", "")
		r.Result(Done, "deleted")
	}
	p, pb := plainView()
	draw(p)
	rich, rb := termView(0, true)
	rich.o.Width = 0 // compare without the right-edge padding
	draw(rich)
	got := ansi.ReplaceAllString(rb.String(), "")
	// A marker starts a line's text: turn the rich symbol there into the plain marker.
	lines := strings.Split(got, "\n")
	for i, l := range lines {
		text := strings.TrimLeft(l, " ")
		for _, m := range marks {
			if rest, ok := strings.CutPrefix(text, m.symbol+" "); ok {
				lines[i] = l[:len(l)-len(text)] + m.plain + " " + rest
				break
			}
		}
	}
	got = strings.Join(lines, "\n")
	for from, to := range map[string]string{" · ": " . ", "…": "...", "↳": "->"} {
		got = strings.ReplaceAll(got, from, to)
	}
	if got != pb.String() {
		t.Errorf("rich without colour:\n%s\nplain:\n%s", got, pb.String())
	}
	if !strings.Contains(rb.String(), "\x1b[") {
		t.Error("the rich output has no colour codes")
	}
}

// TestSkipsNeverCollapse: more than ten skips with one reason, outside a CSV, are each listed by name: a run's
// output is its record.
func TestSkipsNeverCollapse(t *testing.T) {
	r, b := plainView()
	var ps []Problem
	for i := range 12 {
		ps = append(ps, Problem{Root: "/r", Rel: "f" + string(rune('a'+i)), Reason: Says("changed")})
	}
	r.Problems("Skipped", Attention, ps)
	for i := range 12 {
		if want := "f" + string(rune('a'+i)) + ": changed"; !strings.Contains(b.String(), want) {
			t.Errorf("skip %q missing:\n%s", want, b.String())
		}
	}
}

// TestTrailingSpaceKept: alignment is trimmed from a line's end; a space that ends a file name is shown, as \x20.
func TestTrailingSpaceKept(t *testing.T) {
	r, b := plainView()
	r.Heading("H", Where{Roots: []string{"/r"}})
	b.Reset()
	r.Files(FileList{Columns: []Column{{Header: "until"}, {Header: "size", Right: true}},
		Rows: []FileRow{{Root: "/r", Rel: "report ", Cells: []string{"2025-01-01", "1 B"}}}})
	r.ItemPath("delete", "/r", "report ", "")
	want := "    until        size\n    2025-01-01    1 B   report\\x20\n          delete   /r/report\\x20\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestTilde(t *testing.T) {
	tests := []struct{ home, abs, want string }{
		{"/home/u", "/home/u/Documents", "~/Documents"},
		{"/home/u/", "/home/u/Documents", "~/Documents"},
		{"/home/u", "/home/u", "~"},
		{"/home/u", "/home/user2/x", "/home/user2/x"},
		{"/", "/etc", "/etc"},
		{"", "/home/u/x", "/home/u/x"},
	}
	for _, tt := range tests {
		r := New(Options{Out: &bytes.Buffer{}, Home: tt.home})
		if got := r.Tilde(tt.abs); got != tt.want {
			t.Errorf("Tilde(%q) with HOME %q = %q, want %q", tt.abs, tt.home, got, tt.want)
		}
	}
}

func TestColumns(t *testing.T) {
	tests := []struct {
		s    string
		want int
	}{
		{"report.pdf", 10},
		{"日本語.txt", 10},   // three wide characters and four narrow
		{"사진.jpg", 8},     // Hangul
		{"🏖 beach", 8},    // an emoji
		{"cafe\u0301", 4}, // a combining accent takes no column
		{"ＡＢ", 4},         // fullwidth forms
		{"a\u200db", 2},   // a zero-width joiner
		{"\\x1b[2K", 7},   // an escape as shown
	}
	for _, tt := range tests {
		if got := columns(tt.s); got != tt.want {
			t.Errorf("columns(%q) = %d, want %d", tt.s, got, tt.want)
		}
	}
}

// TestOneMore: a list cut one short says "1 more file", not "1 more files".
func TestOneMore(t *testing.T) {
	r, b := plainView()
	r.Files(FileList{Rows: []FileRow{{Root: "/r", Rel: "a"}, {Root: "/r", Rel: "b"}}, Max: 1, More: "files",
		MoreOne: "file"})
	if !strings.Contains(b.String(), "... 1 more file\n") {
		t.Errorf("got:\n%s", b.String())
	}
}

// TestTildeDir: a directory named ~ inside a root never reads as the home directory.
func TestTildeDir(t *testing.T) {
	r, b := plainView()
	r.Heading("H", Where{Roots: []string{"/data"}})
	b.Reset()
	r.Files(FileList{Rows: []FileRow{{Root: "/data", Rel: "~/secret.txt"}}})
	if got, want := b.String(), "    ./~/secret.txt\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := r.Path("/data", "~/secret.txt"); got != "./~/secret.txt" {
		t.Errorf("Path = %q", got)
	}
}

// TestNamesShowTrailingSpace: every place a file or directory name is shown makes a trailing space visible.
func TestNamesShowTrailingSpace(t *testing.T) {
	r, b := plainView()
	r.Heading("Ready", Where{Roots: []string{"/r "}, Under: "dir "}, "1 file")
	r.Dup(DupGroup{Name: "m", Each: "1 B", Keep: []Copy{{Root: "/r ", Rel: "a"}},
		Delete: []Copy{{Root: "/r ", Rel: "b", Symlinks: []string{"/r /link "}}}})
	r.ResultFile(Done, "deleted", "/r ", "b ", Reason{})
	r.Files(FileList{Rows: []FileRow{{Root: "/other ", Rel: "c"}}, ByRoot: true})
	for _, want := range []string{"Ready   1 file . /r\\x20, under dir\\x20/\n", "the symlink /r /link\\x20 points",
		"[ok] deleted b\\x20\n", "  /other\\x20\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// TestFailedMarker: in a list of skips, a failure keeps the refused marker.
func TestFailedMarker(t *testing.T) {
	r, b := plainView()
	r.Problems("Skipped", Attention, []Problem{{Root: "/r", Rel: "a", Reason: Says("changed")},
		{Root: "/r", Rel: "b", Reason: Says("permission denied"), Failed: true}})
	for _, want := range []string{"[!] /r/a: changed", "[refused] /r/b: permission denied"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// failWriter fails every write after the first n.
type failWriter struct{ n int }

func (w *failWriter) Write(p []byte) (int, error) {
	if w.n <= 0 {
		return 0, errors.New("no space left on device")
	}
	w.n--
	return len(p), nil
}

// TestWriteErrorKept: the first write error is kept, nothing more is written, and Err reports it.
func TestWriteErrorKept(t *testing.T) {
	w := &failWriter{n: 1}
	r := New(Options{Out: w})
	r.Next("one")
	if r.Err() != nil {
		t.Fatalf("error after a good write: %v", r.Err())
	}
	r.Next("two")
	r.Next("three")
	if r.Err() == nil || !strings.Contains(r.Err().Error(), "no space left on device") {
		t.Errorf("Err = %v, want the write error", r.Err())
	}
}

func TestFileRows(t *testing.T) {
	tests := []struct {
		name   string
		roots  []string // the heading's
		byRoot bool
		rows   []FileRow
		want   string
	}{
		{"a move: both paths are names", []string{"/r"}, false, []FileRow{{Root: "/r", From: "report ", Rel: "~/x"}},
			"    report\\x20 -> ./~/x\n"},
		{"a row with no path", []string{"/r"}, false, []FileRow{{Label: "file 12, no current path"}},
			"    (file 12, no current path)\n"},
		{"ordered by root: sub-headings", []string{"/a", "/b"}, true, []FileRow{{Root: "/a", Rel: "1"}, {Root: "/a", Rel: "2"},
			{Root: "/b", Rel: "3"}}, "  /a\n    1\n    2\n  /b\n    3\n"},
		{"not ordered by root: full paths", []string{"/a", "/b"}, false, []FileRow{{Root: "/a", Rel: "1"},
			{Root: "/b", Rel: "2"}, {Root: "/a", Rel: "3"}}, "    /a/1\n    /b/2\n    /a/3\n"},
		{"the heading's root, not ordered by root: relative, others full", []string{"/a"}, false, []FileRow{{Root: "/a", Rel: "1"},
			{Root: "/b", Rel: "2"}, {Root: "/a", Rel: "3"}}, "    1\n    /b/2\n    3\n"},
		{"the heading's root after another, ordered by root: both get a sub-heading", []string{"/a"}, true, []FileRow{{Root: "/b", Rel: "x"},
			{Root: "/b", Rel: "y"}, {Root: "/a", Rel: "z"}}, "  /b\n    x\n    y\n  /a\n    z\n"},
		{"a root of /", []string{"/"}, false, []FileRow{{Root: "/", Rel: "etc/x"}}, "    etc/x\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Heading("H", Where{Roots: tt.roots})
			b.Reset()
			r.Files(FileList{Rows: tt.rows, ByRoot: tt.byRoot})
			if b.String() != tt.want {
				t.Errorf("got\n%q\nwant\n%q", b.String(), tt.want)
			}
		})
	}
}

// TestEntryAndDetailNames: a root entry and a detail path are names: a trailing space shows.
func TestEntryAndDetailNames(t *testing.T) {
	r, b := plainView()
	r.Entry(2, "/media/disk ", "1 file")
	r.DetailPath(4, "on the filesystem mounted at ", "/media ")
	want := "  /media/disk\\x20   1 file\n    on the filesystem mounted at /media\\x20\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

// TestHardLinksUnderTheirCopy: a hard link is shown under its copy, as the same file, not as another copy.
func TestHardLinksUnderTheirCopy(t *testing.T) {
	r, b := plainView()
	r.Heading("H", Where{Roots: []string{"/r"}})
	b.Reset()
	r.Dup(DupGroup{Name: "a", Each: "1 B", Copies: []Copy{{Root: "/r", Rel: "a", Links: []string{"a2"}},
		{Root: "/r", Rel: "b"}}})
	want := "    a . 1 B each\n      a\n        hard link, the same file: a2\n      b\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestSplitRootSlash(t *testing.T) {
	if root, rel := SplitRoot([]string{"/"}, "/etc/x"); root != "/" || rel != "etc/x" {
		t.Errorf("SplitRoot(/, /etc/x) = %q, %q", root, rel)
	}
}

// TestNotOrderedByRootNeverGroups: a list sorted by size whose roots happen to sit together still gets no
// sub-headings: one ranking, not one per root.
func TestNotOrderedByRootNeverGroups(t *testing.T) {
	r, b := plainView()
	r.Heading("H", Where{Roots: []string{"/a", "/b"}})
	b.Reset()
	r.Files(FileList{Rows: []FileRow{{Root: "/a", Rel: "1"}, {Root: "/a", Rel: "2"}, {Root: "/b", Rel: "3"}}})
	if want := "    /a/1\n    /a/2\n    /b/3\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

// TestCrossRootMove: a file back from another root shows its earlier path in full, under that root, never under the
// root it is in now.
func TestCrossRootMove(t *testing.T) {
	r, b := plainView()
	r.Heading("H", Where{Roots: []string{"/a", "/b"}})
	b.Reset()
	r.Files(FileList{Rows: []FileRow{{Root: "/b", Rel: "y.txt", From: "x.txt", FromRoot: "/a"}}})
	if want := "    /a/x.txt -> /b/y.txt\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

// TestReasonTextNotShortened: the text of a reason is shown as it is, never searched for the heading's root: only
// the paths passed as parts are shown relative to it.
func TestReasonTextNotShortened(t *testing.T) {
	for _, reason := range []string{"/data/a.pdf changed", "the copy kept, /data/a /data/b.txt, changed",
		"kept (/data/a.pdf) and /mnt/data/b.pdf"} {
		r, b := plainView()
		r.Heading("H", Where{Roots: []string{"/data"}})
		b.Reset()
		r.Problems("Skipped", Attention, []Problem{{Reason: Says(reason)}})
		if want := "Skipped\n  [!] " + reason + "\n"; b.String() != want {
			t.Errorf("got %q, want %q", b.String(), want)
		}
	}
}

// TestDupNameTrailingSpace: a duplicate group's name is a name: a trailing space shows.
func TestDupNameTrailingSpace(t *testing.T) {
	r, b := plainView()
	r.Dup(DupGroup{Name: "report ", Each: "1 B", Copies: []Copy{{Root: "/r", Rel: "report "}}})
	if !strings.HasPrefix(b.String(), "    report\\x20 . 1 B each\n") {
		t.Errorf("got %q", b.String())
	}
}

// TestTermsNarrow: a terminal too narrow for two columns gets each text under its name, within the width.
func TestTermsNarrow(t *testing.T) {
	var b strings.Builder
	r := New(Options{Out: &b, Terminal: true, Width: 35})
	r.Terms(2, 27, []Term{{Name: "--workers N", Text: "files hashed in parallel, 1-64 (default 4; use 1 on a spinning disk)"}})
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if lines[0] != "  --workers N" {
		t.Errorf("first line %q, want the name alone", lines[0])
	}
	for _, l := range lines {
		if len([]rune(l)) >= 35 {
			t.Errorf("line %q is not within 35 columns", l)
		}
	}
}

// TestGroups: rows under their group names, the columns lined up across groups, and every attention note in one
// column, the group's with its rows'.
func TestGroups(t *testing.T) {
	r, b := plainView()
	r.Groups([]TableGroup{
		{Name: "bank", Rows: []TableRow{{Name: "*DailyStatement*", Cells: []string{"daily", "7y", "212 files"}},
			{Name: "*", Cells: []string{"financial", "7y", "1 file"}}}},
		{Name: "scans/old ", Attention: "no such directory", Rows: []TableRow{{Name: "*",
			Cells: []string{"bills", "no value", "38 files"}, Attention: "needs a retention"}}},
	}, false, false, true)
	want := "" +
		"  bank\n" +
		"    *DailyStatement*   daily       7y         212 files\n" +
		"    *                  financial   7y            1 file\n" +
		"  scans/old\\x20                                           [!] no such directory\n" +
		"    *                  bills       no value    38 files   [!] needs a retention\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// TestTableState: a row's state is a plain word at the end of its line, before its attention note.
func TestTableState(t *testing.T) {
	r, b := plainView()
	r.Groups([]TableGroup{{Name: "bank", Rows: []TableRow{
		{Name: "d70", Cells: []string{"*Statement*", "statements", "7y"}, State: "disabled"},
		{Name: "8c8", Cells: []string{"*", "tax"}, State: "disabled", Attention: "needs a retention"},
		{Name: "fd3", Cells: []string{"*bank*", "banking", "7y"}}}}})
	want := "" +
		"  bank\n" +
		"    d70   *Statement*   statements   7y   disabled\n" +
		"    8c8   *             tax               disabled   [!] needs a retention\n" +
		"    fd3   *bank*        banking      7y\n"
	if got := b.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestHeadedTable: a table under a section, indented by four, below its dimmed headers, the columns lined up with
// them; a column with no header has none.
func TestHeadedTable(t *testing.T) {
	r, b := plainView()
	r.HeadedTable([]string{"directory", "pattern", "policy"}, []TableRow{
		{Name: "bank", Cells: []string{"*DailyStatement*", "daily-statements", "2 files", "1 needs a file_date"}},
		{Name: "personal/home/electric", Cells: []string{"*", "bills", "1 file"}},
	}, false, false, true)
	want := "" +
		"    directory                pattern            policy\n" +
		"    bank                     *DailyStatement*   daily-statements   2 files   1 needs a file_date\n" +
		"    personal/home/electric   *                  bills               1 file\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// A header over groups of columns lines up with the first column of its group.
func TestFilesOver(t *testing.T) {
	r, b := plainView()
	r.Files(FileList{
		Columns: []Column{{Header: "was"}, {Header: "now"}, {Header: "was"}, {Header: "now"}},
		Over:    []Over{{Header: "file_date", Columns: 2}, {Header: "retention", Columns: 2}},
		Rows: []FileRow{{Root: "/r", Rel: "lunch.pdf", Cells: []string{"2024-03-02", "2024-03-31", "bills (7y)", "7y"},
			Note: "(set by rule *.pdf)"}},
	})
	want := "    file_date                 retention\n" +
		"    was          now          was          now\n" +
		"    2024-03-02   2024-03-31   bills (7y)   7y    /r/lunch.pdf   (set by rule *.pdf)\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// TestTableBelow: facts, then lines that need attention, go under their row, two further in, and the columns stay
// lined up.
func TestTableBelow(t *testing.T) {
	r, b := plainView()
	r.Table([]TableRow{
		{Name: "bills/index.html", Cells: []string{"214 files", "9 tags"}},
		{Name: "records/tags.html", Cells: []string{"88 files", "4 tags"}, Attention: "not up to date",
			Notes: []string{"in the synced directory ~/Sync, with desktop (this device) and laptop"},
			Below: []string{".tags/sender.html was changed since Filo wrote it: not replaced"}},
	}, true)
	want := "  bills/index.html    214 files   9 tags\n" +
		"  records/tags.html    88 files   4 tags   [!] not up to date\n" +
		"    - in the synced directory ~/Sync, with desktop (this device) and laptop\n" +
		"    [!] .tags/sender.html was changed since Filo wrote it: not replaced\n"
	if got := b.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestTableIndent: a row further in keeps the columns lined up with the rest (filo tags, a list key's values).
func TestTableIndent(t *testing.T) {
	r, b := plainView()
	r.Table([]TableRow{
		{Name: "urgent", Cells: []string{"", "1 file"}},
		{Name: "invoice", Cells: []string{"string . 180 values", "180 files"}},
		{Name: "type", Cells: []string{"list"}},
		{Indent: 2, Name: "type:statement", Cells: []string{"", "0 files"}, Notes: []string{"allowed"}},
	}, false, true)
	want := "  urgent                                      1 file\n" +
		"  invoice            string . 180 values   180 files\n" +
		"  type               list\n" +
		"    type:statement                           0 files\n" +
		"      - allowed\n"
	if got := b.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestRange(t *testing.T) {
	plain, _ := plainView()
	term, _ := termView(80, true)
	if got := plain.Range("2024-01-04", "2026-11-30"); got != "2024-01-04 ... 2026-11-30" {
		t.Errorf("plain: %q", got)
	}
	if got := term.Range("2024-01-04", "2026-11-30"); got != "2024-01-04 … 2026-11-30" {
		t.Errorf("terminal: %q", got)
	}
}

// TestReasonPaths: a path in a reason is shown as lists show paths, relative to the heading's root if it is in it,
// else in full, and escaped as a name; the text around it is shown as it is.
func TestReasonPaths(t *testing.T) {
	tests := []struct {
		name   string
		reason Reason
		want   string
	}{
		{"in the heading's root", Says("the copy kept, ").Path("/data", "a /data/b.txt").Text(", changed"),
			"the copy kept, a /data/b.txt, changed"},
		{"in another root", Says("now ").Path("/other", "x"), "now /other/x"},
		{"the root itself", Says("changed (").Path("/data", ".").Text(")"), "changed (/data)"},
		{"in no root", Says("now ").Path("", "/mnt/x"), "now /mnt/x"},
		{"a trailing space shows", Says("kept ").Path("/data", "b "), `kept b\x20`},
		{"a control character is escaped", Says("kept ").Path("/data", "b\nc"), `kept b\nc`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, b := plainView()
			r.Heading("H", Where{Roots: []string{"/data"}})
			b.Reset()
			r.Problems("Skipped", Attention, []Problem{{Reason: tt.reason}})
			if want := "Skipped\n  [!] " + tt.want + "\n"; b.String() != want {
				t.Errorf("got %q, want %q", b.String(), want)
			}
			b.Reset()
			r.ResultFile(Done, "kept", "/data", "f", tt.reason)
			if want := "        [ok] kept f: " + tt.want + "\n"; b.String() != want {
				t.Errorf("ResultFile: got %q, want %q", b.String(), want)
			}
		})
	}
}

// TestReasonPathsCollapse: rows refused for the same text about different paths are different reasons, so they do
// not collapse into one line; the same text about the same path does.
func TestReasonPathsCollapse(t *testing.T) {
	r, b := plainView()
	var ps []Problem
	for i := range 11 {
		ps = append(ps, Problem{Line: i + 2, Reason: Says("moved to ").Path("/data", "x")})
		ps = append(ps, Problem{Line: i + 20, Reason: Says("moved to ").Path("/data", "y"+strconv.Itoa(i))})
	}
	r.Problems("Refused", Refused, ps)
	if got := strings.Count(b.String(), "\n"); got != 1+1+11 {
		t.Errorf("%d lines, want a title, one collapsed line and 11 single ones:\n%s", got, b.String())
	}
	if !strings.Contains(b.String(), "lines 2-12   11 rows   moved to /data/x\n") {
		t.Errorf("no collapsed line:\n%s", b.String())
	}
}

// TestResultWhy: a select-mode result with its reason shows the reason's paths as lists show them.
func TestResultWhy(t *testing.T) {
	r, b := plainView()
	r.Heading("H", Where{Roots: []string{"/data"}})
	b.Reset()
	r.ResultWhy(Attention, "not deleted", Says("a directory on its path changed (").Path("/data", "a /data/b").Text(")"))
	if want := "        [!] not deleted: a directory on its path changed (a /data/b)\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}
