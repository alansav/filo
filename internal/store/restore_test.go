package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// restoreFixture is a register with a snapshot taken at Then (one root, two files, one with a retention, one tag, a
// joined synced directory with one journal line), and then changed: a second root, a file filo deleted and one it
// moved twice since, and journal lines added (one more of the device it had, one of a new device, one in a directory
// the snapshot had not joined).
type restoreFixture struct {
	db   string
	then time.Time
	name string
}

func newRestoreFixture(t *testing.T) restoreFixture {
	t.Helper()
	ctx := context.Background()
	db := tempDB(t)
	mustClose(t, mustOpen(t, Options{DBPath: db}))
	then := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	ts := then.Add(-time.Minute).Format(time.RFC3339Nano)
	rawExec(t, db,
		`INSERT INTO roots (id, path, added_utc) VALUES (1, '/r', '`+ts+`')`,
		`INSERT INTO scans (id, started_utc, root_id) VALUES (1, '`+ts+`', 1)`,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan) VALUES (1, 'file', 1, 1, 1)`,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan, retention) VALUES (2, 'file', 1, 1, 1, '7y')`,
		`INSERT INTO paths (file_id, root_id, path, valid_from_scan) VALUES (1, 1, 'a', 1), (2, 1, 'b', 1)`,
		`INSERT INTO tags (file_id, key, value, folded, added_utc) VALUES (1, '', 'x', 'x', '`+ts+`')`,
		`INSERT INTO synced_dirs (id, sync_id, root_id, dir, state, added_utc) VALUES (1, 'S', 1, '', 'joined', '`+ts+`')`,
		`INSERT INTO journal_lines (synced_id, dev, seq, raw) VALUES (1, 'D', 1, 'd1')`,
	)
	s := mustOpen(t, Options{DBPath: db})
	if err := s.Snapshot(ctx, then); err != nil {
		t.Fatal(err)
	}
	mustClose(t, s)
	later := then.Add(time.Minute).Format(time.RFC3339Nano)
	rawExec(t, db,
		`INSERT INTO roots (id, path, added_utc) VALUES (2, '/q', '`+later+`')`,
		`INSERT INTO scans (id, started_utc, root_id, kind) VALUES (2, '`+later+`', 1, 'rename')`,
		`INSERT INTO events (scan_id, kind, file_id, path, other_path) VALUES (2, 'moved', 1, 'c', 'a')`,
		`INSERT INTO scans (id, started_utc, root_id, kind) VALUES (3, '`+later+`', 1, 'rename')`,
		`INSERT INTO events (scan_id, kind, file_id, path, other_path) VALUES (3, 'moved', 1, 'd', 'c')`,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan, deleted_utc) VALUES (3, 'file', 1, 1, 1, '`+later+`')`,
		`INSERT INTO synced_dirs (id, sync_id, root_id, dir, state, added_utc) VALUES (2, 'U', 2, '', 'joined', '`+later+`')`,
		`INSERT INTO journal_lines (synced_id, dev, seq, raw) VALUES (1, 'D', 2, 'd2'), (1, 'E', 1, 'e1'), (2, 'D', 1, 'u1')`,
	)
	return restoreFixture{db: db, then: then, name: snapName(then)}
}

// TestPrepareRestore: the plan of a restore, and that preparing it, then closing it without restoring, leaves the
// register, its directory and the snapshot directory as they were.
func TestPrepareRestore(t *testing.T) {
	ctx := context.Background()
	f := newRestoreFixture(t)
	dir, snaps := filepath.Dir(f.db), SnapshotDir(f.db)
	beforeDir, beforeSnaps := dirState(t, dir), dirState(t, snaps)
	now := time.Now()

	r, err := PrepareRestore(ctx, f.db, f.name, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, Options{DBPath: f.db}); !errors.Is(err, ErrLocked) {
		t.Errorf("Open while a restore is prepared: %v; want ErrLocked", err)
	}
	p := r.Plan()
	if p.Snapshot.Name != f.name || !p.Snapshot.Time.Equal(f.then) || p.Snapshot.Kind != KindSnapshot {
		t.Errorf("snapshot = %+v", p.Snapshot)
	}
	if p.UpgradedFrom != 0 || p.NewDevice || len(p.UpgradeNotes) != 0 {
		t.Errorf("upgrade = %d %v %v", p.UpgradedFrom, p.NewDevice, p.UpgradeNotes)
	}
	if want := (RestoreCounts{Roots: 1, Files: 2, Retained: 1, Tags: 1}); p.Then != want {
		t.Errorf("then = %+v, want %+v", p.Then, want)
	}
	if !p.CurrentRead || p.Current != PeekCurrent || p.CurrentProblem != "" {
		t.Fatalf("current = %v %v %q", p.CurrentRead, p.Current, p.CurrentProblem)
	}
	if want := (RestoreCounts{Roots: 2, Files: 2, Retained: 1, Tags: 1}); p.Now != want {
		t.Errorf("now = %+v, want %+v", p.Now, want)
	}
	if p.Deleted != 1 || p.Moved != 1 {
		t.Errorf("deleted, moved = %d, %d; want 1, 1", p.Deleted, p.Moved)
	}
	var synced []string
	for _, l := range p.Synced {
		synced = append(synced, string(l))
	}
	if len(synced) != 2 || synced[0] != "d2" || synced[1] != "e1" {
		t.Errorf("synced lines = %q, want d2 and e1", synced)
	}
	if want := filepath.Join(snaps, beforeRestorePrefix+now.UTC().Format(snapLayout)+snapSuffix); p.KeptAs != want {
		t.Errorf("kept as %s, want %s", p.KeptAs, want)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(beforeDir, dirState(t, dir)) || !maps.Equal(beforeSnaps, dirState(t, snaps)) {
		t.Errorf("a restore prepared and not done changed files:\n%v\n%v", dirState(t, dir), dirState(t, snaps))
	}
	mustClose(t, mustOpen(t, Options{DBPath: f.db})) // the lock is released
}

// TestPrepareRestoreUpgrades: an older snapshot is upgraded in its copy, and no copy of it is kept before the
// upgrade (the snapshot is that copy).
func TestPrepareRestoreUpgrades(t *testing.T) {
	ctx := context.Background()
	f := newRestoreFixture(t)
	old := strconv.Itoa(SchemaVersion - 1)
	rawExec(t, filepath.Join(SnapshotDir(f.db), f.name), `UPDATE meta SET value = '`+old+`' WHERE key = 'schema_version'`)
	before := dirState(t, SnapshotDir(f.db))
	r, err := PrepareRestore(ctx, f.db, f.name, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if p := r.Plan(); p.UpgradedFrom != SchemaVersion-1 || p.NewDevice || p.Snapshot.State != PeekUpgrade {
		t.Errorf("plan = from %d, new device %v, state %v", p.UpgradedFrom, p.NewDevice, p.Snapshot.State)
	}
	prepared := filepath.Join(SnapshotDir(f.db), restoreName)
	if v := rawQueryString(t, prepared, `SELECT value FROM meta WHERE key = 'schema_version'`); v != strconv.Itoa(SchemaVersion) {
		t.Errorf("prepared copy is schema %s", v)
	}
	if v := rawQueryString(t, prepared, `SELECT value FROM meta WHERE key = '`+metaRestored+`S'`); v == "" {
		t.Error("prepared copy has no restored mark")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if after := dirState(t, SnapshotDir(f.db)); !maps.Equal(before, after) {
		t.Errorf("snapshot directory changed: %v", after)
	}
}

// TestPrepareRestoreRefuses: a snapshot that is not there or cannot be restored is refused, with nothing changed and
// the lock released.
func TestPrepareRestoreRefuses(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		make func(t *testing.T, f restoreFixture) string
		want error
	}{
		{"not there", func(*testing.T, restoreFixture) string { return snapName(time.Now()) }, ErrNoSnapshot},
		{"not a snapshot's name", func(t *testing.T, f restoreFixture) string {
			p := filepath.Join(SnapshotDir(f.db), "other.db")
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return "other.db"
		}, ErrNoSnapshot},
		{"a path", func(_ *testing.T, f restoreFixture) string { return "../" + filepath.Base(f.db) }, ErrNoSnapshot},
		{"newer", func(t *testing.T, f restoreFixture) string {
			rawExec(t, filepath.Join(SnapshotDir(f.db), f.name),
				`UPDATE meta SET value = '`+strconv.Itoa(SchemaVersion+1)+`' WHERE key = 'schema_version'`)
			return f.name
		}, ErrNotRestorable},
		{"too old", func(t *testing.T, f restoreFixture) string {
			rawExec(t, filepath.Join(SnapshotDir(f.db), f.name), `UPDATE meta SET value = '0' WHERE key = 'schema_version'`)
			return f.name
		}, ErrNotRestorable},
		{"not a register", func(t *testing.T, f restoreFixture) string {
			if err := os.WriteFile(filepath.Join(SnapshotDir(f.db), f.name), []byte("not a database"), 0o600); err != nil {
				t.Fatal(err)
			}
			return f.name
		}, ErrNotRestorable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRestoreFixture(t)
			name := tt.make(t, f)
			dir, snaps := filepath.Dir(f.db), SnapshotDir(f.db)
			beforeDir, beforeSnaps := dirState(t, dir), dirState(t, snaps)
			r, err := PrepareRestore(ctx, f.db, name, time.Now())
			if !errors.Is(err, tt.want) {
				if r != nil {
					r.Close()
				}
				t.Fatalf("PrepareRestore(%s) = %v; want %v", name, err, tt.want)
			}
			if !maps.Equal(beforeDir, dirState(t, dir)) || !maps.Equal(beforeSnaps, dirState(t, snaps)) {
				t.Error("a refused restore changed files")
			}
			mustClose(t, mustOpen(t, Options{DBPath: f.db}))
		})
	}
}

// TestPrepareRestoreCurrentUnread: a current register made by a newer filo, or not a register at all, is not read,
// and the restore is still prepared.
func TestPrepareRestoreCurrentUnread(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name  string
		make  func(t *testing.T, db string)
		state PeekState
	}{
		{"newer", func(t *testing.T, db string) {
			rawExec(t, db, `UPDATE meta SET value = '`+strconv.Itoa(SchemaVersion+1)+`' WHERE key = 'schema_version'`)
		}, PeekNewer},
		{"not a database", func(t *testing.T, db string) {
			if err := os.WriteFile(db, []byte("damaged beyond reading"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, PeekNotFilo},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRestoreFixture(t)
			tt.make(t, f.db)
			r, err := PrepareRestore(ctx, f.db, f.name, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			p := r.Plan()
			if p.CurrentRead || p.Current != tt.state || p.Now != (RestoreCounts{}) || p.KeptAs == "" {
				t.Errorf("plan = read %v, state %v, now %+v, kept as %q", p.CurrentRead, p.Current, p.Now, p.KeptAs)
			}
		})
	}
}

// hotJournal leaves the register at db as a run that stopped in the middle of a write in rollback mode leaves it:
// pages of an unfinished transaction written to the database, and the -journal that rolls them back.
func hotJournal(t *testing.T, db string) {
	t.Helper()
	work := filepath.Join(t.TempDir(), "w.db")
	b, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, b, 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := sql.Open("sqlite", work)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	h.SetMaxOpenConns(1)
	for _, q := range []string{`PRAGMA journal_mode = DELETE`, `PRAGMA cache_size = 1`, `BEGIN`,
		`WITH RECURSIVE n(i) AS (SELECT 100 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
		 INSERT INTO roots (id, path, added_utc) SELECT i, '/n' || i || printf('%.200c', 'x'), 'x' FROM n`} {
		if _, err := h.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, sfx := range []string{"", "-journal"} {
		b, err := os.ReadFile(work + sfx)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(db+sfx, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(db + "-wal")
	os.Remove(db + "-shm")
}

// TestPrepareRestoreKeeps: what of the current register is kept, and when it is read.
func TestPrepareRestoreKeeps(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		make func(t *testing.T, db string)
		read bool // the current register is read
		kept bool
	}{
		{"empty file", func(t *testing.T, db string) {
			if err := os.WriteFile(db, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, false, false},
		// The swap removes the -wal, so it is kept even when the database file is empty.
		{"empty file with a WAL", func(t *testing.T, db string) {
			if err := os.WriteFile(db, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(db+"-wal", []byte("pages"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, false, true},
		// Read with its journal, never as if it had none (immutable): a hot journal is not skipped.
		{"hot rollback journal", hotJournal, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRestoreFixture(t)
			tt.make(t, f.db)
			r, err := PrepareRestore(ctx, f.db, f.name, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			p := r.Plan()
			if p.CurrentRead != tt.read || (p.KeptAs != "") != tt.kept {
				t.Errorf("plan = read %v (%s), kept as %q", p.CurrentRead, p.CurrentProblem, p.KeptAs)
			}
		})
	}
}

func TestPrepareRestoreLocked(t *testing.T) {
	f := newRestoreFixture(t)
	s := mustOpen(t, Options{DBPath: f.db})
	defer mustClose(t, s)
	if r, err := PrepareRestore(context.Background(), f.db, f.name, time.Now()); !errors.Is(err, ErrLocked) {
		if r != nil {
			r.Close()
		}
		t.Errorf("PrepareRestore while the register is open: %v; want ErrLocked", err)
	}
}

func countRoots(t *testing.T, db string) string {
	t.Helper()
	return rawQueryString(t, db, `SELECT count(*) FROM roots`)
}

// TestRestoreCommit: the snapshot becomes the register, with the restored mark, and the register as it was is kept:
// copied, its WAL's commits included and never applied to the restored file, or, when it cannot be read, moved as it
// is. With no register, the snapshot is simply put in place.
func TestRestoreCommit(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		make func(t *testing.T, db string) func() // returns what to do once the restore is done
		kept string                               // what the kept copy holds: its number of roots, or "moved"
	}{
		{"current register", func(*testing.T, string) func() { return func() {} }, "2"},
		{"commits in its WAL", func(t *testing.T, db string) func() {
			h, err := sql.Open("sqlite", db)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`PRAGMA journal_mode = WAL`, `PRAGMA wal_autocheckpoint = 0`,
				`INSERT INTO roots (id, path, added_utc) VALUES (3, '/w', 'x')`} {
				if _, err := h.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(db + "-wal"); err != nil {
				t.Fatalf("no WAL file: %v", err)
			}
			return func() { h.Close() }
		}, "3"},
		{"damaged", func(t *testing.T, db string) func() {
			if err := os.WriteFile(db, []byte("damaged beyond reading"), 0o600); err != nil {
				t.Fatal(err)
			}
			return func() {}
		}, "moved"},
		// Not copied without its journal, which it cannot roll back read-only: moved with it.
		{"hot rollback journal", func(t *testing.T, db string) func() { hotJournal(t, db); return func() {} },
			"moved with its journal"},
		{"no register", func(t *testing.T, db string) func() {
			if err := os.Remove(db); err != nil {
				t.Fatal(err)
			}
			return func() {}
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRestoreFixture(t)
			after := tt.make(t, f.db)
			r, err := PrepareRestore(ctx, f.db, f.name, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			kept := r.Plan().KeptAs
			if err := r.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := r.Commit(ctx); err == nil {
				t.Error("a second Commit did not fail")
			}
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
			after()
			for _, sfx := range []string{"-wal", "-shm", "-journal"} {
				if _, err := os.Lstat(f.db + sfx); err == nil {
					t.Errorf("the register's %s file is still there", sfx)
				}
			}
			if _, err := os.Lstat(filepath.Join(SnapshotDir(f.db), restoreName)); err == nil {
				t.Error("the prepared copy is still there")
			}
			switch tt.kept {
			case "":
				if kept != "" {
					t.Errorf("kept as %s with no register", kept)
				}
			case "moved":
				if b, err := os.ReadFile(kept); err != nil || string(b) != "damaged beyond reading" {
					t.Errorf("kept %s = %q, %v", kept, b, err)
				}
			case "moved with its journal":
				if _, err := os.Lstat(kept + "-journal"); err != nil {
					t.Errorf("the journal is not kept: %v", err)
				}
				// Opened with its journal, the kept register is rolled back to what it was before the write.
				if n := countRoots(t, kept); n != "2" {
					t.Errorf("kept register has %s roots, want 2", n)
				}
			default:
				if n := countRoots(t, kept); n != tt.kept {
					t.Errorf("kept register has %s roots, want %s", n, tt.kept)
				}
			}
			s := mustOpen(t, Options{DBPath: f.db})
			m := readMeta(t, s)
			mustClose(t, s)
			if m[metaRestored+"S"] == "" || m[metaSchemaVersion] != strconv.Itoa(SchemaVersion) {
				t.Errorf("restored register's meta = %v", m)
			}
			if n := countRoots(t, f.db); n != "1" {
				t.Errorf("restored register has %s roots, want the snapshot's 1", n)
			}
			if kept != "" {
				list, err := ListSnapshots(ctx, f.db)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, l := range list {
					found = found || l.Path == kept && l.Kind == KindBeforeRestore
				}
				if !found {
					t.Errorf("%s is not listed as kept before a restore", kept)
				}
			}
		})
	}
}

// TestRestoreCommitFails: when the snapshot cannot be put in place, the register is still there: a register moved
// aside (one that could not be copied) is moved back.
func TestRestoreCommitFails(t *testing.T) {
	ctx := context.Background()
	for _, damaged := range []bool{false, true} {
		t.Run(fmt.Sprintf("damaged %v", damaged), func(t *testing.T) {
			f := newRestoreFixture(t)
			if damaged {
				if err := os.WriteFile(f.db, []byte("damaged beyond reading"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(f.db)
			if err != nil {
				t.Fatal(err)
			}
			r, err := PrepareRestore(ctx, f.db, f.name, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			defer func(rename func(string, string) error) { renameIntoPlace = rename }(renameIntoPlace)
			renameIntoPlace = func(string, string) error { return errors.New("no space left") }
			if err := r.Commit(ctx); err == nil || !strings.Contains(err.Error(), "no space left") {
				t.Errorf("Commit = %v", err)
			}
			if err := r.Close(); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(f.db); err != nil || !bytes.Equal(after, before) {
				t.Errorf("the register is not as it was: %v", err)
			}
		})
	}
}

// TestRestoredMark: a restored register carries a mark for each synced directory it has joined (the snapshot's S,
// not U, joined after it) until each is cleared, a write like any other; a register never restored has none.
func TestRestoredMark(t *testing.T) {
	ctx := context.Background()
	f := newRestoreFixture(t)
	restored := func() map[string]bool {
		t.Helper()
		s := mustOpen(t, Options{DBPath: f.db})
		defer mustClose(t, s)
		marked, err := s.Restored(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return marked
	}
	if m := restored(); len(m) != 0 {
		t.Fatalf("a register never restored has restored marks %v", m)
	}
	r, err := PrepareRestore(ctx, f.db, f.name, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if m := restored(); !maps.Equal(m, map[string]bool{"S": true}) {
		t.Fatalf("the restored register's marks = %v, want S's", m)
	}
	s := mustOpen(t, Options{DBPath: f.db})
	if err := s.ClearRestored(ctx, "S"); err != nil {
		t.Fatal(err)
	}
	if !s.Changed() {
		t.Error("clearing the mark is not noted as a change")
	}
	mustClose(t, s)
	if m := restored(); len(m) != 0 {
		t.Errorf("marks still there once cleared: %v", m)
	}
}
