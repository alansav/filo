package store

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// keyLines is the definitions in effect as "key type [several] [set] [allowed,...]" lines.
func keyLines(t *testing.T, s *Store) string {
	t.Helper()
	keys, err := s.TagKeys(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, k := range keys {
		l := k.Key + " " + string(k.Type)
		if k.Several {
			l += " several"
		}
		if k.Set {
			l += " set"
		}
		if len(k.Allowed) > 0 {
			l += " " + strings.Join(k.Allowed, ",")
		}
		out = append(out, l)
	}
	return strings.Join(out, "; ")
}

// TestMigrateFromV24DeducesEachKey: the upgrade gives each key the definition its values here make, files deleted by
// filo left out; a mix of dates and other values is unknown, and a bare tag has none.
func TestMigrateFromV24DeducesEachKey(t *testing.T) {
	db := tempDB(t)
	mustClose(t, mustOpen(t, Options{DBPath: db}))
	tag := func(file int, key, value string) string {
		return fmt.Sprintf(`INSERT INTO tags (file_id, key, value, folded, added_utc) VALUES (%d, '%s', '%s', '%s', 'x')`,
			file, key, value, strings.ToLower(value))
	}
	rawExec(t, db,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan) VALUES (1, 'file', 1, 0, 1), (2, 'file', 1, 0, 1)`,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan, deleted_utc) VALUES (3, 'file', 1, 0, 1, 'x')`,
		tag(1, "paid", "2026-01-31"), tag(2, "paid", "2025-12-01"),
		tag(1, "sender", "British Gas"), tag(2, "sender", "EDF"),
		tag(1, "due", "2026-01-01"), tag(2, "due", "soon"),
		tag(1, "project", "a"), tag(1, "project", "b"), tag(2, "project", "a"),
		tag(1, "ref", "2026-02-01"), tag(3, "ref", "abc"), // the deleted file's value is not counted
		tag(3, "gone", "x"), // only a deleted file has it: no definition
		tag(1, "", "urgent"),
		`DELETE FROM tag_keys`,
		`UPDATE meta SET value = '24' WHERE key = 'schema_version'`)
	s := mustOpen(t, Options{DBPath: db})
	defer mustClose(t, s)
	if v := readMeta(t, s)[metaSchemaVersion]; v != strconv.Itoa(SchemaVersion) {
		t.Fatalf("schema_version = %s after upgrade, want %d", v, SchemaVersion)
	}
	want := "due unknown; paid date; project string several; ref date; sender string"
	if got := keyLines(t, s); got != want {
		t.Errorf("definitions after the upgrade:\n got %s\nwant %s", got, want)
	}
	var rows int
	if err := s.db.QueryRow(`SELECT count(*) FROM tag_keys WHERE set_utc IS NOT NULL`).Scan(&rows); err != nil ||
		rows != 0 {
		t.Errorf("%d definitions set by the upgrade (%v), want none: all are deduced", rows, err)
	}
}

// TestTagKeysReadsOnlyThoseInEffect: a deduced definition whose key no file not deleted by filo has is none; a set
// one stays with no file, with its allowed values.
func TestTagKeysReadsOnlyThoseInEffect(t *testing.T) {
	db := tempDB(t)
	mustClose(t, mustOpen(t, Options{DBPath: db}))
	rawExec(t, db,
		`INSERT INTO files (id, kind, size, mtime_ns, first_seen_scan, deleted_utc) VALUES (1, 'file', 1, 0, 1, 'x')`,
		`INSERT INTO tags (file_id, key, value, folded, added_utc) VALUES (1, 'paid', '2026-01-01', '2026-01-01', 'x')`,
		`INSERT INTO tag_keys (key, type, changed_utc) VALUES ('paid', 'date', 'x')`,
		`INSERT INTO tag_keys (key, type, set_utc, changed_utc) VALUES ('type', 'list', 'x', 'x'),
			('status', 'string', 'x', 'x')`,
		`INSERT INTO tag_key_values (key, value, folded, added_utc) VALUES ('type', 'Receipt', 'receipt', 'x'),
			('type', 'bill', 'bill', 'x')`)
	s := mustOpen(t, Options{DBPath: db})
	defer mustClose(t, s)
	if got, want := keyLines(t, s), "status string set; type list set bill,Receipt"; got != want {
		t.Errorf("definitions:\n got %s\nwant %s", got, want)
	}
}
