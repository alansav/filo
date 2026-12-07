package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Triggers (docs/design/triggers.md): the register and store, slice 2.

// dropTriggers removes what schema 27 added, for a test that rebuilds schema 26.
const dropTriggers = `DROP INDEX ix_files_trigger; DROP TABLE trigger_changes; DROP TABLE triggers;
ALTER TABLE files DROP COLUMN trigger_id; ALTER TABLE files DROP COLUMN trigger_after;
ALTER TABLE export_rows DROP COLUMN trigger; ALTER TABLE reviews DROP COLUMN trigger;
ALTER TABLE dir_cursors DROP COLUMN trigger_changes; DELETE FROM meta WHERE key = 'publish_trigger_changes_id';`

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
			if v := readMeta(t, s)[metaPublishTriggers]; v != "0" {
				t.Errorf("%s = %q, want 0", metaPublishTriggers, v)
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
			led = rawStrings(t, db, `SELECT ii.name FROM pragma_index_list('trigger_changes') il
				JOIN pragma_index_info(il.name) ii WHERE il.name = 'ix_trigger_changes_trigger' ORDER BY ii.seqno`)
			if !slices.Equal(led, []string{"trigger", "id"}) {
				t.Errorf("ix_trigger_changes_trigger on %v, want trigger, id", led)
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
// for none), as the CSV does; fired, if given, fires the trigger. Its keep_until is not worked out again.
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
			e.onTrigger(n, "car-sold", "", "")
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
	if it := fs["blank"]; it.Trigger != "car-sold" || it.TriggerAfter != "" || it.TriggerFired != "" {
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
		e.onTrigger(p, "car-sold", "1y", "2026-03-01") // 2027-03-01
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
	if it := fs["set-later"]; it.Trigger != "car-sold" || it.TriggerAfter != "1y" || it.TriggerFired != "2026-03-01" ||
		it.Status != StatusKept {
		t.Errorf("set-later: trigger %q after %q fired %q, %s", it.Trigger, it.TriggerAfter, it.TriggerFired, it.Status)
	}
	e.workOut("bills") // nothing changes when worked out again
	if got := e.files(triggerToday)["policy"].KeepUntil; got != "2027-03-01" {
		t.Errorf("policy worked out again: keep_until %s, want 2027-03-01", got)
	}
}

// triggerHistory is the trigger changes, "kind trigger old>new files" each.
func (e *reviewEnv) triggerHistory() []string {
	e.t.Helper()
	return rawStrings(e.t, e.db, `SELECT kind || ' ' || trigger || ' ' || coalesce(old_value, '') || '>' ||
		coalesce(new_value, '') || ' ' || files FROM trigger_changes ORDER BY id`)
}

func (e *reviewEnv) addTrigger(nt NewTrigger) Trigger {
	e.t.Helper()
	tr, err := e.s.AddTrigger(e.ctx, nt, triggerToday, triggerNow)
	if err != nil {
		e.t.Fatal(err)
	}
	return tr
}

// setOwn gives the file at path its own retention and file_date, through filo file set.
func (e *reviewEnv) setOwn(path, fileDate, retention string) {
	e.t.Helper()
	res, err := e.s.SetFiles(e.ctx, []int64{e.known()[path].FileID}, SetValues{FileDate: fileDate, SetFileDate: true,
		Retention: retention, SetRetention: true}, triggerNow, triggerToday,
		SetOptions{Confirm: func(SetResult) bool { return true }})
	if err != nil || !res.Applied {
		e.t.Fatalf("set %s: %+v, %v", path, res, err)
	}
}

func TestTriggerInputs(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func(string) (string, error)
		in   string
		want string // "" = refused
	}{
		{"name", TriggerName, "Car-Sold", "car-sold"},
		{"name a period", TriggerName, "7y", ""},
		{"name forever", TriggerName, "forever", ""},
		{"name with a space", TriggerName, "car sold", ""},
		{"fired today", func(s string) (string, error) { return FiredDate(s, triggerToday) }, "Today", triggerToday},
		{"fired a past date", func(s string) (string, error) { return FiredDate(s, triggerToday) }, "2026-03-01",
			"2026-03-01"},
		{"fired in the future", func(s string) (string, error) { return FiredDate(s, triggerToday) }, "2026-12-07", ""},
		{"fired not a date", func(s string) (string, error) { return FiredDate(s, triggerToday) }, "2026-02-30", ""},
		{"next a period", func(s string) (string, error) { return NextReview(s, triggerToday) }, "3M", "2027-03-06"},
		{"next a date", func(s string) (string, error) { return NextReview(s, triggerToday) }, "2027-01-15",
			"2027-01-15"},
		{"next neither", func(s string) (string, error) { return NextReview(s, triggerToday) }, "soon", ""},
		{"review", ReviewPeriod, "06W", "6w"},
		{"review a date", ReviewPeriod, "2027-01-01", ""},
	} {
		got, err := tc.fn(tc.in)
		if (err == nil) != (tc.want != "") || got != tc.want {
			t.Errorf("%s: %q gives %q, %v; want %q", tc.name, tc.in, got, err, tc.want)
		}
	}
	if c := TriggerCell("car-sold", "1y"); c != "1y after car-sold" {
		t.Errorf("cell = %q", c)
	}
	if c := TriggerCell("car-sold", ""); c != "car-sold" {
		t.Errorf("cell = %q", c)
	}
}

// TestAddTrigger is scenario A3, and the defaults: review every 3m, next review today plus the review period, or the
// date or period given.
func TestAddTrigger(t *testing.T) {
	e := newReviewEnv(t)
	got := e.addTrigger(NewTrigger{Name: "Car-Sold", Description: " when the sale of the car is confirmed "})
	if got.Name != "car-sold" || got.Review != "3m" || got.NextReview != "2027-03-06" || got.Fired != "" ||
		got.Description != "when the sale of the car is confirmed" {
		t.Errorf("defaults: %+v", got)
	}
	if got := e.addTrigger(NewTrigger{Name: "terms", Review: "1y"}); got.NextReview != "2027-12-06" {
		t.Errorf("review 1y: next %s", got.NextReview)
	}
	if got := e.addTrigger(NewTrigger{Name: "lease", NextReview: "2w"}); got.NextReview != "2026-12-20" ||
		got.Review != "3m" {
		t.Errorf("next 2w: %+v", got)
	}
	if got := e.addTrigger(NewTrigger{Name: "house", NextReview: "2027-06-01"}); got.NextReview != "2027-06-01" {
		t.Errorf("next a date: %+v", got)
	}
	for _, tc := range []struct {
		nt   NewTrigger
		want error
	}{
		{NewTrigger{Name: "CAR-SOLD"}, ErrTriggerExists},
		{NewTrigger{Name: "7y"}, ErrTriggerName},
	} {
		if _, err := e.s.AddTrigger(e.ctx, tc.nt, triggerToday, triggerNow); !errors.Is(err, tc.want) {
			t.Errorf("add %q: %v, want %v", tc.nt.Name, err, tc.want)
		}
	}
	if _, err := e.s.AddTrigger(e.ctx, NewTrigger{Name: "x", Review: "soon"}, triggerToday, triggerNow); err == nil {
		t.Error("a review that is not a period was taken")
	}
	ts, err := e.s.Triggers(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tr := range ts {
		names = append(names, tr.Name)
	}
	if want := []string{"car-sold", "house", "lease", "terms"}; !slices.Equal(names, want) {
		t.Errorf("triggers %v, want %v", names, want)
	}
	if _, err := e.s.Trigger(e.ctx, "nope"); !errors.Is(err, ErrNoTrigger) {
		t.Errorf("no such trigger: %v", err)
	}
	if h := e.triggerHistory(); len(h) != 4 || h[0] != "add car-sold > 0" {
		t.Errorf("history %v", h)
	}
}

// TestFireTrigger is scenarios C1 to C3: firing works every file out again, the earlier of its retention's date and
// the trigger's; a date long past puts files past their date at once; changing the date works them out again, and
// a next review takes the fire back.
func TestFireTrigger(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("blank", "h1"), f("later", "h2"), f("earlier", "h3"), f("forever", "h4"),
		f("plus1y", "h5"), f("other", "h6")}})
	e.addTrigger(NewTrigger{Name: "car-sold"})
	e.setOwn("later", "", "2030-01-01")
	e.setOwn("earlier", "", "2026-12-31")
	e.setOwn("forever", "", Forever)
	for _, p := range []string{"blank", "later", "earlier", "forever"} {
		e.onTrigger(p, "car-sold", "", "")
	}
	e.onTrigger("plus1y", "car-sold", "1y", "")
	if tr, _ := e.s.Trigger(e.ctx, "car-sold"); tr.Files != 5 {
		t.Errorf("files %d, want 5", tr.Files)
	}
	keeps := func() map[string]string {
		m := map[string]string{}
		for p, it := range e.files(triggerToday) {
			m[p] = it.KeepUntil + " " + string(it.Status)
		}
		return m
	}
	paths := func(fs []TriggerFile) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Path+" "+f.OldKeepUntil+">"+f.KeepUntil)
		}
		slices.Sort(out)
		return out
	}

	p, err := e.s.PreviewFire(e.ctx, "car-sold", "2026-11-01", triggerToday)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"blank >2026-11-01", "earlier 2026-12-31>2026-11-01", "forever forever>2026-11-01",
		"later 2030-01-01>2026-11-01", "plus1y >2027-11-01"}; !slices.Equal(paths(p.Sooner), want) ||
		p.Files != 5 || len(p.Later) != 0 || !p.NeedsAsking() {
		t.Errorf("preview fire: sooner %v, later %v, files %d", paths(p.Sooner), paths(p.Later), p.Files)
	}
	if want := []string{"blank >2026-11-01", "earlier 2026-12-31>2026-11-01", "forever forever>2026-11-01",
		"later 2030-01-01>2026-11-01"}; !slices.Equal(paths(p.Past), want) {
		t.Errorf("preview fire: past %v", paths(p.Past))
	}
	if got := paths(p.SoonerNotPast()); !slices.Equal(got, []string{"plus1y >2027-11-01"}) {
		t.Errorf("preview fire: sooner, not past %v", got)
	}
	var ends []string
	for _, f := range p.All {
		ends = append(ends, fmt.Sprintf("%s %s%s>%s%s", f.Path, f.Before.Cell, f.Before.Needs, f.After.Cell, f.After.Needs))
	}
	if want := []string{"blank after car-sold>2026-11-01", "earlier 2026-12-31>2026-11-01",
		"forever after car-sold>2026-11-01", "later 2030-01-01>2026-11-01",
		"plus1y after car-sold>2027-11-01"}; !slices.Equal(ends, want) || p.NeedRetention != 0 {
		t.Errorf("preview fire: ends %q, need a retention %d", ends, p.NeedRetention)
	}
	if n, err := e.s.FireTrigger(e.ctx, "car-sold", "2026-11-01", triggerNow); err != nil || n != 5 {
		t.Fatalf("fire: %d, %v", n, err)
	}
	want := map[string]string{"blank": "2026-11-01 changed", "later": "2026-11-01 expired",
		"earlier": "2026-11-01 expired", "forever": "2026-11-01 expired", "plus1y": "2027-11-01 kept",
		"other": " undated"}
	// blank had no retention set, so no content was decided on: changed, as any date set without a hash
	if got := keeps(); !maps.Equal(got, want) {
		t.Errorf("after the fire:\n got %v\nwant %v", got, want)
	}

	// Change the date: later, so earlier's own date comes first again.
	p, err = e.s.PreviewFire(e.ctx, "car-sold", "2026-12-01", triggerToday)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Sooner) != 0 || len(p.Later) != 5 {
		t.Errorf("preview a later date: sooner %v, later %v", paths(p.Sooner), paths(p.Later))
	}
	if _, err := e.s.FireTrigger(e.ctx, "car-sold", "2026-12-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	if got := keeps(); got["earlier"] != "2026-12-01 expired" || got["plus1y"] != "2027-12-01 kept" {
		t.Errorf("after the date changed: %v", got)
	}

	// Take the fire back with a next review: the files lose the date it gave them.
	p, err = e.s.PreviewNext(e.ctx, "car-sold", "2027-03-06", triggerToday)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"blank 2026-12-01>", "earlier 2026-12-01>2026-12-31", "forever 2026-12-01>forever",
		"later 2026-12-01>2030-01-01", "plus1y 2027-12-01>"}; !slices.Equal(paths(p.Later), want) || len(p.Sooner) != 0 {
		t.Errorf("preview un-fire: later %v, sooner %v", paths(p.Later), paths(p.Sooner))
	}
	old, err := e.s.SetTriggerNext(e.ctx, "car-sold", "2027-03-06", triggerNow)
	if err != nil || old.Fired != "2026-12-01" {
		t.Fatalf("un-fire: %+v, %v", old, err)
	}
	want = map[string]string{"blank": " waiting", "later": "2030-01-01 kept", "earlier": "2026-12-31 kept",
		"forever": "forever waiting", "plus1y": " waiting", "other": " undated"}
	if got := keeps(); !maps.Equal(got, want) {
		t.Errorf("after the un-fire:\n got %v\nwant %v", got, want)
	}
	h := e.triggerHistory()
	if want := []string{"add car-sold > 0", "fired car-sold >2026-11-01 5", "fired car-sold 2026-11-01>2026-12-01 5",
		"fired car-sold 2026-12-01> 5"}; !slices.Equal(h, want) { // the next review was already 2027-03-06
		t.Errorf("history:\n got %v\nwant %v", h, want)
	}
}

// TestTriggerNextAndFields is scenario D1 and the plain fields: a waiting trigger is due from its next review until
// answered; a next review moves it on and changes no file; the description and review period are recorded old to new.
func TestTriggerNextAndFields(t *testing.T) {
	e := newReviewEnv(t)
	e.addTrigger(NewTrigger{Name: "car-sold", NextReview: "2026-12-01"})
	tr, _ := e.s.Trigger(e.ctx, "car-sold")
	if !tr.Due(triggerToday) || !tr.Due("2026-12-01") || tr.Due("2026-11-30") {
		t.Errorf("due: %+v", tr)
	}
	next, _ := NextReview(tr.Review, triggerToday)
	if _, err := e.s.SetTriggerNext(e.ctx, "car-sold", next, triggerNow); err != nil {
		t.Fatal(err)
	}
	if tr, _ = e.s.Trigger(e.ctx, "car-sold"); tr.NextReview != "2027-03-06" || tr.Due(triggerToday) {
		t.Errorf("after a next review in 3m: %+v", tr)
	}
	if old, err := e.s.SetTriggerDescription(e.ctx, "car-sold", "when the sale of the car is confirmed", triggerNow); err != nil ||
		old.Description != "" {
		t.Fatalf("description: %+v, %v", old, err)
	}
	if old, err := e.s.SetTriggerReview(e.ctx, "car-sold", "1M", triggerNow); err != nil || old.Review != "3m" {
		t.Fatalf("review: %+v, %v", old, err)
	}
	if _, err := e.s.SetTriggerReview(e.ctx, "car-sold", "monthly", triggerNow); err == nil {
		t.Error("a review that is not a period was taken")
	}
	if _, err := e.s.FireTrigger(e.ctx, "car-sold", "2026-12-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	if tr, _ = e.s.Trigger(e.ctx, "car-sold"); tr.Due("2030-01-01") || tr.Description != "when the sale of the car is confirmed" ||
		tr.Review != "1m" || tr.NextReview != "2027-03-06" {
		t.Errorf("fired: %+v", tr)
	}
	// Another device's next review moves it on and keeps the fire.
	if _, err := e.s.JournalTriggerNext(e.ctx, "car-sold", "2027-06-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	if tr, _ = e.s.Trigger(e.ctx, "car-sold"); tr.NextReview != "2027-06-01" || tr.Fired != "2026-12-01" {
		t.Errorf("another device's next review: %+v", tr)
	}
	want := []string{"add car-sold > 0", "next car-sold 2026-12-01>2027-03-06 0",
		"description car-sold >when the sale of the car is confirmed 0", "review car-sold 3m>1m 0", "fired car-sold >2026-12-01 0",
		"next car-sold 2027-03-06>2027-06-01 0"}
	if h := e.triggerHistory(); !slices.Equal(h, want) {
		t.Errorf("history:\n got %v\nwant %v", h, want)
	}
}

// TestChangeTrigger is scenario D3 in the store: several fields change in one transaction, each recorded as its own
// change; one already at its value records nothing; a next review on a fired trigger takes the fire back with the
// others; a review period that is not one changes nothing at all.
func TestChangeTrigger(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "h1")}})
	e.onTrigger("a", "car-sold", "", "")
	str := func(v string) *string { return &v }

	e.s.changed = false
	if _, err := e.s.ChangeTrigger(e.ctx, "car-sold", TriggerChange{Description: str(" the V5C is sent "),
		Review: str("monthly"), NextReview: str("2027-01-01")}, triggerNow); err == nil {
		t.Error("a review that is not a period was taken")
	}
	old, err := e.s.ChangeTrigger(e.ctx, "car-sold", TriggerChange{Description: str(" the V5C is sent "),
		Review: str("3m"), NextReview: str("2027-01-01")}, triggerNow)
	if err != nil || old.NextReview != "2027-03-06" || old.Description != "" {
		t.Fatalf("change: %+v, %v", old, err)
	}
	tr, _ := e.s.Trigger(e.ctx, "car-sold")
	if tr.Description != "the V5C is sent" || tr.Review != "3m" || tr.NextReview != "2027-01-01" || tr.Fired != "" {
		t.Errorf("after the change: %+v", tr)
	}
	if !e.s.changed {
		t.Error("the change was not noted for the run's snapshot")
	}

	e.s.changed = false
	if _, err := e.s.ChangeTrigger(e.ctx, "car-sold", TriggerChange{Description: str("the V5C is sent"),
		NextReview: str("2027-01-01")}, triggerNow); err != nil {
		t.Fatal(err)
	}
	if e.s.changed {
		t.Error("a change to the values already there wrote")
	}

	if _, err := e.s.FireTrigger(e.ctx, "car-sold", "2026-12-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	if old, err = e.s.ChangeTrigger(e.ctx, "car-sold", TriggerChange{Review: str("1y"),
		NextReview: str("2027-01-01")}, triggerNow); err != nil || old.Fired != "2026-12-01" {
		t.Fatalf("un-fire: %+v, %v", old, err)
	}
	if tr, _ = e.s.Trigger(e.ctx, "car-sold"); tr.Fired != "" || tr.Review != "1y" || tr.NextReview != "2027-01-01" {
		t.Errorf("after the un-fire: %+v", tr)
	}
	if got := e.files(triggerToday)["a"]; got.Status != StatusWaiting {
		t.Errorf("a after the un-fire: %+v", got.Status)
	}
	want := []string{"description car-sold >the V5C is sent 0", "next car-sold 2027-03-06>2027-01-01 0",
		"fired car-sold >2026-12-01 1", "review car-sold 3m>1y 0", "fired car-sold 2026-12-01> 1"}
	if h := e.triggerHistory(); !slices.Equal(h, want) {
		t.Errorf("history:\n got %v\nwant %v", h, want)
	}
}

// TestMoveTrigger is scenario E1: into a new name a rename, the files keeping their dates; into an existing trigger
// a merge, the files taking its state, worked out again, with a review row each, and the old trigger removed.
func TestMoveTrigger(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "h1"), f("b", "h2"), f("deleted", "h3")}})
	e.addTrigger(NewTrigger{Name: "car-sodl"})
	e.onTrigger("deleted", "car-sodl", "", "")
	deleted := e.known()["deleted"]
	if _, err := e.s.db.Exec(`UPDATE files SET deleted_utc = 'x' WHERE id = ?`, deleted.FileID); err != nil {
		t.Fatal(err)
	}
	e.apply(Changes{Close: []int64{deleted.PathID}})
	e.addTrigger(NewTrigger{Name: "car-sold"})
	e.onTrigger("a", "car-sodl", "1y", "")
	if _, err := e.s.FireTrigger(e.ctx, "car-sold", "2026-03-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	e.onTrigger("b", "car-sold", "", "")

	p, err := e.s.PreviewMoveTrigger(e.ctx, "car-sodl", "car-gone", triggerToday)
	if err != nil || p.NeedsAsking() || p.To.Name != "car-gone" || p.Files != 1 {
		t.Errorf("preview rename: %+v, %v", p, err)
	}
	if n, err := e.s.MoveTrigger(e.ctx, "car-sodl", "Car-Gone", triggerNow); err != nil || n != 1 {
		t.Fatalf("rename: %d, %v", n, err)
	}
	if it := e.files(triggerToday)["a"]; it.Trigger != "car-gone" || it.TriggerAfter != "1y" ||
		it.Status != StatusWaiting {
		t.Errorf("renamed: %+v", it)
	}

	p, err = e.s.PreviewMoveTrigger(e.ctx, "car-gone", "car-sold", triggerToday)
	if err != nil || len(p.Sooner) != 1 || p.Sooner[0].KeepUntil != "2027-03-01" {
		t.Errorf("preview merge: %+v, %v", p, err)
	}
	if _, err := e.s.MoveTrigger(e.ctx, "car-gone", "car-sold", triggerNow); err != nil {
		t.Fatal(err)
	}
	if it := e.files(triggerToday)["a"]; it.Trigger != "car-sold" || it.TriggerAfter != "1y" ||
		it.KeepUntil != "2027-03-01" || it.Status != StatusKept {
		t.Errorf("merged: %+v", it)
	}
	if _, err := e.s.Trigger(e.ctx, "car-gone"); !errors.Is(err, ErrNoTrigger) {
		t.Errorf("merged from: %v, want it removed", err)
	}
	if got := rawQueryString(t, e.db, `SELECT t.name || ' ' || coalesce(f.keep_until, 'none') FROM files f
		JOIN triggers t ON t.id = f.trigger_id WHERE f.id = `+strconv.FormatInt(deleted.FileID, 10)); got != "car-sold none" {
		t.Errorf("the deleted file: %s, want moved to car-sold, its keep_until as it was", got)
	}
	cells := rawStrings(t, e.db, `SELECT rv.trigger FROM reviews rv JOIN review_batches b ON b.id = rv.batch_id
		WHERE b.command = 'triggers' ORDER BY rv.id`)
	if want := []string{"1y after car-gone", "1y after car-sold"}; !slices.Equal(cells, want) {
		t.Errorf("review cells %v, want %v", cells, want)
	}
	if _, err := e.s.MoveTrigger(e.ctx, "car-sold", "7y", triggerNow); !errors.Is(err, ErrTriggerName) {
		t.Errorf("move to a bad name: %v", err)
	}
}

// TestRemoveTrigger is scenario E2: removing a waiting or a fired trigger in use, the files fall back to their
// retention (blank: undated again); a missing file forgets it too.
func TestRemoveTrigger(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("blank", "h1"), f("dated", "h2"), f("w", "h3"), f("gone", "h4")}})
	e.setOwn("dated", "", "2030-01-01")
	e.addTrigger(NewTrigger{Name: "car-sold"})
	e.addTrigger(NewTrigger{Name: "lease"})
	for _, p := range []string{"blank", "dated", "gone"} {
		e.onTrigger(p, "car-sold", "", "")
	}
	e.onTrigger("w", "lease", "", "")
	if _, err := e.s.FireTrigger(e.ctx, "car-sold", "2026-03-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	gone := e.known()["gone"]
	e.apply(Changes{Close: []int64{gone.PathID}})

	p, err := e.s.PreviewRemoveTrigger(e.ctx, "car-sold", triggerToday)
	if err != nil || len(p.Later) != 2 || p.Files != 2 {
		t.Errorf("preview remove: %+v, %v", p, err)
	}
	var ends []string
	for _, f := range p.All {
		ends = append(ends, fmt.Sprintf("%s %s>%s%s", f.Path, f.Before.Cell, f.After.Cell, f.After.Needs))
	}
	if want := []string{"blank 2026-03-01>" + string(StatusUndated), "dated 2026-03-01>2030-01-01"}; !slices.Equal(ends,
		want) || p.NeedRetention != 1 {
		t.Errorf("preview remove: ends %q, need a retention %d; want %q, 1", ends, p.NeedRetention, want)
	}
	if n, err := e.s.RemoveTrigger(e.ctx, "car-sold", triggerNow); err != nil || n != 2 {
		t.Fatalf("remove: %d, %v", n, err)
	}
	if n, err := e.s.RemoveTrigger(e.ctx, "lease", triggerNow); err != nil || n != 1 {
		t.Fatalf("remove waiting: %d, %v", n, err)
	}
	fs := e.files(triggerToday)
	for p, want := range map[string]string{"blank": " undated", "dated": "2030-01-01 kept", "w": " undated"} {
		if got := fs[p].KeepUntil + " " + string(fs[p].Status); got != want || fs[p].Trigger != "" {
			t.Errorf("%s: %s, trigger %q; want %s and none", p, got, fs[p].Trigger, want)
		}
	}
	if got := rawQueryString(t, e.db, `SELECT coalesce(trigger_id, 'none') || ' ' || coalesce(keep_until, 'none')
		FROM files WHERE id = `+strconv.FormatInt(gone.FileID, 10)); got != "none none" {
		t.Errorf("the missing file: %s, want no trigger and no date", got)
	}
	if ts, _ := e.s.Triggers(e.ctx); len(ts) != 0 {
		t.Errorf("triggers left: %+v", ts)
	}
	if h := e.triggerHistory(); !slices.Equal(h[len(h)-2:], []string{"remove car-sold 2026-03-01> 3",
		"remove lease > 0"}) {
		t.Errorf("history %v", h)
	}
}

// TestRemoveSpentTriggers is scenario E3: a run that deleted the last present file of a fired trigger removes it;
// a fired trigger with a file left, and a waiting one with none, stay.
func TestRemoveSpentTriggers(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "h1"), f("b", "h2"), f("c", "h3"), f("d", "h4")}})
	for _, n := range []string{"car-sold", "house-sold", "lease"} {
		e.addTrigger(NewTrigger{Name: n})
	}
	e.onTrigger("a", "car-sold", "", "")
	e.onTrigger("b", "house-sold", "", "")
	e.onTrigger("c", "house-sold", "", "")
	e.onTrigger("d", "lease", "", "")
	for _, n := range []string{"car-sold", "house-sold"} {
		if _, err := e.s.FireTrigger(e.ctx, n, "2026-03-01", triggerNow); err != nil {
			t.Fatal(err)
		}
	}
	k := e.known()
	var deleted []int64
	for _, p := range []string{"a", "b", "d"} {
		deleted = append(deleted, k[p].FileID)
	}
	if _, err := e.s.db.Exec(`UPDATE files SET deleted_utc = 'x' WHERE id IN (?, ?, ?)`, deleted[0], deleted[1],
		deleted[2]); err != nil {
		t.Fatal(err)
	}
	e.apply(Changes{Close: []int64{k["a"].PathID, k["b"].PathID, k["d"].PathID}})

	spent, err := e.s.RemoveSpentTriggers(e.ctx, deleted, triggerNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(spent) != 1 || spent[0].Name != "car-sold" || spent[0].Fired != "2026-03-01" {
		t.Errorf("removed %+v, want car-sold", spent)
	}
	var names []string
	ts, _ := e.s.Triggers(e.ctx)
	for _, tr := range ts {
		names = append(names, tr.Name)
	}
	if want := []string{"house-sold", "lease"}; !slices.Equal(names, want) {
		t.Errorf("left %v, want %v", names, want)
	}
	if got := rawQueryString(t, e.db, `SELECT coalesce(trigger_id, 'none') || ' ' || keep_until FROM files
		WHERE id = `+strconv.FormatInt(k["a"].FileID, 10)); got != "none 2026-03-01" {
		t.Errorf("the deleted file: %s, want no trigger, its date kept", got)
	}
	if h := e.triggerHistory(); h[len(h)-1] != "auto-removed car-sold 2026-03-01> 0" {
		t.Errorf("history %v", h)
	}
	if spent, err := e.s.RemoveSpentTriggers(e.ctx, nil, triggerNow); err != nil || spent != nil {
		t.Errorf("nothing deleted: %v, %v", spent, err)
	}
}

// TestTriggerFilter is scenario D2's choice of triggers: --waiting, --due and --fired list the triggers matching any
// of them, and none lists every trigger.
func TestTriggerFilter(t *testing.T) {
	due := Trigger{Name: "due", NextReview: triggerToday}
	later := Trigger{Name: "later", NextReview: "2027-03-06"}
	fired := Trigger{Name: "fired", NextReview: "2026-01-01", Fired: "2026-03-01"}
	for _, tc := range []struct {
		name string
		f    TriggerFilter
		want []string
	}{
		{"none", TriggerFilter{}, []string{"due", "later", "fired"}},
		{"waiting", TriggerFilter{Waiting: true}, []string{"due", "later"}},
		{"due", TriggerFilter{Due: true}, []string{"due"}},
		{"fired", TriggerFilter{Fired: true}, []string{"fired"}},
		{"due or fired", TriggerFilter{Due: true, Fired: true}, []string{"due", "fired"}},
	} {
		var got []string
		for _, tr := range []Trigger{due, later, fired} {
			if tc.f.Matches(tr, triggerToday) {
				got = append(got, tr.Name)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: lists %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestDueTriggers is scenario D1's choice: the waiting triggers whose next review is today or past, by name; a fired
// trigger is never due.
func TestDueTriggers(t *testing.T) {
	e := newReviewEnv(t)
	for _, nt := range []NewTrigger{{Name: "terms-v2", NextReview: "2026-12-01"}, {Name: "car-sold",
		NextReview: triggerToday}, {Name: "lease", NextReview: "2026-12-07"}, {Name: "house-sold",
		NextReview: "2026-11-01"}} {
		e.addTrigger(nt)
	}
	if _, err := e.s.FireTrigger(e.ctx, "house-sold", "2026-11-02", triggerNow); err != nil {
		t.Fatal(err)
	}
	ts, err := e.s.DueTriggers(e.ctx, triggerToday)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tr := range ts {
		names = append(names, tr.Name)
	}
	if want := []string{"car-sold", "terms-v2"}; !slices.Equal(names, want) {
		t.Errorf("due %v, want %v", names, want)
	}
}

// TestDeleteRunRemovesSpentTriggers is scenario E3 through a delete run: the run remembers the files it deleted, so a
// fired trigger goes with its last file, not before; a file found changed is not deleted and keeps its trigger.
func TestDeleteRunRemovesSpentTriggers(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "h1"), f("b", "h2"), f("c", "h3")}})
	k := e.known()
	for _, x := range []struct{ path, trigger string }{{"a", "car-sold"}, {"b", "car-sold"}, {"c", "lease"}} {
		if res, err := e.s.SetFiles(e.ctx, []int64{k[x.path].FileID}, SetValues{Trigger: x.trigger, SetTrigger: true},
			triggerNow, triggerToday, SetOptions{Confirm: func(SetResult) bool { return true }}); err != nil ||
			!res.Applied {
			t.Fatalf("set %s: %+v, %v", x.path, res, err)
		}
	}
	for _, n := range []string{"car-sold", "lease"} {
		if _, err := e.s.FireTrigger(e.ctx, n, "2026-03-01", triggerNow); err != nil {
			t.Fatal(err)
		}
	}
	cs, err := e.s.Candidates(e.ctx, triggerToday, Filter{})
	if err != nil || len(cs) != 3 {
		t.Fatalf("candidates = %d, %v; want 3", len(cs), err)
	}
	c := map[string]Candidate{}
	for _, x := range cs {
		c[x.Path] = x
	}
	spent := func(run *DeleteRun) []string {
		t.Helper()
		ts, err := run.RemoveSpentTriggers(e.ctx, triggerNow)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tr := range ts {
			names = append(names, tr.Name)
		}
		return names
	}

	run := e.s.BeginDeleteRun(triggerNow)
	if err := run.Deleted(e.ctx, c["a"], triggerNow); err != nil {
		t.Fatal(err)
	}
	if err := run.Changed(e.ctx, c["c"], FileUpdate{FileID: c["c"].FileID, Size: 9, Hash: "h9"}); err != nil {
		t.Fatal(err)
	}
	if got := spent(run); got != nil {
		t.Errorf("first run removed %v; want none: b still uses car-sold, c lease", got)
	}
	run = e.s.BeginDeleteRun(triggerNow)
	if err := run.Deleted(e.ctx, c["b"], triggerNow); err != nil {
		t.Fatal(err)
	}
	if got := spent(run); !slices.Equal(got, []string{"car-sold"}) {
		t.Errorf("second run removed %v; want car-sold", got)
	}
	if _, err := e.s.Trigger(e.ctx, "lease"); err != nil {
		t.Errorf("lease: %v; want it kept", err)
	}
}

// TestReviewsRecordTheTriggerCell: every review row records the file's trigger cell as it is after the change, so
// the cell is published as a file decision (docs/design/triggers.md, Sharing): a retention set by dispose, a policy
// moved, a trigger renamed; and a trigger removed records each of its files with none, so they forget it on the
// other devices too. A delete run's removal of a spent trigger records nothing. Values reads the cell.
func TestReviewsRecordTheTriggerCell(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "h1"), f("b", "h2"), f("c", "h3")}})
	k := e.known()
	if err := e.s.AddPolicy(e.ctx, "bills", "5y", triggerNow); err != nil {
		t.Fatal(err)
	}
	e.onTrigger("a", "car-sold", "1y", "")
	e.onTrigger("b", "car-sold", "", "")
	e.onPolicy("b", "bills", "2025-01-01")
	cur, err := e.s.Latest(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetRetention(e.ctx, k["a"].FileID, "2030-01-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.MovePolicy(e.ctx, "bills", "invoices", triggerNow); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.MoveTrigger(e.ctx, "car-sold", "car-sale", triggerNow); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := e.s.Values(e.ctx, k["a"].FileID); err != nil || !ok || v.Trigger != "1y after car-sale" {
		t.Errorf("values of a: %+v, %v, %v", v, ok, err)
	}
	if _, err := e.s.RemoveTrigger(e.ctx, "car-sale", triggerNow); err != nil {
		t.Fatal(err)
	}
	evs, err := e.s.ReviewsSince(e.ctx, cur.Reviews)
	if err != nil {
		t.Fatal(err)
	}
	name := map[int64]string{k["a"].FileID: "a", k["b"].FileID: "b", k["c"].FileID: "c"}
	var got []string
	for _, ev := range evs {
		got = append(got, name[ev.FileID]+" "+ev.Retention+" "+ev.Trigger)
	}
	want := []string{"a 2030-01-01 1y after car-sold", "b invoices car-sold", "a 2030-01-01 1y after car-sale",
		"b invoices car-sale", "a 2030-01-01 ", "b invoices "}
	if !slices.Equal(got, want) {
		t.Errorf("reviews:\n got %q\nwant %q", got, want)
	}
	if v, _, _ := e.s.Values(e.ctx, k["a"].FileID); v.Trigger != "" {
		t.Errorf("values of a after the removal: trigger %q", v.Trigger)
	}

	// A spent trigger removed by a delete run: no review row.
	e.onTrigger("c", "lease", "", "2026-01-01")
	before, _ := e.s.Latest(e.ctx)
	if _, err := e.s.db.Exec(`UPDATE files SET deleted_utc = 'x' WHERE id = ?`, k["c"].FileID); err != nil {
		t.Fatal(err)
	}
	if ts, err := e.s.RemoveSpentTriggers(e.ctx, []int64{k["c"].FileID}, triggerNow); err != nil || len(ts) != 1 {
		t.Fatalf("spent: %+v, %v", ts, err)
	}
	if evs, _ := e.s.ReviewsSince(e.ctx, before.Reviews); len(evs) != 0 {
		t.Errorf("a spent trigger's removal recorded reviews: %+v", evs)
	}
}

// TestTriggerConflictKeepsAFile: a file whose trigger cell is in conflict is never a delete candidate, as one whose
// date or retention is (docs/design/triggers.md, Sharing); a tag in conflict does not keep it.
func TestTriggerConflictKeepsAFile(t *testing.T) {
	for _, c := range []struct {
		keys []string
		want bool
	}{{nil, false}, {[]string{"tag:a:b"}, false}, {[]string{"date"}, true}, {[]string{"retention"}, true},
		{[]string{"tag:a:b", "trigger"}, true}} {
		if got := decisionInConflict(c.keys); got != c.want {
			t.Errorf("%v: %v, want %v", c.keys, got, c.want)
		}
	}
}

// TestTriggerChangesToPublish: the trigger changes made here are read back for the journals, past the cursor, until
// marked as applying another device's; Latest moves the cursor past them; a delete run's removal is told apart.
func TestTriggerChangesToPublish(t *testing.T) {
	e := newReviewEnv(t)
	start, err := e.s.Latest(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.addTrigger(NewTrigger{Name: "car-sold"})
	if _, err := e.s.MoveTrigger(e.ctx, "car-sold", "car-sale", triggerNow); err != nil {
		t.Fatal(err)
	}
	evs, err := e.s.TriggerChangesSince(e.ctx, start.TriggerChanges)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range evs {
		got = append(got, ev.Kind+" "+ev.Trigger+">"+ev.New)
	}
	if want := []string{"add car-sold>", "rename car-sold>car-sale"}; !slices.Equal(got, want) {
		t.Errorf("changes %q, want %q", got, want)
	}
	mid, _ := e.s.Latest(e.ctx)
	if mid.TriggerChanges != evs[1].ID {
		t.Errorf("latest %d, want %d", mid.TriggerChanges, evs[1].ID)
	}
	if _, err := e.s.FireTrigger(e.ctx, "car-sale", "2026-03-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	if err := e.s.MarkTriggerChangesJournal(e.ctx, mid.TriggerChanges); err != nil {
		t.Fatal(err)
	}
	if evs, _ := e.s.TriggerChangesSince(e.ctx, start.TriggerChanges); len(evs) != 2 {
		t.Errorf("after marking the fire as another device's: %+v", evs)
	}

	e.apply(Changes{New: []NewFile{f("a", "h1")}})
	e.onTrigger("a", "car-sale", "", "")
	for _, c := range []struct {
		name string
		want bool
	}{{"car-sale", false}, {"never", false}} {
		if got, err := e.s.TriggerAutoRemoved(e.ctx, c.name); err != nil || got != c.want {
			t.Errorf("%s auto-removed: %v, %v", c.name, got, err)
		}
	}
	a := e.known()["a"].FileID
	if _, err := e.s.db.Exec(`UPDATE files SET deleted_utc = 'x' WHERE id = ?`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.RemoveSpentTriggers(e.ctx, []int64{a}, triggerNow); err != nil {
		t.Fatal(err)
	}
	if got, err := e.s.TriggerAutoRemoved(e.ctx, "car-sale"); err != nil || !got {
		t.Errorf("car-sale after the delete run: %v, %v", got, err)
	}
}

// TestMarkReviewsJournal: the reviews a change from the journal made are not read back for the journals.
func TestMarkReviewsJournal(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "h1")}})
	e.onTrigger("a", "car-sold", "", "")
	before, _ := e.s.Latest(e.ctx)
	if _, err := e.s.MoveTrigger(e.ctx, "car-sold", "car-sale", triggerNow); err != nil {
		t.Fatal(err)
	}
	if evs, _ := e.s.ReviewsSince(e.ctx, before.Reviews); len(evs) != 1 {
		t.Fatalf("reviews of the move: %+v", evs)
	}
	if err := e.s.MarkReviewsJournal(e.ctx, before.Reviews); err != nil {
		t.Fatal(err)
	}
	if evs, _ := e.s.ReviewsSince(e.ctx, before.Reviews); len(evs) != 0 {
		t.Errorf("reviews of the move after marking: %+v", evs)
	}
}

// TestLastTriggerChangeUsesItsIndex: a trigger's last change, read for each trigger in a journal at every publish, is
// searched through ix_trigger_changes_trigger, never a scan of the whole history.
func TestLastTriggerChangeUsesItsIndex(t *testing.T) {
	ctx := context.Background()
	s := mustOpen(t, Options{DBPath: tempDB(t)})
	defer mustClose(t, s)
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	plan := queryPlan(ctx, t, conn, lastTriggerChangeQuery, "car-sold")
	if !slices.ContainsFunc(plan, func(l string) bool {
		return strings.HasPrefix(l, "SEARCH") && strings.Contains(l, "INDEX ix_trigger_changes_trigger")
	}) {
		t.Errorf("trigger_changes is not searched through its index:\n%s", strings.Join(plan, "\n"))
	}
}
