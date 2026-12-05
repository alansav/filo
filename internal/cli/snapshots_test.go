package cli

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
)

// snapshotsTree is a root with two files, one tagged, then removed with filo roots remove: the snapshot from before
// the removal is the only way back. It returns the test and that snapshot's time as listed.
func snapshotsTree(t *testing.T) (*cliTest, string) {
	t.Helper()
	ct := newCLITest(t)
	ct.write("notes/a.txt", "a")
	ct.write("notes/b.txt", "b")
	step := snapshotClock(t)
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	step()
	ct.filo(ExitOK, "", false, "tag", ct.in("notes/a.txt"), "urgent")
	before := latestSnapshot(t, ct)
	step()
	ct.filo(ExitOK, "", false, "roots", "remove", ct.root, "-y")
	return ct, before.Time.Local().Format(snapshotTime)
}

// latestSnapshot is the newest snapshot of the test's register.
func latestSnapshot(t *testing.T, ct *cliTest) store.SnapshotFile {
	t.Helper()
	files, err := store.ListSnapshots(ct.ctx, ct.db)
	if err != nil || len(files) == 0 {
		t.Fatalf("no snapshot: %v", err)
	}
	return files[0]
}

// snapshotClock names the test's register snapshots by a clock that stands still, ten minutes ago (so they list as
// within the hour), until step moves it on a second: in these tests a time names one snapshot.
func snapshotClock(t *testing.T) (step func()) {
	t.Helper()
	at := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	t.Cleanup(store.SetClockForTest(func() time.Time { return at }))
	return func() { at = at.Add(time.Second) }
}

// taggedLine is the first line of filo tags, which counts the tagged files.
func taggedLine(ct *cliTest) string {
	r := ct.filo(ExitOK, "", false, "tags")
	first, _, _ := strings.Cut(r.stdout, "\n")
	return first
}

// beforeRestoreFiles are the copies of the register kept by restores.
func beforeRestoreFiles(t *testing.T, ct *cliTest) []store.SnapshotFile {
	t.Helper()
	files, err := store.ListSnapshots(ct.ctx, ct.db)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.SnapshotFile
	for _, f := range files {
		if f.Kind == store.KindBeforeRestore {
			out = append(out, f)
		}
	}
	return out
}

// TestSnapshotsList: filo snapshots lists the snapshots newest first, with their kind and schema, marks one that
// cannot be restored, and opens nothing: with no register it lists none and creates none.
func TestSnapshotsList(t *testing.T) {
	ct := newCLITest(t)
	r := ct.filo(ExitOK, "", false, "snapshots")
	ct.contains("no register", r.stdout, "No snapshots")
	if _, err := os.Stat(ct.db); err == nil {
		t.Errorf("filo snapshots created the register")
	}
	ct, when := snapshotsTree(t)
	// A file named as a snapshot that is not a register is listed, and marked.
	junk := filepath.Join(store.SnapshotDir(ct.db), "filo-20200101T000000.000Z.db")
	if err := os.WriteFile(junk, []byte("not a database, but long enough to be read as one, or not at all......"),
		0o600); err != nil {
		t.Fatal(err)
	}
	r = ct.filo(ExitOK, "", false, "snapshots")
	ct.contains("list", r.stdout, "Snapshots   4 snapshots", when+"   within the hour   snapshot   schema "+strconv.Itoa(store.SchemaVersion),
		"2020-01-01T", "cannot be restored")
	if i, j := strings.Index(r.stdout, when), strings.Index(r.stdout, "2020-01-01T"); i < 0 || j < i {
		t.Errorf("not newest first:\n%s", r.stdout)
	}
	ct.filo(ExitUsage, "", false, "snapshots", "extra")
	ct.filo(ExitUsage, "", false, "snapshots", "rewind")
}

// TestSnapshotsRestore: restoring the snapshot from before filo roots remove brings the root and its decisions back,
// after showing the counts then and now, keeps the register it replaced, which can be restored in turn by file name,
// and leaves the files alone.
func TestSnapshotsRestore(t *testing.T) {
	ct, when := snapshotsTree(t)
	// A dry run shows it all and changes nothing.
	r := ct.filo(ExitOK, "", false, "snapshots", "restore", when, "--dry-run")
	ct.contains("dry run", r.stdout, "Restore   "+when, "snapshot   now", "roots                     1     0",
		"tags                      1     0", "the current register is kept as ", "Dry run: nothing changed.")
	if got := beforeRestoreFiles(t, ct); len(got) != 0 {
		t.Errorf("a dry run kept the register: %v", got)
	}
	// Without a terminal, nothing is restored.
	r = ct.filo(ExitOK, "y\n", false, "snapshots", "restore", when)
	ct.contains("no terminal", r.stdout, "there is no terminal to ask in")
	// Declined at the terminal.
	r = ct.filo(ExitOK, "n\n", true, "snapshots", "restore", when)
	ct.contains("declined", r.stdout, "Restore this snapshot as the register? [y/N]", "Nothing changed.")
	if got := beforeRestoreFiles(t, ct); len(got) != 0 {
		t.Errorf("a declined restore kept the register: %v", got)
	}

	r = ct.filo(ExitOK, "y\n", true, "snapshots", "restore", when)
	ct.contains("restore", r.stdout, "Restored   "+when, "the register before it is kept as ")
	kept := beforeRestoreFiles(t, ct)
	if len(kept) != 1 {
		t.Fatalf("kept %d copies of the register, want 1", len(kept))
	}
	if got := taggedLine(ct); !strings.Contains(got, "1 file tagged") {
		t.Errorf("the tag did not come back: %s", got)
	}
	if !ct.exists("notes/a.txt") || !ct.exists("notes/b.txt") {
		t.Errorf("a restore touched the files")
	}
	r = ct.filo(ExitOK, "", false, "roots")
	ct.contains("roots", r.stdout, ct.root)
	r = ct.filo(ExitOK, "", false, "snapshots")
	ct.contains("list", r.stdout, "before restore   schema "+strconv.Itoa(store.SchemaVersion))

	// The register from before the restore, by file name, with -y: the root is gone again.
	r = ct.filo(ExitOK, "", false, "snapshots", "restore", kept[0].Name, "-y")
	ct.contains("restore back", r.stdout, "before restore", "Restored   ")
	r = ct.filo(ExitOK, "", false, "roots")
	ct.lacks("roots", r.stdout, ct.root)
}

// TestSnapshotsRestorePick: with no SNAPSHOT, a terminal lists the snapshots numbered and asks which, again after an
// answer it does not take; Enter is none. Without a terminal, or with -y, it is refused.
func TestSnapshotsRestorePick(t *testing.T) {
	ct, when := snapshotsTree(t)
	ct.filo(ExitUsage, "", true, "snapshots", "restore", "-y")
	r := ct.filo(ExitError, "1\ny\n", false, "snapshots", "restore")
	ct.contains("no terminal", r.stderr, "no terminal to pick a snapshot in")

	r = ct.filo(ExitOK, "\n", true, "snapshots", "restore")
	ct.contains("none", r.stdout, "Restore which snapshot? [1-3, Enter for none]", "Nothing changed.")
	if got := beforeRestoreFiles(t, ct); len(got) != 0 {
		t.Errorf("picking none kept the register: %v", got)
	}

	// The snapshots, newest first: roots remove's, tag's, roots add's. 2 is the one before the removal.
	r = ct.filo(ExitOK, "4\n2\ny\n", true, "snapshots", "restore")
	ct.contains("pick", r.stdout, "  1   ", "  2   "+when, "answer a number from 1 to 3, or Enter for none",
		"Restore   "+when, "Restored   "+when)
	if got := taggedLine(ct); !strings.Contains(got, "1 file tagged") {
		t.Errorf("the picked snapshot was not restored: %s", got)
	}
}

// TestSnapshotsRestoreRefused: a snapshot that is not there, that cannot be restored, or whose time two share is
// refused, naming why, and nothing changes.
func TestSnapshotsRestoreRefused(t *testing.T) {
	ct, _ := snapshotsTree(t)
	dir := store.SnapshotDir(ct.db)
	r := ct.filo(ExitError, "", false, "snapshots", "restore", "2001-01-01T00:00:00", "-y")
	ct.contains("missing", r.stderr, "no snapshot 2001-01-01T00:00:00")
	junk := "filo-20200101T000000.000Z.db"
	if err := os.WriteFile(filepath.Join(dir, junk), []byte(strings.Repeat("x", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	r = ct.filo(ExitError, "", false, "snapshots", "restore", junk, "-y")
	ct.contains("junk", r.stderr, "cannot be restored")
	// Two snapshots in one second: the time names neither.
	src := latestSnapshot(t, ct)
	twin := strings.Replace(src.Name, src.Time.Format(".000"), src.Time.Add(time.Millisecond).Format(".000"), 1)
	if twin == src.Name || src.Time.Add(time.Millisecond).Second() != src.Time.Second() {
		t.Skip("the latest snapshot is at the end of its second")
	}
	data, err := os.ReadFile(src.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, twin), data, 0o600); err != nil {
		t.Fatal(err)
	}
	r = ct.filo(ExitError, "", false, "snapshots", "restore", src.Time.Local().Format(snapshotTime), "-y")
	ct.contains("twins", r.stderr, "2 snapshots have the time", "give its file name", twin)
	if got := beforeRestoreFiles(t, ct); len(got) != 0 {
		t.Errorf("a refused restore kept the register: %v", got)
	}
}

// TestSnapshotsRestoreDamagedRegister: a register that cannot be read is replaced all the same, saying so in place
// of the counts now, and kept moved aside.
func TestSnapshotsRestoreDamagedRegister(t *testing.T) {
	ct, when := snapshotsTree(t)
	if err := os.WriteFile(ct.db, []byte(strings.Repeat("damaged ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	ct.filo(ExitError, "", false, "roots")
	r := ct.filo(ExitOK, "", false, "snapshots", "restore", when, "-y")
	ct.contains("damaged", r.stdout, "the current register cannot be read (", "Restored   "+when)
	ct.lacks("damaged", r.stdout, "snapshot   now")
	if got := taggedLine(ct); !strings.Contains(got, "1 file tagged") {
		t.Errorf("not restored: %s", got)
	}
}

// TestCompleteSnapshots: snapshots restore offers the restorable snapshots by their time as listed.
func TestCompleteSnapshots(t *testing.T) {
	ct, when := snapshotsTree(t)
	files, err := store.ListSnapshots(context.Background(), ct.db)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, f := range files {
		want = append(want, f.Time.Local().Format(snapshotTime)+" ")
	}
	junk := filepath.Join(store.SnapshotDir(ct.db), "filo-20200101T000000.000Z.db")
	if err := os.WriteFile(junk, []byte(strings.Repeat("x", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	wantCompletion(t, ct, "filo snapshots restore ", "words", want...)
	// bash's word starts after the last colon.
	prefix := when[:len(when)-2] // 2026-12-02T10:15:
	got := slices.DeleteFunc(slices.Clone(want), func(w string) bool { return !strings.HasPrefix(w, prefix) })
	for i := range got {
		got[i] = strings.TrimPrefix(got[i], prefix)
	}
	wantCompletion(t, ct, "filo snapshots restore "+prefix, "words", got...)
}

// TestSnapshotsGolden: filo snapshots, then restoring the snapshot from before filo roots remove at a terminal. The
// times and the file names they are in are the test's own, so they show as <time>.
func TestSnapshotsGolden(t *testing.T) {
	ct, when := snapshotsTree(t)
	var out string
	step := func(title, stdin string, args ...string) {
		t.Helper()
		out += "$ filo " + title + "\n" + ct.filo(ExitOK, stdin, true, args...).stdout + "\n"
	}
	step("snapshots", "", "snapshots")
	step("snapshots restore "+when, "y\n", "snapshots", "restore", when)
	out = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+Z)?|\d{8}T\d{6}\.\d+Z`).ReplaceAllString(out, "<time>")
	golden(t, "snapshots.txt", ct.root, strings.ReplaceAll(out, ct.work, "<work>"))
}
