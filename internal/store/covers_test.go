package store

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"
)

// The dates a file covers (docs/design/covers.md): the register and store, slice 2.

// dropCovers removes what schema 28 added, for a test that rebuilds schema 27.
const dropCovers = `DROP INDEX ix_files_covers; ALTER TABLE files DROP COLUMN covers_to;
ALTER TABLE files DROP COLUMN covers_from; ALTER TABLE export_rows DROP COLUMN covers;
ALTER TABLE reviews DROP COLUMN covers;`

// TestCoversSchema is scenario G1: a new register and one upgraded from schema 27 have the covers columns and their
// index; the upgrade changes nothing else; a cover with one end, or ending before it starts, is refused.
func TestCoversSchema(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, db string)
	}{
		{"new register", func(*testing.T, string) {}},
		{"upgraded from 27", func(t *testing.T, db string) {
			rawExec(t, db, dropCovers, `UPDATE meta SET value = '27' WHERE key = 'schema_version'`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := tempDB(t)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			rawExec(t, db,
				`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan, file_date, retention, keep_until)
					VALUES (1, 'file', 1, 0, 1, '2026-01-01', '1y', '2027-01-01')`)
			tc.prepare(t, db)
			s := mustOpen(t, Options{DBPath: db})
			if v := readMeta(t, s)[metaSchemaVersion]; v != strconv.Itoa(SchemaVersion) {
				t.Errorf("schema_version = %s, want %d", v, SchemaVersion)
			}
			mustClose(t, s)
			for _, c := range coversColumns {
				if n := rawStrings(t, db, `SELECT name FROM pragma_table_info('`+c.table+`') WHERE name = '`+
					c.column+`'`); len(n) != 1 {
					t.Errorf("%s.%s missing", c.table, c.column)
				}
			}
			led := rawStrings(t, db, `SELECT ii.name FROM pragma_index_info('ix_files_covers') ii ORDER BY ii.seqno`)
			if strings.Join(led, " ") != "covers_to covers_from" {
				t.Errorf("ix_files_covers on %v, want covers_to covers_from", led)
			}
			got := rawQueryString(t, db, `SELECT file_date || ' ' || retention || ' ' || keep_until || ' ' ||
				coalesce(covers_from, 'none') || ' ' || coalesce(covers_to, 'none') FROM files WHERE id = 1`)
			if want := "2026-01-01 1y 2027-01-01 none none"; got != want {
				t.Errorf("file after opening = %s, want %s", got, want)
			}
			rawExec(t, db, `UPDATE files SET covers_from = '2026-12-14', covers_to = '2027-12-13' WHERE id = 1`,
				`UPDATE files SET covers_from = '2026-12-06', covers_to = '9999-12-31' WHERE id = 1`,
				`UPDATE files SET covers_from = '2026-12-06', covers_to = '2026-12-06' WHERE id = 1`,
				`UPDATE files SET covers_from = NULL, covers_to = NULL WHERE id = 1`)
			for _, bad := range []string{
				`UPDATE files SET covers_from = '2026-12-06' WHERE id = 1`,
				`UPDATE files SET covers_to = '2026-12-06' WHERE id = 1`,
				`UPDATE files SET covers_from = '2026-12-31', covers_to = '2026-01-01' WHERE id = 1`,
			} {
				if err := rawExecErr(db, bad); err == nil || !strings.Contains(err.Error(), "CHECK") {
					t.Errorf("%s: err = %v, want a CHECK failure", bad, err)
				}
			}
		})
	}
}

// rawExecErr runs one statement on the database at path and returns its error.
func rawExecErr(path, stmt string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(stmt)
	return err
}
