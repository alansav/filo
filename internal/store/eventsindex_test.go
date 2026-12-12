package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// dropEventsIndexes removes the indexes of schema 26, for a test that rebuilds an older register.
const dropEventsIndexes = `DROP INDEX ix_events_file; DROP INDEX ix_events_scan;`

// TestEventsAreIndexedByFileAndScan: events has an index led by file_id and one led by scan_id, in a new register
// and in one upgraded from schema 25.
func TestEventsAreIndexedByFileAndScan(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, db string)
	}{
		{"new register", func(*testing.T, string) {}},
		{"upgraded from 25", func(t *testing.T, db string) {
			rawExec(t, db, dropEventsIndexes, `UPDATE meta SET value = '25' WHERE key = 'schema_version'`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := tempDB(t)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			tc.prepare(t, db)
			mustClose(t, mustOpen(t, Options{DBPath: db}))
			led := rawStrings(t, db, `SELECT il.name || ':' || ii.name FROM pragma_index_list('events') il
				JOIN pragma_index_info(il.name) ii WHERE ii.seqno = 0 AND il.partial = 0 ORDER BY 1`)
			if want := []string{"ix_events_file:file_id", "ix_events_scan:scan_id"}; !slices.Equal(led, want) {
				t.Errorf("indexes on events = %v, want %v", led, want)
			}
		})
	}
}

// TestEventsLookupsUseTheirIndexes: a scan's events, whether a scan saw a file change, and forgetting files' events
// search events through an index instead of reading the whole table. The plans are the bundled SQLite's, with no
// statistics, and their wording may change with its version.
func TestEventsLookupsUseTheirIndexes(t *testing.T) {
	ctx := context.Background()
	s := mustOpen(t, Options{DBPath: tempDB(t)})
	defer mustClose(t, s)
	conn, err := s.db.Conn(ctx) // the temporary table forgetting reads lives on one connection
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `CREATE TEMP TABLE t_files (id INTEGER PRIMARY KEY);
		CREATE TEMP TABLE t_paths (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	forgetEvents := ""
	for _, q := range forgetFileRows("t_files", "t_paths") {
		if strings.HasPrefix(q, "DELETE FROM events ") {
			forgetEvents = q
		}
	}
	for _, tc := range []struct {
		name, query, index string
		args               []any
	}{
		{"a scan's events", eventsOfScanQuery, "ix_events_scan", []any{1}},
		{"seen since", seenSinceQuery, "ix_events_file", []any{1, 1, 1}},
		{"forgetting files", forgetEvents, "ix_events_file", nil},
		{"the files a rule filed", lastFiledQuery, "ix_events_filed", []any{"rid"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.query == "" {
				t.Fatal("no statement found")
			}
			plan := queryPlan(ctx, t, conn, tc.query, tc.args...)
			if !slices.ContainsFunc(plan, func(l string) bool {
				return strings.HasPrefix(l, "SEARCH") && strings.Contains(l, " INDEX "+tc.index)
			}) || slices.ContainsFunc(plan, func(l string) bool { return strings.HasPrefix(l, "SCAN e") || l == "SCAN events" }) {
				t.Errorf("events is not searched through %s*:\n%s", tc.index, strings.Join(plan, "\n"))
			}
		})
	}
}

// TestCloseGathersStatistics: closing a register opened for writing runs PRAGMA optimize, which gives the query
// planner statistics on the tables queried through an index; closing one opened read only does not.
func TestCloseGathersStatistics(t *testing.T) {
	ctx := context.Background()
	db := tempDB(t)
	s := mustOpen(t, Options{DBPath: db})
	r, err := s.AddRoot(ctx, tree(t))
	if err != nil {
		t.Fatal(err)
	}
	var files []NewFile
	for i := range 50 {
		files = append(files, NewFile{Path: fmt.Sprintf("f%d.txt", i), Kind: "file", Size: 1, MtimeNS: 1, Hash: "h"})
	}
	if _, err := s.ApplyScan(ctx, ScanRecord{RootID: r.ID, Started: time.Now()}, Changes{New: files}); err != nil {
		t.Fatal(err)
	}
	mustClose(t, s)
	if stats := rawStrings(t, db, `SELECT DISTINCT tbl FROM sqlite_stat1 ORDER BY 1`); len(stats) == 0 {
		t.Error("no statistics after closing a register opened for writing")
	}

	rawExec(t, db, `DELETE FROM sqlite_stat1`)
	ro, err := OpenReadOnly(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ro.Events(ctx, 1); err != nil { // a query through an index
		t.Fatal(err)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("close read only: %v", err)
	}
	if stats := rawStrings(t, db, `SELECT tbl FROM sqlite_stat1`); len(stats) > 0 {
		t.Errorf("statistics written by a register opened read only: %v", stats)
	}
}

// queryPlan is the details of EXPLAIN QUERY PLAN for query, one per step.
func queryPlan(ctx context.Context, t *testing.T, conn *sql.Conn, query string, args ...any) []string {
	t.Helper()
	rows, err := conn.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan
}

// rawStrings reads a one-column query straight from the database at path.
func rawStrings(t *testing.T, path, query string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(query)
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

// BenchmarkEventsLookups asks whether a scan saw a file change and reads a scan's few events in a register of 200,000
// events (a few years of scans of a large root). Run by hand: go test ./internal/store -run - -bench EventsLookups.
func BenchmarkEventsLookups(b *testing.B) {
	ctx := context.Background()
	db := filepath.Join(b.TempDir(), "f.db")
	s, err := Open(ctx, Options{DBPath: db})
	if err != nil {
		b.Fatal(err)
	}
	r, err := s.AddRoot(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	first, err := s.ApplyScan(ctx, ScanRecord{RootID: r.ID, Started: time.Now()}, Changes{New: []NewFile{
		{Path: "x.pdf", Kind: "file", Size: 5, MtimeNS: 9, Hash: "h"},
	}})
	if err != nil {
		b.Fatal(err)
	}
	if err := s.Close(); err != nil {
		b.Fatal(err)
	}
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := raw.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 200000)
		INSERT INTO events (scan_id, kind, file_id, path) SELECT ?, 'changed', 1000 + i, 'f' || i FROM n`,
		first); err != nil {
		b.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		b.Fatal(err)
	}
	s, err = Open(ctx, Options{DBPath: db})
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	last, err := s.ApplyScan(ctx, ScanRecord{RootID: r.ID, Started: time.Now()}, Changes{New: []NewFile{
		{Path: "y.pdf", Kind: "file", Size: 5, MtimeNS: 9, Hash: "h2"},
	}})
	if err != nil {
		b.Fatal(err)
	}
	b.Run("seen since", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.SeenSince(ctx, 1, 0); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("a scan's events", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.Events(ctx, last); err != nil {
				b.Fatal(err)
			}
		}
	})
}
