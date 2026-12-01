package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// PeekState is what Peek found at a database path: what the next command that opens it would do.
type PeekState int

const (
	PeekCurrent     PeekState = iota // the schema this filo uses
	PeekUpgrade                      // older, with a migration path: the next open upgrades it
	PeekNoMigration                  // older, with no migration path: refused
	PeekNewer                        // made by a newer filo: refused
	PeekMissing                      // no database file, or an empty one: the next open creates the register
	PeekNotFilo                      // a file that is not a Filo register (or whose schema version cannot be read)
)

// Peeked is what Peek found: the database's path (absolute), its state, and, for a register, its schema version and
// when it was created (zero when not recorded).
type Peeked struct {
	Path    string
	State   PeekState
	Version int
	Created time.Time
}

// Peek reads the schema version and created date of the register Open would open at dbPath ("" = the default),
// without opening it the way Open does (docs/design/releases.md, "filo version"): it never creates the database or
// its directory, never upgrades, takes no lock and writes nothing, so the register is unchanged and no snapshot is
// taken (as OpenReadOnly, which refuses another schema version). The database's directory and files get the same
// checks as an open. An error means the database could not
// be read at all; anything it could read is a state.
func Peek(ctx context.Context, dbPath string) (Peeked, error) {
	isDefault := dbPath == ""
	if isDefault {
		def, err := DefaultDBPath()
		if err != nil {
			return Peeked{}, err
		}
		dbPath = def
	}
	path, err := resolveExisting(dbPath)
	if err != nil {
		// Open makes the default data directory, and only that one: a --db in a missing directory is refused.
		if isDefault && errors.Is(err, fs.ErrNotExist) {
			abs, aerr := filepath.Abs(dbPath)
			if aerr != nil {
				return Peeked{}, err
			}
			return Peeked{Path: abs, State: PeekMissing}, nil
		}
		return Peeked{}, err
	}
	// As Open: a directory others can write to is refused even before the database is in it.
	if err := checkDBDir(filepath.Dir(path)); err != nil {
		return Peeked{}, err
	}
	p := Peeked{Path: path}
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.State = PeekMissing
		return p, nil
	case err != nil:
		return Peeked{}, fmt.Errorf("database file %s: %w", path, err)
	}
	if err := checkDBFiles(path); err != nil {
		return Peeked{}, err
	}
	if fi.Size() == 0 {
		p.State = PeekMissing // an empty file is a new database to SQLite, and Open creates the register in it
		return p, nil
	}
	_, err = os.Lstat(path + "-wal")
	db, err := sql.Open("sqlite", readOnlyDSN(path, errors.Is(err, fs.ErrNotExist)))
	if err != nil {
		return Peeked{}, fmt.Errorf("open database %s: %w", path, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := p.read(ctx, db); err != nil {
		return Peeked{}, fmt.Errorf("database %s: %w", path, err)
	}
	return p, nil
}

// read fills in the state, schema version and created date from the open database.
func (p *Peeked) read(ctx context.Context, db *sql.DB) error {
	var tables, hasMeta int
	if err := db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE name = 'meta') FROM sqlite_master
		WHERE type = 'table'`).Scan(&tables, &hasMeta); err != nil {
		// A file that is not SQLite at all is something Peek found, not a failure to read.
		var serr *sqlite.Error
		if errors.As(err, &serr) && serr.Code()&0xff == sqlite3.SQLITE_NOTADB {
			p.State = PeekNotFilo
			return nil
		}
		return err
	}
	switch {
	case tables == 0:
		p.State = PeekMissing
		return nil
	case hasMeta == 0:
		p.State = PeekNotFilo
		return nil
	}
	version, err := metaValue(ctx, db, metaSchemaVersion)
	if errors.Is(err, ErrNotFiloDB) {
		p.State = PeekNotFilo
		return nil
	}
	if err != nil {
		return err
	}
	v, err := strconv.Atoi(version)
	if err != nil {
		p.State = PeekNotFilo
		return nil
	}
	p.Version = v
	if created, err := metaValue(ctx, db, metaCreatedUTC); err == nil {
		p.Created, _ = time.Parse(time.RFC3339, created) // unreadable: not shown
	} else if !errors.Is(err, ErrNotFiloDB) {
		return err
	}
	switch {
	case v == SchemaVersion:
		p.State = PeekCurrent
	case v > SchemaVersion:
		p.State = PeekNewer
	default:
		p.State = PeekUpgrade
		for m := v; m < SchemaVersion; m++ {
			if _, ok := migrations[m]; !ok {
				p.State = PeekNoMigration
				break
			}
		}
	}
	return nil
}
