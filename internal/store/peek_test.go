package store

import (
	"context"
	"crypto/sha256"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// dirState is what a directory holds: each entry's name, and each regular file's content hash, so a test can see
// that nothing was created, removed or written.
func dirState(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string][32]byte{}
	for _, e := range ents {
		var sum [32]byte
		if e.Type().IsRegular() {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			sum = sha256.Sum256(b)
		}
		m[e.Name()] = sum
	}
	return m
}

// TestPeek: each state Peek reports, and that it leaves the database's directory exactly as it was (no upgrade, no
// snapshot, no WAL or lock file left behind).
func TestPeek(t *testing.T) {
	setVersion := func(v string) func(t *testing.T, db string) {
		return func(t *testing.T, db string) {
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			rawExec(t, db, `UPDATE meta SET value = '`+v+`' WHERE key = 'schema_version'`)
		}
	}
	tests := []struct {
		name    string
		make    func(t *testing.T, db string)
		state   PeekState
		version int
		created bool
	}{
		{"current", setVersion(strconv.Itoa(SchemaVersion)), PeekCurrent, SchemaVersion, true},
		{"older with an upgrade", setVersion(strconv.Itoa(SchemaVersion - 1)), PeekUpgrade, SchemaVersion - 1, true},
		{"older with no upgrade", setVersion("0"), PeekNoMigration, 0, true},
		{"newer", setVersion(strconv.Itoa(SchemaVersion + 1)), PeekNewer, SchemaVersion + 1, true},
		{"unreadable version", setVersion("abc"), PeekNotFilo, 0, false},
		{"no file", func(*testing.T, string) {}, PeekMissing, 0, false},
		{"empty file", func(t *testing.T, db string) {
			if err := os.WriteFile(db, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, PeekMissing, 0, false},
		{"foreign database", func(t *testing.T, db string) {
			rawExec(t, db, `CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)`)
		}, PeekNotFilo, 0, false},
		{"not SQLite", func(t *testing.T, db string) {
			if err := os.WriteFile(db, []byte("hello\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, PeekNotFilo, 0, false},
		{"meta without keys", func(t *testing.T, db string) {
			rawExec(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		}, PeekNotFilo, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := tempDB(t)
			tc.make(t, db)
			if err := os.Chmod(filepath.Dir(db), 0o700); err != nil {
				t.Fatal(err)
			}
			before := dirState(t, filepath.Dir(db))

			p, err := Peek(context.Background(), db)
			if err != nil {
				t.Fatalf("Peek: %v", err)
			}
			if p.Path != db || p.State != tc.state || p.Version != tc.version || p.Created.IsZero() == tc.created {
				t.Errorf("Peek = %+v, want path %s, state %d, version %d, created %v", p, db, tc.state, tc.version,
					tc.created)
			}
			if after := dirState(t, filepath.Dir(db)); !maps.Equal(before, after) {
				t.Errorf("Peek changed the directory: %v -> %v", slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
			}
		})
	}
}

// TestPeekCreated: the created date is the one the register records.
func TestPeekCreated(t *testing.T) {
	db := tempDB(t)
	mustClose(t, mustOpen(t, Options{DBPath: db}))
	rawExec(t, db, `UPDATE meta SET value = '2026-11-02T09:30:00Z' WHERE key = 'created_utc'`)
	p, err := Peek(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 11, 2, 9, 30, 0, 0, time.UTC); !p.Created.Equal(want) {
		t.Errorf("Created = %v, want %v", p.Created, want)
	}
}

// TestPeekWhileOpen: Peek takes no lock, so it reads a register another run holds open, with that run's changes
// still in the WAL.
func TestPeekWhileOpen(t *testing.T) {
	db := tempDB(t)
	s := mustOpen(t, Options{DBPath: db})
	defer mustClose(t, s)
	p, err := Peek(context.Background(), db)
	if err != nil {
		t.Fatalf("Peek: %v", err)
	}
	if p.State != PeekCurrent {
		t.Errorf("state = %d, want PeekCurrent", p.State)
	}
}

// TestPeekDefault: with no path, Peek looks at the default database, and never creates its directory.
func TestPeekDefault(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	p, err := Peek(context.Background(), "")
	if err != nil {
		t.Fatalf("Peek: %v", err)
	}
	if want := filepath.Join(data, "filo", DBFileName); p.Path != want || p.State != PeekMissing {
		t.Errorf("Peek = %+v, want %s missing", p, want)
	}
	if _, err := os.Stat(filepath.Join(data, "filo")); !os.IsNotExist(err) {
		t.Errorf("the default data directory was created (%v)", err)
	}
}

// TestPeekRefuses: what Open refuses to read at all, Peek refuses too: a --db in a missing directory (Open does not
// make it), a directory others can write to, a symlinked database.
func TestPeekRefuses(t *testing.T) {
	tests := []struct {
		name string
		path func(t *testing.T) string
	}{
		{"missing directory", func(t *testing.T) string {
			return filepath.Join(t.TempDir(), "nope", "filo.db")
		}},
		{"directory others can write to", func(t *testing.T) string {
			db := tempDB(t)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			if err := os.Chmod(filepath.Dir(db), 0o777); err != nil {
				t.Fatal(err)
			}
			return db
		}},
		{"directory others can write to, no database yet", func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0o777); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(dir, "filo.db")
		}},
		{"symlinked database", func(t *testing.T) string {
			db := tempDB(t)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			link := filepath.Join(filepath.Dir(db), "link.db")
			if err := os.Symlink(db, link); err != nil {
				t.Fatal(err)
			}
			return link
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if p, err := Peek(context.Background(), tc.path(t)); err == nil {
				t.Errorf("Peek = %+v, want an error", p)
			}
		})
	}
}
