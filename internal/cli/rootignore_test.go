package cli

import (
	"strings"
	"testing"
)

// TestRootsIgnoreGolden: filo roots ignore and include, their whole plain output: the warning when work would be
// lost (no terminal, dry run, declined, yes), no question otherwise, the notes about overlapping entries, an entry
// already in the list or not in it, and the list in filo roots.
func TestRootsIgnoreGolden(t *testing.T) {
	ct := newCLITest(t)
	ct.write("Projects/old-vm/disk.img", "disk")
	ct.write("Projects/old-vm/notes.txt", "notes")
	ct.write("Projects/old-vm/sub/s.txt", "s")
	ct.write("Projects/x/bin/tool", "tool")
	ct.write("bin/b", "b")
	ct.write("a.txt", "a")
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	ct.filo(ExitOK, "", false, "file", "set", ct.in("Projects/old-vm/disk.img"), "--file-date", "2024-01-31",
		"--retention", "7y")
	ct.filo(ExitOK, "", false, "tag", ct.in("Projects/old-vm/notes.txt"), "vm")
	ct.filo(ExitOK, "", false, "tag", ct.in("Projects/old-vm/disk.img"), "vm", "big")

	var out strings.Builder
	step := func(code int, stdin string, terminal bool, title string, args ...string) {
		t.Helper()
		r := ct.filo(code, stdin, terminal, args...)
		out.WriteString("$ filo " + title + "\n" + r.stdout + r.stderr + "\n")
	}
	root := ct.root
	step(ExitOK, "", false, "roots ignore ROOT Projects/old-vm (no terminal)", "roots", "ignore", root, "Projects/old-vm")
	step(ExitOK, "", false, "roots ignore ROOT Projects/old-vm --dry-run", "roots", "ignore", root, "Projects/old-vm",
		"--dry-run")
	step(ExitOK, "n\n", true, "roots ignore ROOT Projects/old-vm (declined)", "roots", "ignore", root, "Projects/old-vm")
	ct.contains("declined: still registered", ct.filo(ExitOK, "", false, "info", ct.in("Projects/old-vm/notes.txt")).stdout,
		"vm")
	step(ExitOK, "y\n", true, "roots ignore ROOT Projects/old-vm (yes)", "roots", "ignore", root, "Projects/old-vm")
	step(ExitOK, "", false, "roots ignore ROOT Projects/old-vm/sub (inside)", "roots", "ignore", root,
		"Projects/old-vm/sub")
	step(ExitOK, "", false, "roots ignore ROOT Projects/old-vm (already)", "roots", "ignore", root, "Projects/old-vm")
	step(ExitOK, "", false, "roots ignore ROOT Projects/x/bin (no work)", "roots", "ignore", root, "Projects/x/bin")
	step(ExitOK, "", false, "roots ignore ROOT bin --dry-run (no work)", "roots", "ignore", root, "bin", "--dry-run")
	step(ExitOK, "", false, "roots ignore ROOT bin (covers)", "roots", "ignore", root, "bin")
	ct.contains("listed", ct.filo(ExitOK, "", false, "roots").stdout,
		"ignoring Projects/old-vm, Projects/old-vm/sub, Projects/x/bin, bin")
	step(ExitOK, "", false, "roots include ROOT Projects/old-vm/sub (still ignored)", "roots", "include", root,
		"Projects/old-vm/sub")
	step(ExitOK, "", false, "roots include ROOT Projects/old-vm", "roots", "include", root, "Projects/old-vm")
	step(ExitOK, "", false, "roots include ROOT nothing (not in the list)", "roots", "include", root, "nothing")
	golden(t, "roots-ignore.txt", ct.root, out.String())

	for _, rel := range []string{"Projects/old-vm/disk.img", "Projects/x/bin/tool", "bin/b"} {
		if !ct.exists(rel) {
			t.Errorf("roots ignore touched %s", rel)
		}
	}
	// Included again, the files come back new at the next scan: their work is gone. bin stays ignored.
	ct.filo(ExitOK, "", false, "scan")
	ct.contains("back as new", ct.filo(ExitOK, "", false, "info", ct.in("Projects/old-vm/disk.img")).stdout,
		"needs a retention")
	ct.lacks("tags gone", ct.filo(ExitOK, "", false, "tags").stdout, "vm")
	ct.filo(ExitError, "", false, "info", ct.in("bin/b"))
}

// TestRootsIgnoreScanAndRefusals: an ignored path is not registered by a scan, a wildcard entry covers what it
// matches; an entry covering a tag index's directory is refused until the index is removed, one below it is
// allowed; a directory inside a root, a bad entry and missing arguments are refused.
func TestRootsIgnoreScanAndRefusals(t *testing.T) {
	ct := newCLITest(t)
	ct.write("Photos/2001/a.jpg", "a")
	ct.write("Photos/2019/b.jpg", "b")
	ct.write("Photos/2020/c.jpg", "c")
	ct.write("Docs/old/d.txt", "d")
	ct.write("Docs/e.txt", "e")
	root := ct.root
	ct.filo(ExitOK, "", false, "roots", "add", root)

	ct.contains("wildcard", ct.filo(ExitOK, "", false, "roots", "ignore", root, "Photos/20[01]?").stdout,
		"2 files removed from Filo")
	ct.filo(ExitOK, "", false, "scan")
	ct.filo(ExitError, "", false, "info", ct.in("Photos/2001/a.jpg"))
	ct.filo(ExitOK, "", false, "info", ct.in("Photos/2020/c.jpg"))

	ct.filo(ExitOK, "", false, "indexes", "add", ct.in("Docs"))
	ct.contains("index covered", ct.filo(ExitError, "", false, "roots", "ignore", root, "Docs", "-y").stderr,
		"Docs covers the directory of a tag index (Docs/index.html): filo indexes remove "+ct.in("Docs")+
			" removes it first")
	ct.contains("below an index", ct.filo(ExitOK, "", false, "roots", "ignore", root, "Docs/old").stdout,
		"Ignored")
	ct.filo(ExitOK, "", false, "indexes", "remove", ct.in("Docs"), "-y")
	ct.filo(ExitOK, "", false, "roots", "ignore", root, "Docs", "-y")

	ct.contains("inside a root", ct.filo(ExitError, "", false, "roots", "ignore", ct.in("Docs"), "x").stderr,
		ct.in("Docs")+" is inside the root "+root+", not a root itself: filo roots ignore takes a root")
	ct.contains("bad entry", ct.filo(ExitUsage, "", false, "roots", "ignore", root, "a/../b").stderr,
		"a path cannot hold . or ..")
	ct.contains("absolute entry", ct.filo(ExitUsage, "", false, "roots", "ignore", root, "/etc").stderr,
		"cannot start with /")
	ct.contains("usage ignore", ct.filo(ExitUsage, "", false, "roots", "ignore", root).stderr,
		"roots ignore takes a ROOT and an ENTRY")
	ct.contains("usage include", ct.filo(ExitUsage, "", false, "roots", "include", root).stderr,
		"roots include takes a ROOT and an ENTRY")
	ct.contains("not a root", ct.filo(ExitError, "", false, "roots", "include", ct.work, "x").stderr, "is not a root")
}
