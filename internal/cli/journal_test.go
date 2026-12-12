package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
)

// copyFilo is the sync service between two test trees: every file of from's DIR/.filo copied into to's, unless what
// is there is newer (the same journal with more lines).
func copyFilo(t *testing.T, from, to *cliTest, dir string) {
	t.Helper()
	src, dst := from.in(dir+"/.filo"), to.in(dir+"/.filo")
	if err := os.MkdirAll(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	des, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		b, err := os.ReadFile(filepath.Join(src, de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		// A journal the destination has more of (its device wrote on there) is newer: the sync keeps it.
		if have, err := os.ReadFile(filepath.Join(dst, de.Name())); err == nil && len(have) > len(b) &&
			bytes.HasPrefix(have, b) {
			continue
		}
		if err := os.WriteFile(filepath.Join(dst, de.Name()), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestJournalMarkJoinTrustRetire(t *testing.T) {
	a, b := newCLITest(t), newCLITest(t)
	a.write("Sync/x.txt", "x")
	b.write("Sync/keep.txt", "k")
	a.filo(0, "", false, "device", "name", "laptop")
	b.filo(0, "", false, "device", "name", "desktop")
	a.filo(0, "", false, "roots", "add", a.root)
	b.filo(0, "", false, "roots", "add", b.root)

	out := a.filo(0, "", false, "journal", "add", a.in("Sync")).stdout
	a.contains("mark", out, "Synced directory marked", "which scans skip", "with its hidden .filo directory",
		"filo indexes add DIR browses its files by tag on every device")
	a.filo(1, "", false, "journal", "add", a.in("Sync")) // joined already
	a.contains("alone in the journal", a.filo(0, "", false, "journal").stdout, "laptop", "this device",
		"Next: once the sync service has copied "+a.in("Sync")+" (with its hidden .filo directory), filo journal "+
			"add "+a.in("Sync")+" on each other device joins it")

	copyFilo(t, a, b, "Sync")
	out = b.filo(0, "", false, "scan").stdout
	b.contains("scan", out, "Synced   1 mark found", "Next: filo journal")
	out = b.filo(0, "", false, "journal").stdout
	b.contains("synced", out, "a synced directory this device has not joined", "filo journal add",
		"Next: filo journal add "+b.in("Sync")+" joins the journal found there")

	// No terminal, no -y: the join is shown, nothing done.
	out = b.filo(0, "", false, "journal", "add", b.in("Sync")).stdout
	b.contains("join shown", out, "Join", "marked by laptop", "Devices sharing decisions there", "laptop",
		"Compare each fingerprint", "Nothing changed: there is no terminal")
	out = b.filo(0, "y\n", true, "journal", "add", b.in("Sync")).stdout
	b.contains("joined", out, "Trust these devices and share decisions in", "Joined", "1 device trusted")
	out = b.filo(0, "", false, "journal").stdout
	b.contains("devices", out, "laptop", "trusted", "desktop", "this device")

	// Back on a: desktop is seen, not trusted, until trusted.
	copyFilo(t, b, a, "Sync")
	out = a.filo(0, "", false, "scan").stdout
	a.contains("a's scan", out, "1 device not trusted")
	out = a.filo(0, "", false, "journal").stdout
	a.contains("a's synced", out, "desktop", "is not trusted: filo journal trust desktop",
		"Next: filo journal trust desktop "+a.in("Sync")+", once its fingerprint matches filo device on that device")
	out = a.filo(0, "y\n", true, "journal", "trust", "desktop").stdout
	a.contains("trust", out, "fingerprint", "Trust desktop in "+a.in("Sync")+"?", "Trusted   desktop . in "+a.in("Sync"))
	out = a.filo(0, "", false, "journal", a.in("Sync")).stdout
	a.contains("devices after trusting", out, "desktop", "trusted")
	a.contains("report", a.filo(0, "", false, "report").stdout, "Synced   1 joined", "no problems")
	a.lacks("devices after trusting", out, "not trusted", "Next:")
	a.filo(1, "", false, "journal", "trust", "desktop") // trusted already
	a.filo(1, "", false, "journal", "trust", "nobody")  // no such device
	a.contains("retire itself", a.filo(1, "", false, "journal", "retire", "laptop").stderr,
		"this device cannot retire itself: retire it from another device\n")

	out = a.filo(0, "", false, "journal", "retire", "desktop", "-y").stdout
	a.contains("retire", out, "Retired   desktop")
	out = a.filo(0, "", false, "journal").stdout
	a.contains("after retiring", out, "retired by laptop")

	// b reads its retirement and stops writing there.
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out = b.filo(0, "", false, "journal").stdout
	b.contains("b retired", out, "retired this device here")

	// Leaving.
	out = b.filo(0, "", false, "journal", "remove", b.in("Sync"), "-y").stdout
	b.contains("leave", out, "Left")
	if !b.exists("Sync/keep.txt") || !b.exists("Sync/.filo/mark") {
		t.Fatal("leaving changed the directory")
	}
}

func TestJournalIgnoreAndRefusals(t *testing.T) {
	a, b := newCLITest(t), newCLITest(t)
	a.write("Sync/x.txt", "x")
	b.write("Sync/y.txt", "y")
	a.filo(0, "", false, "roots", "add", a.root)
	b.filo(0, "", false, "roots", "add", b.root)
	a.filo(0, "", false, "journal", "add", a.in("Sync"))
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out := b.filo(0, "", false, "journal", "ignore", b.in("Sync")).stdout
	b.contains("ignore", out, "Ignored", "no longer reported")
	out = b.filo(0, "", false, "scan").stdout
	b.lacks("scan after ignoring", out, "mark found")
	b.filo(1, "", false, "journal", "add", b.in("Sync")) // ignored: remove it first
	b.contains("dry run", b.filo(0, "", false, "journal", "remove", b.in("Sync"), "--dry-run").stdout,
		"Forget that it is ignored", "Dry run: nothing changed.")
	b.lacks("scan after the dry run", b.filo(0, "", false, "scan").stdout, "mark found")
	b.filo(0, "", false, "journal", "remove", b.in("Sync"))
	out = b.filo(0, "", false, "scan").stdout
	b.contains("scan after forgetting the ignore", out, "1 mark found")

	// Nesting, a directory outside every root, wrong arguments.
	a.write("Sync/inner/z.txt", "z")
	a.filo(1, "", false, "journal", "add", a.in("Sync/inner"))
	a.filo(1, "", false, "journal", "add", t.TempDir())
	a.filo(2, "", false, "journal", "add")
	a.filo(2, "", false, "journal", "ignore", a.in("Sync"), "-y")
	a.filo(2, "", false, "journal", "frobnicate", "x")
	a.filo(2, "", false, "journal", "trust")
}

func TestJournalFoundProblemSaysWhatToDo(t *testing.T) {
	a := newCLITest(t)
	a.write("Old/.filo/notes.txt", "from an old tool")
	a.write("Old/x.txt", "x")
	a.filo(0, "", false, "roots", "add", a.root)
	out := a.filo(0, "", false, "journal").stdout
	a.contains("found problem", out, "no mark Filo can read", "remove it if it is not a synced directory's")
	a.filo(1, "", false, "journal", "ignore", a.in("Old"))
}

// syncedPair is two registers sharing Sync, both trusting each other, each holding files (rel under Sync: content).
func syncedPair(t *testing.T, files map[string]string) (a, b *cliTest) {
	t.Helper()
	a, b = newCLITest(t), newCLITest(t)
	for rel, c := range files {
		a.write("Sync/"+rel, c)
		b.write("Sync/"+rel, c)
	}
	a.filo(0, "", false, "device", "name", "laptop")
	b.filo(0, "", false, "device", "name", "desktop")
	a.filo(0, "", false, "roots", "add", a.root)
	b.filo(0, "", false, "roots", "add", b.root)
	a.filo(0, "", false, "journal", "add", a.in("Sync"))
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "journal", "add", b.in("Sync"), "-y")
	copyFilo(t, b, a, "Sync")
	a.filo(0, "", false, "journal", "trust", "desktop", "-y")
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	return a, b
}

func TestDecisionsAreSharedThroughTheCommands(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"bills/gas.pdf": "gas", "x.pdf": "x"})
	a.filo(0, "", false, "file", "set", a.in("Sync/bills/gas.pdf"), "--file-date", "2026-01-01", "--retention", "7y")
	a.filo(0, "", false, "tag", a.in("Sync/bills/gas.pdf"), "sender:Acme Energy")
	copyFilo(t, a, b, "Sync")
	out := b.filo(0, "", false, "info", b.in("Sync/bills/gas.pdf")).stdout
	b.contains("b's show", out, "7y", "2026-01-01", "sender:Acme Energy", "Shared", "from laptop")
	if strings.Count(out, "sender:Acme Energy") != 2 { // once under Tags, once under Shared
		t.Errorf("the shared tag is not shown once under Shared:\n%s", out)
	}

	// A conflict: each sets x.pdf otherwise before seeing the other.
	a.filo(0, "", false, "file", "set", a.in("Sync/x.pdf"), "--file-date", "2026-01-01", "--retention", "2020-02-02")
	b.filo(0, "", false, "file", "set", b.in("Sync/x.pdf"), "--file-date", "2026-01-01", "--retention", "forever")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	out = a.filo(0, "", false, "scan").stdout
	a.contains("a's scan", out, "1 decision in conflict")
	out = a.filo(0, "", false, "info", a.in("Sync/x.pdf")).stdout
	a.contains("a's show of the conflict", out, "forever", "in conflict", "devices disagree")
	csv := filepath.Join(a.work, "all.csv")
	a.filo(0, "", false, "export", "-o", csv)
	a.contains("a's export", string(mustRead(t, csv)), "\nretention,\"=HYPERLINK(", ",forever,", ",forever,")
	out = a.filo(0, "", false, "report").stdout
	a.contains("a's report", out, "1 decision in conflict")
	// A new decision resolves it.
	a.filo(0, "", false, "file", "set", a.in("Sync/x.pdf"), "--retention", "3y", "-y")
	copyFilo(t, a, b, "Sync")
	out = b.filo(0, "", false, "info", b.in("Sync/x.pdf")).stdout
	b.contains("b after resolving", out, "3y")
	b.lacks("b after resolving", out, "in conflict")
}

// TestJournalIndexIsWrittenByEveryDevice: an index added on one device is written by every device that shares the
// synced directory, each from its own register (docs/design/tag-index-pages.md, "A tag index in a synced
// directory"); there is no take.
func TestJournalIndexIsWrittenByEveryDevice(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"bills/gas.pdf": "gas"})
	a.filo(0, "", false, "tag", a.in("Sync/bills/gas.pdf"), "type:bill")
	a.filo(0, "", false, "indexes", "add", a.in("Sync"))
	if !a.exists("Sync/index.html") {
		t.Fatal("a did not write its index")
	}
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan") // takes in the index and the tag: the register changed, so b writes the pages
	if !b.exists("Sync/index.html") {
		t.Fatal("b did not write the index a added")
	}
	page := string(mustRead(t, b.in("Sync/index.html")))
	b.contains("b's page", page, "type", "bill")
	b.filo(0, "", false, "indexes", "refresh", b.in("Sync"))
	b.filo(2, "", false, "indexes", "take", b.in("Sync"))
}

// copyIndex copies the pages of the index NAME in dir from one device's tree to the other's, as the sync service
// does: NAME.html and everything in .NAME/, replacing what is there.
func copyIndex(t *testing.T, from, to *cliTest, dir, name string) {
	t.Helper()
	src := from.in(dir)
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel != name+".html" && rel != "."+name && !strings.HasPrefix(rel, "."+name+string(filepath.Separator)) {
			if d.IsDir() && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		dst := filepath.Join(to.in(dir), rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestJournalIndexPagesOfAnotherDevice: the pages another trusted device wrote, synced here, are replaced as this
// device's own, since its written file lists them; a file no device wrote, or one whose list is not here, is left alone and reported.
func TestJournalIndexPagesOfAnotherDevice(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"bills/gas.pdf": "gas", "bills/zap.pdf": "zap"})
	a.filo(0, "", false, "tag", a.in("Sync/bills/gas.pdf"), "type:bill")
	a.filo(0, "", false, "indexes", "add", a.in("Sync"))
	if !a.exists("Sync/.filo/written." + deviceOf(t, a.db)) {
		t.Fatal("a did not list the index files it wrote")
	}
	copyFilo(t, a, b, "Sync")
	copyIndex(t, a, b, "Sync", "index")
	r := b.filo(0, "", false, "scan") // takes in the index: writes it over a's pages, which a's list makes Filo's
	b.lacks("b's scan", r.stderr, "not brought up to date")
	b.filo(0, "", false, "tag", b.in("Sync/bills/zap.pdf"), "type:bill")
	page := string(mustRead(t, b.in("Sync/index.html")))
	b.contains("b's page", page, "gas.pdf", "zap.pdf")

	// b's pages synced to a: a replaces them in turn.
	copyFilo(t, b, a, "Sync")
	copyIndex(t, b, a, "Sync", "index")
	r = a.filo(0, "", false, "tag", a.in("Sync/bills/zap.pdf"), "sender:ZAP")
	a.lacks("a's tag", r.stderr, "not brought up to date")
	a.contains("a's page", string(mustRead(t, a.in("Sync/index.html"))), "sender")

	// Without b's list (an untrusted or retired device's counts for nothing), its pages are not Filo's on a.
	b.filo(0, "", false, "tag", b.in("Sync/bills/gas.pdf"), "urgent")
	copyIndex(t, b, a, "Sync", "index")
	if err := os.Remove(a.in("Sync/.filo/written." + deviceOf(t, b.db))); err != nil {
		t.Fatal(err)
	}
	r = a.filo(1, "", false, "indexes", "refresh", a.in("Sync"))
	a.contains("b's pages with no list", r.stdout, "not brought up to date")
}

func TestRulesAboveASyncedDirectory(t *testing.T) {
	a := newCLITest(t)
	a.write("Sync/bills/x.pdf", "x")
	a.write("other.txt", "o")
	a.filo(0, "", false, "roots", "add", a.root)
	a.filo(0, "", false, "retention", "add", "keep", "forever")
	a.filo(0, "", false, rule("add", a.root, "*.pdf", "keep")...)
	out := a.filo(0, "c\n", true, "journal", "add", a.in("Sync")).stdout
	a.contains("mark", out, "Rules above", "*.pdf", "outside it, which a move takes it from",
		"Copy it to the synced directory, move it there, or leave it?",
		"copied to")
	out = a.filo(0, "", false, "rules").stdout
	a.contains("rules", out, "covers synced directory", "Sync")
	// A rule added above it later: asked about too; -y-less without a terminal it is left, and said so.
	a.filo(0, "", false, "retention", "add", "short", "1y")
	out = a.filo(0, "", false, rule("add", a.root, "*.txt", "short")...).stdout
	a.contains("rules add above", out, "Rules above", "*.txt", "Left as they are")
}

func TestDisposeSaysWhereARetentionCameFromAndClosesTheFileElsewhere(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"old.pdf": "old"})
	a.filo(0, "", false, "file", "set", a.in("Sync/old.pdf"), "--retention", "2020-01-01")
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out := b.filo(0, "", false, "dispose", "-y").stdout
	b.contains("b's delete", out, "retention from laptop", "laptop last seen there", "in ")
	if b.exists("Sync/old.pdf") {
		t.Fatal("b did not delete it")
	}
	// The sync carries the delete to a; a's scan finds it missing, and b's fact closes it as deleted by Filo.
	copyFilo(t, b, a, "Sync")
	if err := os.Remove(a.in("Sync/old.pdf")); err != nil {
		t.Fatal(err)
	}
	a.filo(0, "", false, "scan")
	out = a.filo(0, "", false, "info", a.in("Sync/old.pdf")).stdout
	a.contains("a's show", out, "deleted")
	a.lacks("a's show", out, "missing since")
}

func TestNotSeenDeviceIsWarnedAboutOnce(t *testing.T) {
	a, _ := syncedPair(t, map[string]string{"x.pdf": "x"})
	setNow(t, time.Now().Add(40*24*time.Hour))
	r := a.filo(0, "n\n", true, "report")
	a.contains("warning", r.stderr, "desktop has not been seen in its synced directories for", "filo journal retire desktop")
	a.contains("question", r.stdout, "Retire desktop?")
	r = a.filo(0, "", false, "report")
	a.lacks("after no", r.stderr, "has not been seen")
	// A dry run warns, asks nothing and writes no snooze: the next run warns again.
	setNow(t, time.Now().Add(80*24*time.Hour))
	r = a.filo(0, "", true, "dispose", "--dry-run")
	a.contains("dry run warns", r.stderr, "desktop has not been seen")
	a.lacks("dry run asks nothing", r.stdout, "Retire desktop?")
	a.contains("not snoozed by the dry run", a.filo(0, "n\n", true, "report").stdout, "Retire desktop?")
	// Thirty days on, asked again; this time retired.
	setNow(t, time.Now().Add(120*24*time.Hour))
	r = a.filo(0, "y\n", true, "report")
	a.contains("retired", r.stdout, "desktop retired.")
	a.contains("devices", a.filo(0, "", false, "journal").stdout, "retired by laptop")
}

func TestUpdateSaysAMoveOutOfASyncedDirectoryIsADelete(t *testing.T) {
	a, _ := syncedPair(t, map[string]string{"x.pdf": "x"})
	a.write("Private/keep.txt", "k")
	a.filo(0, "", false, "scan")
	csv := filepath.Join(a.work, "all.csv")
	a.filo(0, "", false, "export", a.in("Sync"), "-o", csv)
	data := string(mustRead(t, csv))
	edited := strings.Replace(data, ","+a.in("Sync")+",", ","+a.in("Private")+",", 1)
	if edited == data {
		t.Fatalf("no row to edit:\n%s", data)
	}
	if err := os.WriteFile(csv, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	out := a.filo(0, "", false, "update", csv, "--dry-run").stdout
	a.contains("update", out, "1 file moves out of synced directory", "on the other devices that is a delete")
}

func TestJournalDevicesRestoreAndCompletion(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"x.pdf": "x"})
	_, cands := completeIn(b, "filo journal retire ", "")
	if len(cands) != 1 || strings.TrimSpace(cands[0]) != "laptop" {
		t.Fatalf("device names completed: %q", cands)
	}
	out := b.filo(0, "", false, "journal", "restore", "laptop").stdout
	b.contains("nothing to restore", out, "Nothing to restore")
	id := deviceLine(t, a.filo(0, "", false, "device").stdout, "ID")
	p := b.in("Sync/.filo/journal." + id)
	want := mustRead(t, p)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	out = b.filo(0, "", false, "journal", "restore", "laptop", "-y").stdout
	b.contains("restore", out, "Restored   laptop . 1 journal")
	if got := mustRead(t, p); !bytes.Equal(got, want) {
		t.Fatal("the journal written back is not the one lost")
	}
}

func TestRestoredRegisterIsAskedAbout(t *testing.T) {
	a, _ := syncedPair(t, map[string]string{"x.pdf": "x"})
	saved := mustRead(t, a.db)
	a.filo(0, "", false, "file", "set", a.in("Sync/x.pdf"), "--retention", "forever")
	// The register is restored from the copy taken before the set: its journal is ahead of it.
	for _, p := range []string{a.db + "-wal", a.db + "-shm"} {
		os.Remove(p)
	}
	if err := os.WriteFile(a.db, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(a.filo(0, "", false, "file", "get", a.in("Sync/x.pdf"), "--retention").stdout); got != "" {
		t.Fatalf("the restored register already has the retention: %q", got)
	}
	out := a.filo(0, "r\n", true, "report").stdout
	a.contains("question", out, "holds lines this register does not", "Was this register restored or copied, or decide later? [r/c/L]",
		"taken in")
	if got := strings.TrimSpace(a.filo(0, "", false, "file", "get", a.in("Sync/x.pdf"), "--retention").stdout); got != "forever" {
		t.Fatalf("after taking its lines in: retention %q", got)
	}
}

// TestRestoredRegisterTakesItsLinesIn: a register put back by a restore takes this device's newer journal lines in
// at its next run, without asking (no terminal, as from a timer), and only that once: the restored mark is cleared.
func TestRestoredRegisterTakesItsLinesIn(t *testing.T) {
	a, _ := syncedPair(t, map[string]string{"x.pdf": "x"})
	snaps, err := store.ListSnapshots(a.ctx, a.db)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("snapshots: %v, %v", snaps, err)
	}
	a.filo(0, "", false, "file", "set", a.in("Sync/x.pdf"), "--retention", "forever")
	r, err := store.PrepareRestore(a.ctx, a.db, snaps[0].Name, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(a.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	res := a.filo(0, "", false, "report")
	a.contains("taken in", res.stderr, "of this device's taken in", "the register was restored from a snapshot")
	if strings.Contains(res.stdout, "Was this register restored") {
		t.Error("asked whether the register was restored")
	}
	if got := strings.TrimSpace(a.filo(0, "", false, "file", "get", a.in("Sync/x.pdf"), "--retention").stdout); got != "forever" {
		t.Fatalf("after the restored register's first run: retention %q", got)
	}
	if res := a.filo(0, "", false, "report"); strings.Contains(res.stderr, "taken in") {
		t.Errorf("a second run took lines in again: %q", res.stderr)
	}
}

// TestRestoredRegisterTakesItsLinesInWhenItReadsThem: a synced directory not there at the first run after a restore
// keeps its restored mark, and the run that reads it again takes the lines in, still without asking.
func TestRestoredRegisterTakesItsLinesInWhenItReadsThem(t *testing.T) {
	a, _ := syncedPair(t, map[string]string{"x.pdf": "x"})
	snaps, err := store.ListSnapshots(a.ctx, a.db)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("snapshots: %v, %v", snaps, err)
	}
	a.filo(0, "", false, "file", "set", a.in("Sync/x.pdf"), "--retention", "forever")
	r, err := store.PrepareRestore(a.ctx, a.db, snaps[0].Name, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(a.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a.in("Sync"), a.in("Away")); err != nil {
		t.Fatal(err)
	}
	if res := a.filo(0, "", false, "journal"); strings.Contains(res.stderr, "taken in") {
		t.Fatalf("lines taken in from a directory not there: %q", res.stderr)
	}
	if err := os.Rename(a.in("Away"), a.in("Sync")); err != nil {
		t.Fatal(err)
	}
	res := a.filo(0, "", false, "report")
	a.contains("taken in", res.stderr, "of this device's taken in", "the register was restored from a snapshot")
	if got := strings.TrimSpace(a.filo(0, "", false, "file", "get", a.in("Sync/x.pdf"), "--retention").stdout); got != "forever" {
		t.Fatalf("once the directory is back: retention %q", got)
	}
}

// TestRestoredRegisterCannotTakeItsLinesIn: when a restored register's own newer lines cannot be taken in, it says
// so, clears the mark all the same and asks, as about any register whose journal is ahead of it.
func TestRestoredRegisterCannotTakeItsLinesIn(t *testing.T) {
	a, _ := syncedPair(t, map[string]string{"x.pdf": "x"})
	snaps, err := store.ListSnapshots(a.ctx, a.db)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("snapshots: %v, %v", snaps, err)
	}
	a.filo(0, "", false, "file", "set", a.in("Sync/x.pdf"), "--retention", "forever")
	r, err := store.PrepareRestore(a.ctx, a.db, snaps[0].Name, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(a.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	defer share.SetTakeOwnForTest(func(context.Context, *store.Store, store.SyncedDir, time.Time) (int, []next.Reason,
		error) {
		return 0, nil, errors.New("line 1 of this device's journal is not the register's")
	})()
	res := a.filo(0, "l\n", true, "report")
	a.contains("not taken in", res.stderr, "warning: ", "is not the register's")
	a.contains("asked", res.stdout, "Was this register restored or copied, or decide later? [r/c/L]")
	if res := a.filo(0, "", false, "report"); strings.Contains(res.stderr, "is not the register's") {
		t.Errorf("the mark was not cleared: %q", res.stderr)
	}
}

// TestJournalIndexRemoveListsOthersPages: filo indexes remove lists, before it asks, the pages another device wrote
// as well as this one's, and removes them all.
func TestJournalIndexRemoveListsOthersPages(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"bills/gas.pdf": "gas"})
	a.filo(0, "", false, "indexes", "add", a.in("Sync"))
	copyFilo(t, a, b, "Sync")
	copyIndex(t, a, b, "Sync", "index")
	b.filo(0, "", false, "scan")
	// a writes pages b has never written (a tag's), synced to b.
	a.filo(0, "", false, "tag", a.in("Sync/bills/gas.pdf"), "type:bill")
	copyFilo(t, a, b, "Sync")
	copyIndex(t, a, b, "Sync", "index")
	files := 0
	filepath.WalkDir(b.in("Sync/.index"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files++
		}
		return nil
	})
	r := b.filo(0, "", false, "indexes", "remove", b.in("Sync"), "-y")
	b.contains("remove", r.stdout, fmt.Sprintf("%d files", files+1), fmt.Sprintf(".index/      %d files: its pages", files))
	if b.exists("Sync/index.html") || b.exists("Sync/.index") {
		t.Errorf("left after remove:\n%s", r.stdout)
	}
}

// TestJournalIndexListing: filo indexes names the device that wrote an index's page as it is, and the synced
// directory it is in, with the devices sharing it.
func TestJournalIndexListing(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"bills/gas.pdf": "gas"})
	a.filo(0, "", false, "indexes", "add", a.in("Sync"))
	copyFilo(t, a, b, "Sync")
	copyIndex(t, a, b, "Sync", "index")
	b.filo(0, "", false, "tag", b.in("Sync/bills/gas.pdf"), "type:bill") // b writes the pages
	copyFilo(t, b, a, "Sync")
	copyIndex(t, b, a, "Sync", "index")
	out := a.filo(0, "", false, "indexes").stdout
	a.contains("a's indexes", out, " by desktop\n", "- in the synced directory ", ", with laptop (this device) and desktop\n")
	out = b.filo(0, "", false, "indexes").stdout
	b.lacks("b's indexes", out, " by ")
	b.contains("b's indexes", out, ", with desktop (this device) and laptop\n")
}

// TestJournalIndexRemovedElsewhere: an index removed on one device while the other has pages it wrote (rendered while
// out of contact) is kept there as removed, flagged, not refreshed, and filo indexes remove removes the pages; added
// again, it is kept again.
func TestJournalIndexRemovedElsewhere(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"bills/gas.pdf": "gas"})
	a.filo(0, "", false, "indexes", "add", a.in("Sync"))
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan") // b writes its own pages
	if !b.exists("Sync/index.html") {
		t.Fatal("b did not write the index")
	}
	a.filo(0, "", false, "indexes", "remove", a.in("Sync"), "-y")
	copyFilo(t, a, b, "Sync") // the removal, but b's pages are its own: not removed by the sync here
	out := b.filo(0, "", false, "indexes").stdout
	b.contains("b's indexes", out, "removed on laptop", "this device wrote are left: filo indexes remove removes them",
		"Next: filo indexes remove ")
	b.filo(1, "", false, "indexes", "refresh", b.in("Sync"))
	b.filo(0, "", false, "tag", b.in("Sync/bills/gas.pdf"), "sender:Quokka") // a change: the removed index is not written
	if string(mustRead(t, b.in("Sync/index.html"))) == "" {
		t.Fatal("the page went")
	}
	b.lacks("b's page", string(mustRead(t, b.in("Sync/index.html"))), "Quokka")

	// Added again: kept, its pages written over.
	b.filo(0, "", false, "indexes", "add", b.in("Sync"))
	b.contains("b's page added again", string(mustRead(t, b.in("Sync/index.html"))), "Quokka")
	b.lacks("b's indexes", b.filo(0, "", false, "indexes").stdout, "removed on")

	// Removed elsewhere again, then removed here: the pages go.
	copyFilo(t, b, a, "Sync")
	a.filo(0, "", false, "scan")
	a.filo(0, "", false, "indexes", "remove", a.in("Sync"), "-y")
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "indexes", "remove", b.in("Sync"), "-y")
	if b.exists("Sync/index.html") || b.exists("Sync/.index") {
		t.Fatal("filo indexes remove left the pages")
	}
	b.contains("b's indexes after remove", b.filo(0, "", false, "indexes").stdout, "none yet")
}

// TestDeviceArg: a device is named by its name in a suggested command, or by the start of its ID when another known
// device has the same name, which filo journal trust NAME would refuse as ambiguous.
func TestDeviceArg(t *testing.T) {
	a := store.KnownDevice{Dev: "aaaaaaaa1111", Name: "laptop"}
	b := store.KnownDevice{Dev: "bbbbbbbb2222", Name: "Laptop"}
	c := store.KnownDevice{Dev: "cccccccc3333", Name: "my pc"}
	for _, tc := range []struct {
		d    store.KnownDevice
		devs []store.KnownDevice
		want string
	}{
		{a, []store.KnownDevice{a, c}, "laptop"},
		{a, []store.KnownDevice{a, b, c}, "aaaaaaaa"},
		{c, []store.KnownDevice{a, b, c}, "'my pc'"},
	} {
		if got := deviceArg(tc.d, tc.devs); got != tc.want {
			t.Errorf("deviceArg(%s) = %q, want %q", tc.d.Name, got, tc.want)
		}
	}
}

// TestJournalUnknownWord: a word that is neither a journal subcommand nor a directory is a usage error.
func TestJournalUnknownWord(t *testing.T) {
	ct := newCLITest(t)
	ct.contains("unknown", ct.filo(ExitUsage, "", false, "journal", "trsut").stderr,
		`unknown journal command "trsut", and no directory of that name`)
}

// TestTrustPerJournalScenarios: the person's scenarios (docs/design/sharing.md, "Trust, per
// journal"): laptop and desktop are the person's, their-pc another person's, which shares only Family. (a) The
// person's two devices trust each other in each synced directory. (b1) Trusted on the laptop in Family, their-pc is
// trusted there on the desktop too, through the vouch, and nowhere else. (b2) Untrusted on the laptop, its later
// decisions are refused, on the desktop too, and it is no longer reported as waiting.
func TestTrustPerJournalScenarios(t *testing.T) {
	lap, desk, pc := newCLITest(t), newCLITest(t), newCLITest(t)
	for i, c := range []*cliTest{lap, desk, pc} {
		c.write("Family/photo.txt", "photo")
		c.write("Family/menu.txt", "menu")
		if i < 2 {
			c.write("Private/tax.txt", "tax")
		}
		c.filo(0, "", false, "device", "name", []string{"laptop", "desktop", "their-pc"}[i])
		c.filo(0, "", false, "roots", "add", c.root)
	}
	// (a) The laptop starts both journals, the desktop joins them, the laptop trusts it in each.
	lap.filo(0, "", false, "journal", "add", lap.in("Family"))
	lap.filo(0, "", false, "journal", "add", lap.in("Private"))
	for _, dir := range []string{"Family", "Private"} {
		copyFilo(t, lap, desk, dir)
		desk.filo(0, "", false, "scan")
		desk.filo(0, "", false, "journal", "add", desk.in(dir), "-y")
		copyFilo(t, desk, lap, dir)
		lap.filo(0, "", false, "scan")
		lap.contains("a: trust desktop in "+dir, lap.filo(0, "", false, "journal", "trust", "desktop", lap.in(dir),
			"-y").stdout, "Trusted   desktop . in "+lap.in(dir))
	}
	lap.contains("a: give the DIR", lap.filo(2, "", false, "journal", "untrust", "desktop").stderr,
		"desktop has a journal in 2 synced directories: give the DIR")
	// their-pc joins Family, trusting the laptop and the desktop there.
	copyFilo(t, lap, pc, "Family")
	pc.filo(0, "", false, "scan")
	pc.filo(0, "", false, "journal", "add", pc.in("Family"), "-y")
	copyFilo(t, pc, lap, "Family")
	lap.filo(0, "", false, "scan")
	lap.contains("b: waiting for a decision", lap.filo(0, "", false, "journal").stdout,
		"Next: filo journal trust their-pc")

	// (b1) The laptop trusts their-pc in Family; the desktop follows the vouch, in Family only.
	lap.filo(0, "", false, "journal", "trust", "their-pc", "-y")
	copyFilo(t, lap, desk, "Family")
	desk.filo(0, "", false, "scan")
	out := desk.filo(0, "", false, "journal").stdout
	desk.contains("b1: vouched for on the desktop", out, "trusted, vouched for by laptop")
	private := desk.filo(0, "", false, "journal", desk.in("Private")).stdout
	desk.lacks("b1: nothing in Private", private, "their-pc")
	// A tag their-pc makes in Family reaches the desktop.
	pc.filo(0, "", false, "tag", pc.in("Family/photo.txt"), "who:gran")
	copyFilo(t, pc, desk, "Family")
	desk.filo(0, "", false, "scan")
	desk.contains("b1: their decision taken in", desk.filo(0, "", false, "info", desk.in("Family/photo.txt")).stdout,
		"who:gran")

	// (b2) The laptop untrusts their-pc in Family: carried to the desktop; their later decisions are refused.
	copyFilo(t, pc, lap, "Family")
	lap.filo(0, "", false, "scan")
	lap.contains("b2: untrust", lap.filo(0, "", false, "journal", "untrust", "their-pc", "-y").stdout,
		"Untrusted   their-pc")
	copyFilo(t, lap, desk, "Family")
	desk.filo(0, "", false, "scan")
	desk.contains("b2: untrust followed on the desktop", desk.filo(0, "", false, "journal").stdout,
		"untrusted by laptop")
	pc.filo(0, "", false, "tag", pc.in("Family/menu.txt"), "who:aunt")
	for _, c := range []*cliTest{lap, desk} {
		copyFilo(t, pc, c, "Family")
		c.filo(0, "", false, "scan")
		c.lacks("b2: a later decision refused", c.filo(0, "", false, "info", c.in("Family/menu.txt")).stdout, "who:aunt")
		c.contains("b2: an earlier one stays", c.filo(0, "", false, "info", c.in("Family/photo.txt")).stdout, "who:gran")
		c.lacks("b2: not reported", c.filo(0, "", false, "journal").stdout, "is not trusted", "Next: filo journal trust")
	}
	// Trusted again on the laptop: the desktop follows, as the trust line comes from the device that untrusted it.
	lap.contains("trust again", lap.filo(0, "", false, "journal", "trust", "their-pc", "-y").stdout, "Trusted   their-pc")
	copyFilo(t, lap, desk, "Family")
	desk.filo(0, "", false, "scan")
	desk.contains("trusted again on the desktop", desk.filo(0, "", false, "journal").stdout, "their-pc",
		"trusted, vouched for by laptop")
}

// TestTagKeyDefinitionsThroughTheCommands: devices that deduce a key's type apart make it unknown, filo tags info
// says which device has which, and filo tags set settles it on both; a once key given two values on two devices is a
// conflict on the file; a key deduced on one device is held on the other (docs/design/sharing.md, tag key
// definitions).
func TestTagKeyDefinitionsThroughTheCommands(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"x.pdf": "x", "y.pdf": "y"})
	a.filo(0, "", false, "tag", a.in("Sync/x.pdf"), "code:2026-01-01", "sender:ZAP")
	b.filo(0, "", false, "tag", b.in("Sync/y.pdf"), "code:abc")
	b.filo(0, "", false, "tag", b.in("Sync/x.pdf"), "sender:Volta")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	out := a.filo(0, "", false, "tags", "info", "code:").stdout
	a.contains("a's tags info", out, "unknown", "devices disagree (", "laptop date", "desktop string",
		"filo tags set code: date|string|list")
	out = a.filo(0, "", false, "info", a.in("Sync/x.pdf")).stdout
	a.contains("a's info of x", out, "sender:ZAP   from laptop", "sender:Volta   from desktop", "in conflict",
		"devices disagree")
	csv := filepath.Join(a.work, "all.csv")
	a.filo(0, "", false, "export", "-o", csv)
	a.contains("a's export", string(mustRead(t, csv)), "\ntags,\"=HYPERLINK(")

	a.filo(0, "", false, "tags", "set", "code:", "string")
	a.filo(0, "", false, "untag", a.in("Sync/x.pdf"), "sender:Volta")
	copyFilo(t, a, b, "Sync")
	out = b.filo(0, "", false, "tags", "info", "code:").stdout
	b.contains("b after a set code:", out, "string", "set")
	b.lacks("b after a set code:", out, "unknown", "disagree")
	b.lacks("b's info of x", b.filo(0, "", false, "info", b.in("Sync/x.pdf")).stdout, "in conflict")

	// Held: a key no file on b has, deduced on a.
	a.write("Sync/only-a.pdf", "a")
	a.filo(0, "", false, "scan")
	a.filo(0, "", false, "tag", a.in("Sync/only-a.pdf"), "paid:2026-03-01")
	copyFilo(t, a, b, "Sync")
	b.contains("b's held key", b.filo(0, "", false, "tags", "info", "paid:").stdout, "date", "deduced on another device")
	b.contains("b's refusal", b.filo(ExitError, "", false, "tag", b.in("Sync/y.pdf"), "paid:soon").stdout,
		"paid:soon is not a date")
}

// TestJournalGolden: two devices sharing decisions through a synced directory, at a terminal (docs/design/sharing.md):
// marking it, joining, trusting and untrusting, a tag index one wrote listed on the other, restoring a lost journal, retiring a device,
// leaving and ignoring. Each device's root is its home (~), a # line says which device runs the steps after it, and
// the random IDs, fingerprints and times show as placeholders.
func TestJournalGolden(t *testing.T) {
	lap, desk := newCLITest(t), newCLITest(t)
	setNow(t, time.Date(2026, 11, 28, 14, 3, 0, 0, time.Local))
	for _, c := range []*cliTest{lap, desk} {
		c.write("Sync/bills/gas.pdf", "gas")
	}
	lap.filo(ExitOK, "", false, "device", "name", "laptop")
	desk.filo(ExitOK, "", false, "device", "name", "desktop")
	lapID := deviceLine(t, lap.filo(ExitOK, "", false, "device").stdout, "ID")
	lap.filo(ExitOK, "", false, "roots", "add", lap.root)
	desk.filo(ExitOK, "", false, "roots", "add", desk.root)
	lap.env["HOME"], desk.env["HOME"] = lap.root, desk.root // paths show as ~/Sync
	var out strings.Builder
	var on *cliTest
	step := func(c *cliTest, stdin string, args ...string) {
		t.Helper()
		if c != on {
			out.WriteString(map[*cliTest]string{lap: "# on the laptop\n", desk: "# on the desktop\n"}[c])
			on = c
		}
		r := c.filo(ExitOK, stdin, true, args...)
		out.WriteString("$ filo " + strings.Join(args, " ") + "\n" + r.stdout + r.stderr + "\n")
	}
	step(lap, "", "journal", "add", lap.in("Sync"))
	step(lap, "", "journal")
	copyFilo(t, lap, desk, "Sync")
	step(desk, "y\n", "journal", "add", desk.in("Sync"))
	copyFilo(t, desk, lap, "Sync")
	step(lap, "", "journal")
	step(lap, "y\n", "journal", "trust", "desktop")
	step(lap, "y\n", "journal", "untrust", "desktop")
	step(lap, "y\n", "journal", "trust", "desktop")
	copyFilo(t, lap, desk, "Sync")
	desk.filo(ExitOK, "", false, "scan")

	// A tag index in the synced directory, written by the laptop: the desktop lists it.
	lap.filo(ExitOK, "", false, "indexes", "add", lap.in("Sync"))
	copyFilo(t, lap, desk, "Sync")
	copyIndex(t, lap, desk, "Sync", "index")
	step(desk, "", "indexes")

	// The laptop's journal lost on the desktop: restored from its register.
	if err := os.Remove(desk.in("Sync/.filo/journal." + lapID)); err != nil {
		t.Fatal(err)
	}
	step(desk, "y\n", "journal", "restore", "laptop")

	step(lap, "y\n", "journal", "retire", "desktop")
	copyFilo(t, lap, desk, "Sync")
	desk.filo(ExitOK, "", false, "scan")
	step(desk, "", "journal")
	step(desk, "y\n", "journal", "remove", desk.in("Sync"))
	step(desk, "", "journal", "ignore", desk.in("Sync"))

	got := out.String()
	for _, c := range []struct {
		ct   *cliTest
		name string
	}{{lap, "laptop"}, {desk, "desktop"}} {
		dev := c.ct.filo(ExitOK, "", false, "device").stdout
		id := deviceLine(t, dev, "ID")
		got = strings.NewReplacer(c.ct.root, "~", id, "<"+c.name+" id>", id[:8], "<"+c.name+" id>",
			deviceLine(t, dev, "fingerprint"), "<"+c.name+" fingerprint>").Replace(got)
	}
	got = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllString(got, "<time>")
	got = regexp.MustCompile(`\(ID [a-z2-7]{8}\)`).ReplaceAllString(got, "(ID <directory id>)")
	golden(t, "journal.txt", "<no root>", got)
}

// TestFilingRulesAndASyncedDirectory: a filing rule from an inbox outside into a synced directory is marked "this
// device"; one made before its inbox's directory was marked, filing outside it, needs attention and files nothing;
// adding or setting one that would file out of its synced directory is refused.
func TestFilingRulesAndASyncedDirectory(t *testing.T) {
	a := newCLITest(t)
	a.write("Sync/inbox/x.pdf", "x")
	a.write("Downloads/y.pdf", "y")
	a.filo(0, "", false, "roots", "add", a.root)
	a.filo(0, "", false, "rules", "add", "--directory", a.in("Sync/inbox"), "--matches", "x.pdf", "--move-to", "Docs")
	a.filo(0, "", false, "rules", "add", "--directory", a.in("Downloads"), "--matches", "y.pdf", "--move-to",
		"Sync/Bills")
	a.filo(0, "", false, "journal", "add", a.in("Sync"))
	out := a.filo(0, "", false, "rules").stdout
	a.contains("rules", out, "this device", "files nothing", "a rule there files only inside it")
	r := a.filo(ExitError, "", false, "rules", "add", "--directory", a.in("Sync/inbox"), "--matches", "z.pdf",
		"--move-to", "Docs")
	a.contains("add leaving", r.stderr, "a rule may only file inside it")
}

// TestFilingRulesAreSharedThroughTheCommands: a filing rule added on one device reaches the other; two devices
// setting its move to while out of contact put it in conflict on both, flagged by filo rules, and it files nothing;
// filo rules set ID with the value it has settles it, on both devices.
func TestFilingRulesAreSharedThroughTheCommands(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"inbox/x.pdf": "x"})
	out := a.filo(0, "", false, "rules", "add", "--directory", a.in("Sync/inbox"), "--matches", "x.pdf", "--move-to",
		"Sync/Bills").stdout
	m := regexp.MustCompile(`Done\s+([0-9a-f]+) `).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no rule ID in:\n%s", out)
	}
	id := m[1]
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out = b.filo(0, "", false, "rules").stdout
	b.contains("b's rules", out, id, "x.pdf", "Sync/Bills")

	a.filo(0, "", false, "rules", "set", id, "--move-to", "Sync/A")
	b.filo(0, "", false, "rules", "set", id, "--move-to", "Sync/B")
	copyFilo(t, a, b, "Sync")
	copyFilo(t, b, a, "Sync")
	a.filo(0, "", false, "scan")
	b.filo(0, "", false, "scan")
	out = a.filo(0, "", false, "rules").stdout
	a.contains("a's rules in conflict", out, "in conflict", "disagree on its move to", "filo rules set "+id)
	out = b.filo(0, "", false, "rules", "apply", "-y").stdout
	b.contains("b's apply in conflict", out, "disagree on its move to")
	if b.exists("Sync/B/x.pdf") {
		t.Fatal("b filed by a rule in conflict")
	}

	out = a.filo(0, "", false, "rules", "set", id, "--move-to", "Sync/A").stdout
	a.contains("a settles it", out, "written as this device has it", "settles the devices' disagreement on its move to")
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out = b.filo(0, "", false, "rules").stdout
	b.contains("b's rules once settled", out, "Sync/A")
	b.lacks("b's rules once settled", out, "in conflict")
	b.filo(0, "", false, "rules", "apply", "-y")
	if !b.exists("Sync/A/x.pdf") {
		t.Fatal("b did not file once settled")
	}
}

// TestQuestionsAreSharedThroughTheCommands: a question a rule left waiting on one device (its file filed unattended)
// waits on the other once the move and the journal reach it; answered there, it is gone on both.
func TestQuestionsAreSharedThroughTheCommands(t *testing.T) {
	a, b := syncedPair(t, map[string]string{"inbox/x.pdf": "x"})
	a.filo(0, "", false, "rules", "add", "--directory", a.in("Sync/inbox"), "--matches", "x.pdf", "--move-to",
		"Sync/Bills", "--covers", "?")
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out := a.filo(0, "", false, "rules", "apply", "-y").stdout
	a.contains("a files it", out, "filed as Sync/Bills/x.pdf", "1 waiting for an answer")
	// The sync carries the move, and the journal the question.
	b.moveFile("Sync/inbox/x.pdf", "Sync/Bills/x.pdf")
	copyFilo(t, a, b, "Sync")
	b.filo(0, "", false, "scan")
	out = b.filo(0, "", false, "report").stdout
	b.contains("b's report", out, "1 waiting for an answer")

	out = b.filo(0, "2026-10\n", true, "rules", "apply").stdout
	b.contains("b answers", out, "Sync/Bills/x.pdf", "1 file settled")
	copyFilo(t, b, a, "Sync")
	a.filo(0, "", false, "scan")
	for _, n := range []*cliTest{a, b} {
		out = n.filo(0, "", false, "report").stdout
		n.lacks("report once answered", out, "waiting for an answer")
	}
	out = a.filo(0, "", false, "info", a.in("Sync/Bills/x.pdf")).stdout
	a.contains("a's file once answered", out, "2026-10")
}
