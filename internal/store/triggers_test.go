package store

import (
	"slices"
	"strconv"
	"testing"
)

// Triggers (docs/design/triggers.md): the register and store, slice 2.

// dropTriggers removes what schema 27 added, for a test that rebuilds schema 26.
const dropTriggers = `DROP INDEX ix_files_trigger; DROP TABLE trigger_changes; DROP TABLE triggers;
ALTER TABLE files DROP COLUMN trigger_id; ALTER TABLE files DROP COLUMN trigger_after;
ALTER TABLE export_rows DROP COLUMN trigger; ALTER TABLE reviews DROP COLUMN trigger;`

// TestTriggersSchema is scenario H2: a new register and one upgraded from schema 26 have the triggers tables, the
// files' columns and their index, and the cells' columns; the upgrade changes nothing else.
func TestTriggersSchema(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, db string)
	}{
		{"new register", func(*testing.T, string) {}},
		{"upgraded from 26", func(t *testing.T, db string) {
			rawExec(t, db, dropTriggers, `UPDATE meta SET value = '26' WHERE key = 'schema_version'`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := tempDB(t)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			rawExec(t, db,
				`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan, retention, keep_until)
					VALUES (1, 'file', 1, 0, 1, '2030-01-01', '2030-01-01')`)
			tc.prepare(t, db)
			s := mustOpen(t, Options{DBPath: db})
			if v := readMeta(t, s)[metaSchemaVersion]; v != strconv.Itoa(SchemaVersion) {
				t.Errorf("schema_version = %s, want %d", v, SchemaVersion)
			}
			mustClose(t, s)
			for _, c := range []struct{ table, want string }{
				{"triggers", "added_utc changed_utc description fired id name next_review review"},
				{"trigger_changes", "changed_utc command files id kind new_value old_value trigger"},
			} {
				got := rawStrings(t, db, `SELECT group_concat(name, ' ') FROM (SELECT name FROM pragma_table_info('`+
					c.table+`') ORDER BY name)`)
				if len(got) != 1 || got[0] != c.want {
					t.Errorf("columns of %s = %v, want %s", c.table, got, c.want)
				}
			}
			for _, c := range triggerColumns {
				if n := rawStrings(t, db, `SELECT name FROM pragma_table_info('`+c.table+`') WHERE name = '`+
					c.column+`'`); len(n) != 1 {
					t.Errorf("%s.%s missing", c.table, c.column)
				}
			}
			led := rawStrings(t, db, `SELECT ii.name FROM pragma_index_list('files') il
				JOIN pragma_index_info(il.name) ii WHERE il.name = 'ix_files_trigger'`)
			if !slices.Equal(led, []string{"trigger_id"}) {
				t.Errorf("ix_files_trigger on %v, want trigger_id", led)
			}
			got := rawQueryString(t, db, `SELECT retention || ' ' || keep_until || ' ' ||
				coalesce(trigger_id, 'none') || ' ' || coalesce(trigger_after, 'none') FROM files WHERE id = 1`)
			if want := "2030-01-01 2030-01-01 none none"; got != want {
				t.Errorf("file after opening = %s, want %s", got, want)
			}
		})
	}
}
