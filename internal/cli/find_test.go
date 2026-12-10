package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// newFindTest is a register of one root holding bills, a note, an empty file and a symlink, each file modified on a
// day of its own so the dates in the output are fixed.
func newFindTest(t *testing.T) *cliTest {
	t.Helper()
	ct := newCLITest(t)
	setNow(t, time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local))
	files := []struct {
		rel, content string
		day          int
	}{
		{"received/2026/10/2026-10-03 Acme Energy Bill.pdf", "october bill", 3},
		{"received/2026/09/2026-09-02 Acme Energy Bill.pdf", "september bill", 2},
		{"house/energy performance certificate.pdf", "certificate", 14},
		{"notes/ideas.txt", "ideas", 20},
		{"notes/empty.txt", "", 21},
	}
	for _, f := range files {
		ct.write(f.rel, f.content)
		day := time.Date(2026, 10, f.day, 12, 0, 0, 0, time.Local)
		if err := os.Chtimes(ct.in(f.rel), day, day); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("ideas.txt", ct.in("notes/gas link.txt")); err != nil {
		t.Fatal(err)
	}
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	return ct
}

// TestFindGolden: filo find's whole output in a terminal (docs/design/finding-files.md): the scan's block, then
// every file found by root and path with its date and size; a DIR; nothing found; --no-scan; several roots.
func TestFindGolden(t *testing.T) {
	ct := newFindTest(t)
	filo, in := ct.filo, ct.in
	var out strings.Builder
	step := func(title string, args ...string) {
		t.Helper()
		out.WriteString("$ filo " + title + "\n" + filo(ExitOK, "", true, args...).stdout + "\n")
	}
	step("find --name '*energy*'", "find", "--name", "*energy*")
	step("find received", "find", in("received"))
	step("find --name '*gaz*'", "find", "--name", "*gaz*")
	step("find notes --no-scan", "find", in("notes"), "--no-scan")

	second := filepath.Join(ct.work, "archive")
	if err := os.MkdirAll(filepath.Join(second, "tax"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(second, "tax", "2018 return.pdf"), []byte("return"), 0o644); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2019, 4, 30, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(second, "tax", "2018 return.pdf"), day, day); err != nil {
		t.Fatal(err)
	}
	filo(ExitOK, "", false, "roots", "add", second)
	step("find --name '*.PDF' (two roots)", "find", "--name", "*.PDF", "--no-scan")

	got := strings.ReplaceAll(out.String(), ct.root, "<root>")
	got = strings.ReplaceAll(got, ct.work, "<work>")
	got = regexp.MustCompile(`as of the last scan, \d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllString(got,
		"as of the last scan, <time>")
	golden(t, "find.txt", ct.root, got)
}

// TestFindPiped: piped, one absolute path per line and nothing else on stdout, after a scan that finds a file saved
// since the last one (--no-scan does not); -0 writes the names as they are; a name escaping changed is said on stderr
// with exit 1; nothing found is no output, exit 0.
func TestFindPiped(t *testing.T) {
	ct := newFindTest(t)
	filo, in, contains, lacks := ct.filo, ct.in, ct.contains, ct.lacks
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\ngot  %q\nwant %q", what, got, want)
		}
	}
	check("--name, piped", filo(ExitOK, "", false, "find", "--name", "*ENERGY*").stdout, ""+
		in("house/energy performance certificate.pdf")+"\n"+
		in("received/2026/09/2026-09-02 Acme Energy Bill.pdf")+"\n"+
		in("received/2026/10/2026-10-03 Acme Energy Bill.pdf")+"\n")
	check("no --name: every file, not the symlink", filo(ExitOK, "", false, "find", in("notes")).stdout,
		in("notes/empty.txt")+"\n"+in("notes/ideas.txt")+"\n")
	check("nothing found", filo(ExitOK, "", false, "find", "--name", "*gaz*").stdout, "")

	// A scan first: a file saved since is found; with --no-scan, it is not, and nothing says so on stdout.
	ct.write("inbox/new gas bill.pdf", "new")
	check("--no-scan", filo(ExitOK, "", false, "find", "--name", "new*", "--no-scan").stdout, "")
	r := filo(ExitOK, "", false, "find", "--name", "new*")
	check("scan first", r.stdout, in("inbox/new gas bill.pdf")+"\n")
	check("scan first, stderr", r.stderr, "")

	// A name holding a newline or a backslash: escaped, said on stderr, exit 1; -0 gives it as it is.
	ct.write("odd/new\nline.txt", "x")
	ct.write(`odd/back\slash.txt`, "y")
	ct.write("odd/plain.txt", "z")
	r = filo(ExitError, "", false, "find", in("odd"))
	check("escaped", r.stdout, in(`odd/back\\slash.txt`)+"\n"+in(`odd/new\nline.txt`)+"\n"+in("odd/plain.txt")+"\n")
	contains("escaped, stderr", r.stderr, "filo: 2 names were escaped and will not match on disk; use -0")
	r = filo(ExitOK, "", false, "find", in("odd"), "-0")
	check("-0", r.stdout, in(`odd/back\slash.txt`)+"\x00"+in("odd/new\nline.txt")+"\x00"+in("odd/plain.txt")+"\x00")
	check("-0, stderr", r.stderr, "")
	r = filo(ExitError, "", false, "find", "--name", "new*line.txt")
	contains("one escaped", r.stderr, "filo: 1 name was escaped")

	// Missing files are not listed; a hard link is listed once, under its first path.
	if err := os.Remove(in("notes/ideas.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(in("notes/empty.txt"), in("notes/z link.txt")); err != nil {
		t.Fatal(err)
	}
	check("missing and hard link", filo(ExitOK, "", false, "find", in("notes")).stdout, in("notes/empty.txt")+"\n")
	out := filo(ExitOK, "", true, "find", in("notes"), "--no-scan").stdout
	contains("hard link noted", out, "notes/empty.txt   and 1 hard link, the same file")
	lacks("hard link noted", out, "z link.txt")
}

// TestFindRefusals: the usage errors, a DIR gone from the disk, and a root that fails to scan.
func TestFindRefusals(t *testing.T) {
	ct := newFindTest(t)
	filo, in, contains := ct.filo, ct.in, ct.contains
	if err := os.Symlink("notes", in("notes link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ct.root, ct.root+" link"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		term bool
		want string
	}{
		{[]string{"find", "-0"}, true, "-0 writes raw names for a pipe, such as xargs -0"},
		{[]string{"find", ct.work}, false, "is not inside a root"},
		{[]string{"find", in("notes/ideas.txt")}, false, "is a file: use filo info"},
		{[]string{"find", in("notes"), in("house")}, false, "find takes at most one DIR"},
		{[]string{"find", "--no-scan", "--workers", "2"}, false, "give one or the other"},
		{[]string{"find", "--workers", "0"}, false, "--workers must be between 1 and 64"},
		{[]string{"find", "--nope"}, false, ""},
		{[]string{"find", in("notes link")}, false, "is a symlink: give the directory it points to"},
		{[]string{"find", ct.root + " link"}, false, "is a symlink"},
	} {
		contains(strings.Join(tc.args, " "), filo(ExitUsage, "", tc.term, tc.args...).stderr, tc.want)
	}
	contains("-h", filo(ExitOK, "", false, "find", "-h").stdout, "filo find [DIR] [--name PATTERN]")
	contains("Unix-style -name", filo(ExitOK, "", false, "find", "-name", "ideas.txt").stdout, in("notes/ideas.txt"))

	// A missing file given as DIR is still a file; a directory gone from the disk is no error: its root is scanned,
	// so its files are found missing, and it holds none present.
	if err := os.Remove(in("notes/empty.txt")); err != nil {
		t.Fatal(err)
	}
	contains("missing file", filo(ExitUsage, "", false, "find", in("notes/empty.txt")).stderr, "is a file")
	r := filo(ExitError, "", false, "find", in("recieved")) // mistyped: never in the register
	contains("mistyped", r.stderr, in("recieved")+" is not in the register: it is not on the disk")
	if r.stdout != "" {
		t.Errorf("mistyped DIR listed:\n%s", r.stdout)
	}
	if err := os.RemoveAll(in("received")); err != nil {
		t.Fatal(err)
	}
	r = filo(ExitOK, "", true, "find", in("received"))
	contains("gone directory", r.stdout, "  - 3 missing", "missing   received/2026/10/2026-10-03 Acme Energy Bill.pdf",
		"Found   no files . "+ct.root+", under received/")

	// A root that cannot be scanned: nothing listed, exit 1, with --no-scan as the way on.
	second := filepath.Join(ct.work, "second")
	if err := os.MkdirAll(second, 0o755); err != nil {
		t.Fatal(err)
	}
	filo(ExitOK, "", false, "roots", "add", second)
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	r = filo(ExitError, "", false, "find", "--name", "*energy*")
	if r.stdout != "" {
		t.Errorf("piped, a failed scan listed:\n%s", r.stdout)
	}
	contains("failed root", r.stderr, "could not be scanned", "nothing listed: a root could not be scanned", "--no-scan")
	r = filo(ExitError, "", true, "find", "--name", "*energy*")
	contains("failed root, terminal", r.stdout, "not scanned: ")
	if strings.Contains(r.stdout, "Found") {
		t.Errorf("a failed scan listed:\n%s", r.stdout)
	}
	contains("failed root, --no-scan", filo(ExitOK, "", false, "find", "--name", "*performance*", "--no-scan").stdout,
		in("house/energy performance certificate.pdf"))
}

// TestFindTags: filo find --tag and --no-tag (docs/design/tags.md, "Finding by tag"): in a terminal each file's
// tags follow its path; piped, the list is paths only; a bad search is a usage error.
func TestFindTags(t *testing.T) {
	ct := newFindTest(t)
	filo, in := ct.filo, ct.in
	sep, oct := in("received/2026/09/2026-09-02 Acme Energy Bill.pdf"), in("received/2026/10/2026-10-03 Acme Energy Bill.pdf")
	filo(ExitOK, "", false, "tag", sep, oct, "sender:Acme Energy", "type:bill")
	filo(ExitOK, "", false, "tag", oct, "urgent")
	filo(ExitOK, "", false, "tag", in("house/energy performance certificate.pdf"), "project:house")
	var out strings.Builder
	step := func(title string, args ...string) {
		t.Helper()
		out.WriteString("$ filo " + title + "\n" + filo(ExitOK, "", true, args...).stdout + "\n")
	}
	step("find --tag 'sender:acme energy' --no-scan", "find", "--tag", "sender:acme energy", "--no-scan")
	step("find --tag type: --no-tag urgent --no-scan", "find", "--tag", "type:", "--no-tag", "urgent", "--no-scan")
	step("find --no-tag sender: --no-scan", "find", "--no-tag", "sender:", "--no-scan")
	step("find --name '*energy*' --tag 'project:*' --no-scan", "find", "--name", "*energy*", "--tag", "project:*",
		"--no-scan")
	step("find --tag type:invoice --no-scan", "find", "--tag", "type:invoice", "--no-scan")
	golden(t, "find-tags.txt", ct.root, regexp.MustCompile(`as of the last scan, \d{4}-\d\d-\d\d \d\d:\d\d`).
		ReplaceAllString(out.String(), "as of the last scan, <time>"))

	if got, want := filo(ExitOK, "", false, "find", "--tag", "urgent").stdout, oct+"\n"; got != want {
		t.Errorf("piped: %q, want %q", got, want)
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"find", "--tag", ""}, "--tag needs a tag, such as type:bill or type:"},
		{[]string{"find", "--no-tag", "a;b"}, `--no-tag "a;b": a tag cannot hold ";"`},
	} {
		ct.contains(strings.Join(tt.args, " "), filo(ExitUsage, "", false, tt.args...).stderr, tt.want)
	}
}

// TestFindCovers: filo find --covers (docs/design/covers.md, scenarios C1 to C4): the files whose cover shares a day
// with WHEN, open ends included; with none; with no end; that include today; with --name both must hold; nothing
// found by dates gives the Next line about them. A WHEN that does not parse, an empty one, --no-covers (gone from
// find) and the words given to filo file set are refused.
func TestFindCovers(t *testing.T) {
	ct := newFindTest(t)
	setNow(t, time.Date(2026, 10, 20, 12, 0, 0, 0, time.Local))
	filo, in := ct.filo, ct.in
	sep, oct := in("received/2026/09/2026-09-02 Acme Energy Bill.pdf"), in("received/2026/10/2026-10-03 Acme Energy Bill.pdf")
	filo(ExitOK, "", false, "file", "set", sep, "--covers", "2026-09")
	filo(ExitOK, "", false, "file", "set", oct, "--covers", "2026-10")
	filo(ExitOK, "", false, "file", "set", in("house/energy performance certificate.pdf"), "--covers", "2026-10-14..")
	var out strings.Builder
	step := func(title string, args ...string) {
		t.Helper()
		out.WriteString("$ filo " + title + "\n" + filo(ExitOK, "", true, args...).stdout + "\n")
	}
	step("find --covers 2026-10 --no-scan", "find", "--covers", "2026-10", "--no-scan")
	step("find --covers 2026-09-30..2026-10-01 --name '*bill*' --no-scan", "find", "--covers",
		"2026-09-30..2026-10-01", "--name", "*bill*", "--no-scan")
	step("find --covers none --no-scan", "find", "--covers", "none", "--no-scan")
	step("find --covers open --no-scan", "find", "--covers", "open", "--no-scan")
	step("find --covers today --no-scan (2026-10-20)", "find", "--covers", "today", "--no-scan")
	step("find --covers open --name '*bill*' --no-scan", "find", "--covers", "open", "--name", "*bill*", "--no-scan")
	step("find --covers 2025 --no-scan", "find", "--covers", "2025", "--no-scan")
	golden(t, "find-covers.txt", ct.root, regexp.MustCompile(`as of the last scan, \d{4}-\d\d-\d\d \d\d:\d\d`).
		ReplaceAllString(out.String(), "as of the last scan, <time>"))

	if got, want := filo(ExitOK, "", false, "find", "--covers", "2027").stdout,
		in("house/energy performance certificate.pdf")+"\n"; got != want {
		t.Errorf("piped, an open end: %q, want %q", got, want)
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"find", "--covers", "10/2026"}, `--covers: "10/2026" is not a cover: use a day 2026-10-03`},
		{[]string{"find", "--covers", " "}, "--covers needs dates, such as 2026-03 or 2026-03-15, or today, open or none"},
		{[]string{"find", "--covers", "opne"}, `--covers: "opne" is not a cover: use a day 2026-10-03, a month ` +
			`2026-10, a year 2026, or two of them joined by .., as 2026-04-06..2027-04-05; or a word: today, open or none`},
		{[]string{"find", "--no-covers"}, "flag provided but not defined: -no-covers"},
	} {
		ct.contains(strings.Join(tt.args, " "), filo(ExitUsage, "", false, tt.args...).stderr, tt.want)
	}
	for _, word := range []string{"today", "open", "none"} {
		ct.contains("file set --covers "+word, filo(ExitUsage, "", false, "file", "set", oct, "--covers", word).stderr,
			`"`+word+`" is not a cover`)
	}
	ct.contains("file set left the cover", filo(ExitOK, "", false, "file", "get", oct, "--covers").stdout, "2026-10")
}
