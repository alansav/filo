package store

import (
	"slices"
	"strconv"
	"testing"
	"time"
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

var triggerNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

const triggerToday = "2026-12-06"

// onTrigger gives the file at path the trigger (created waiting if it does not exist) with the cell's period (""
// for none), as the CSV will (slice 3); fired, if given, fires the trigger. Its keep_until is not worked out again.
func (e *reviewEnv) onTrigger(path, name, after, fired string) {
	e.t.Helper()
	if _, err := e.s.db.Exec(`INSERT OR IGNORE INTO triggers (name, review, next_review, added_utc, changed_utc)
		VALUES (?, '3m', '2027-03-06', 'x', 'x')`, name); err != nil {
		e.t.Fatal(err)
	}
	if fired != "" {
		if _, err := e.s.db.Exec(`UPDATE triggers SET fired = ? WHERE name = ?`, fired, name); err != nil {
			e.t.Fatal(err)
		}
	}
	if _, err := e.s.db.Exec(`UPDATE files SET trigger_id = (SELECT id FROM triggers WHERE name = ?),
		trigger_after = ? WHERE id = ?`, name, nullString(after), e.known()[path].FileID); err != nil {
		e.t.Fatal(err)
	}
}

// TestWithTrigger: a waiting trigger leaves the retention's date; a fired one gives its date, plus the cell's
// period, unless the retention's date is earlier.
func TestWithTrigger(t *testing.T) {
	for _, tc := range []struct {
		name, keep, fired, after, want string
	}{
		{"no trigger or waiting", "2030-01-01", "", "1y", "2030-01-01"},
		{"waiting, blank retention", "", "", "", ""},
		{"waiting, forever", Forever, "", "", Forever},
		{"fired, blank retention", "", "2026-03-01", "", "2026-03-01"},
		{"fired plus a period", "", "2026-03-01", "1y", "2027-03-01"},
		{"fired plus months, at a month's end", "", "2026-01-31", "1m", "2026-02-28"},
		{"fired, forever", Forever, "2026-03-01", "6m", "2026-09-01"},
		{"fired, a later retention date", "2030-01-01", "2026-03-01", "1y", "2027-03-01"},
		{"fired, an earlier retention date", "2026-12-31", "2026-03-01", "1y", "2026-12-31"},
		{"fired, the same date", "2027-03-01", "2026-03-01", "1y", "2027-03-01"},
		{"a period that is not one", "2030-01-01", "2026-03-01", Forever, "2030-01-01"},
	} {
		if got := withTrigger(tc.keep, tc.fired, tc.after); got != tc.want {
			t.Errorf("%s: withTrigger(%q, %q, %q) = %q, want %q", tc.name, tc.keep, tc.fired, tc.after, got, tc.want)
		}
	}
}

// TestWaitingStatus is scenarios B1 to B4: a blank or forever retention (its own or its policy's) with a waiting
// trigger is waiting, which needs no decision; a retention date keeps its status; a policy with no value is undated;
// needing a file_date outranks waiting.
func TestWaitingStatus(t *testing.T) {
	e := newReviewEnv(t)
	names := []string{"blank", "dated", "forever", "novalue", "polforever", "nofiledate", "none"}
	var nf []NewFile
	for i, n := range names {
		nf = append(nf, f(n, "h"+strconv.Itoa(i)))
	}
	e.apply(Changes{New: nf})
	for _, p := range []struct{ name, value string }{{"later", ""}, {"always", Forever}, {"bills", "7y"}} {
		if err := e.s.AddPolicy(e.ctx, p.name, p.value, triggerNow); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.s.db.Exec(`UPDATE files SET retention = '2030-01-01', keep_until = '2030-01-01' WHERE id = ?`,
		e.known()["dated"].FileID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.db.Exec(`UPDATE files SET retention = 'forever', keep_until = 'forever' WHERE id = ?`,
		e.known()["forever"].FileID); err != nil {
		t.Fatal(err)
	}
	e.onPolicy("novalue", "later", "")
	e.onPolicy("polforever", "always", "")
	e.onPolicy("nofiledate", "bills", "")
	e.workOut("always")
	for _, n := range names {
		if n != "none" {
			e.onTrigger(n, "prius-sold", "", "")
		}
	}

	want := map[string]Status{"blank": StatusWaiting, "dated": StatusKept, "forever": StatusWaiting,
		"novalue": StatusUndated, "polforever": StatusWaiting, "nofiledate": StatusNeedsFileDate, "none": StatusUndated}
	fs := e.files(triggerToday)
	for _, n := range names {
		if got := fs[n].Status; got != want[n] {
			t.Errorf("%s: status %s, want %s", n, got, want[n])
		}
	}
	if StatusWaiting.NeedsDecision() {
		t.Error("waiting needs a decision")
	}
	if it := fs["blank"]; it.Trigger != "prius-sold" || it.TriggerAfter != "" || it.TriggerFired != "" {
		t.Errorf("blank: trigger %q after %q fired %q", it.Trigger, it.TriggerAfter, it.TriggerFired)
	}
}

// TestRetentionsTakeAFiredTrigger: every way of setting a retention works keep_until out from it and a fired trigger,
// the earlier of the two (scenario C1's rule): filo file set, filo update, a retention typed at filo dispose, and a
// change of policy.
func TestRetentionsTakeAFiredTrigger(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("set-later", "h1"), f("set-earlier", "h2"), f("dispose", "h3"),
		f("policy", "h4"), f("update", "h5"), f("waiting", "h6")}})
	k := e.known()
	for _, p := range []string{"set-later", "set-earlier", "dispose", "policy", "update"} {
		e.onTrigger(p, "prius-sold", "1y", "2026-03-01") // 2027-03-01
	}
	e.onTrigger("waiting", "house-sold", "", "")
	set := func(path, fileDate, retention string) {
		t.Helper()
		res, err := e.s.SetFiles(e.ctx, []int64{k[path].FileID}, SetValues{FileDate: fileDate, SetFileDate: true,
			Retention: retention, SetRetention: true}, triggerNow, triggerToday,
			SetOptions{Confirm: func(SetResult) bool { return true }})
		if err != nil || !res.Applied {
			t.Fatalf("set %s: %+v, %v", path, res, err)
		}
	}
	set("set-later", "2024-01-01", "10y")
	set("set-earlier", "", "2026-12-31")
	set("waiting", "2024-01-01", "10y")
	if _, err := e.s.SetRetention(e.ctx, k["dispose"].FileID, Forever, triggerNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.AddPolicy(e.ctx, "bills", "5y", triggerNow); err != nil {
		t.Fatal(err)
	}
	e.onPolicy("policy", "bills", "2025-01-01")
	e.workOut("bills")

	ex, _ := e.export(triggerToday, triggerNow)
	if _, err := e.update([]RetentionRow{{Line: 2, ExportID: ex, FileID: k["update"].FileID, FileDate: "2026-06-01",
		HasFileDate: true, Retention: "6m"}}, triggerNow, triggerToday, false,
		func(FilesPending) bool { return true }); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{"set-later": "2027-03-01", "set-earlier": "2026-12-31", "dispose": "2027-03-01",
		"policy": "2027-03-01", "update": "2026-12-01", "waiting": "2034-01-01"}
	fs := e.files(triggerToday)
	for p, w := range want {
		if got := fs[p].KeepUntil; got != w {
			t.Errorf("%s: keep_until %s, want %s", p, got, w)
		}
	}
	if it := fs["set-later"]; it.Trigger != "prius-sold" || it.TriggerAfter != "1y" || it.TriggerFired != "2026-03-01" ||
		it.Status != StatusKept {
		t.Errorf("set-later: trigger %q after %q fired %q, %s", it.Trigger, it.TriggerAfter, it.TriggerFired, it.Status)
	}
	e.workOut("bills") // nothing changes when worked out again
	if got := e.files(triggerToday)["policy"].KeepUntil; got != "2027-03-01" {
		t.Errorf("policy worked out again: keep_until %s, want 2027-03-01", got)
	}
}
