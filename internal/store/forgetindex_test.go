package store

import (
	"database/sql"
	"testing"
)

// TestEveryKeyOnFilesAndPathsIsIndexed: every column that points at files or paths leads an index (or is the
// table's integer primary key), in a new register and in one upgraded from schema 23. Forgetting files deletes their
// files and paths rows, and with foreign keys on SQLite looks each one up in every such column: without an index it
// reads the whole table once per row (filo roots ignore took seconds on a register with a few exports).
func TestEveryKeyOnFilesAndPathsIsIndexed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, db string)
	}{
		{"new register", func(*testing.T, string) {}},
		{"upgraded from 23", func(t *testing.T, db string) {
			rawExec(t, db, dropForgetIndexes, `UPDATE meta SET value = '23' WHERE key = 'schema_version'`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := tempDB(t)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			tc.prepare(t, db)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			if missing := unindexedKeys(t, db, "files", "paths"); len(missing) > 0 {
				t.Errorf("columns pointing at files or paths without an index: %v", missing)
			}
		})
	}
}

// unindexedKeys lists, as table.column, the foreign key columns pointing at one of parents that lead no index and
// are not their table's integer primary key.
func unindexedKeys(t *testing.T, path string, parents ...string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := func(query string, args ...any) []string {
		t.Helper()
		rows, err := db.Query(query, args...)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var missing []string
	for _, table := range q(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`) {
		for _, parent := range parents {
			for _, col := range q(`SELECT "from" FROM pragma_foreign_key_list(?) WHERE "table" = ?`, table, parent) {
				led := q(`SELECT il.name FROM pragma_index_list(?1) il JOIN pragma_index_info(il.name) ii
					WHERE ii.seqno = 0 AND ii.name = ?2 AND il.partial = 0
					UNION SELECT name FROM pragma_table_info(?1) WHERE name = ?2 AND pk = 1 AND upper(type) = 'INTEGER'
						AND (SELECT count(*) FROM pragma_table_info(?1) WHERE pk > 0) = 1`, table, col)
				if len(led) == 0 {
					missing = append(missing, table+"."+col)
				}
			}
		}
	}
	return missing
}
