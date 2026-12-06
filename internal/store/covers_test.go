package store

import (
	"database/sql"
	"maps"
	"time"

	"github.com/alansav/filo/internal/covers"
	"strconv"
	"strings"
	"testing"
)

// The dates a file covers (docs/design/covers.md): the register and store, slice 2.

// dropCovers removes what schema 28 added, for a test that rebuilds schema 27.
const dropCovers = `ALTER TABLE files DROP COLUMN covers_to;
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

var coversNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

const coversToday = "2026-12-06"

// onCover gives the file at path the cover WHEN, straight in the register. Its keep_until is not
// worked out again.
func (e *reviewEnv) onCover(path, when string) {
	e.t.Helper()
	c, err := covers.Parse(when)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.s.db.Exec(`UPDATE files SET covers_from = ?, covers_to = ? WHERE id = ?`, nullString(c.From),
		nullString(c.To), e.known()[path].FileID); err != nil {
		e.t.Fatal(err)
	}
}

// TestKeepUntilCovered is the rule of scenarios B1 and B2: a period counts from the later of file_date and the
// cover's end, needs no file_date with a cover, and gives none while the cover has no end; a date, forever and a
// blank retention are not affected.
func TestKeepUntilCovered(t *testing.T) {
	for _, tc := range []struct {
		fileDate, covers, retention, want string
		err                               bool
	}{
		{"2026-12-06", "2026-12-14..2027-12-13", "1y", "2028-12-13", false},
		{"2026-11-02", "2026-10", "7y", "2033-11-02", false},
		{"", "2025-04-06..2026-04-05", "6y", "2032-04-05", false},
		{"2026-12-06", "2026-12-06..", "1y", "", false},
		{"", "2026-12-06..", "1y", "", false},
		{"2026-12-06", "2026-12-06..", "2030-01-01", "2030-01-01", false},
		{"2026-12-06", "2026-12-06..", Forever, Forever, false},
		{"2026-12-06", "..2026-03", "1y", "2027-12-06", false},
		{"2026-12-06", "2026-12", "", "", false},
		{"2026-01-31", "", "1m", "2026-02-28", false},
		{"", "", "1y", "", true},
	} {
		c, err := covers.Parse(tc.covers)
		if err != nil {
			t.Fatal(err)
		}
		got, err := KeepUntilCovered(tc.fileDate, c.To, tc.retention)
		if got != tc.want || (err != nil) != tc.err {
			t.Errorf("KeepUntilCovered(%q, %q, %q) = %q, %v; want %q (error %v)", tc.fileDate, tc.covers,
				tc.retention, got, err, tc.want, tc.err)
		}
	}
}

// TestCoversStatus is scenarios B1, B2 and B4 in the statuses: a period with an open cover, its own or its policy's,
// is in force, which needs no decision; a cover lets a policy's period count with no file_date; a fixed date or
// forever with an open cover keeps its status; a fired trigger gives a file in force its date.
func TestCoversStatus(t *testing.T) {
	e := newReviewEnv(t)
	names := []string{"open", "policy-open", "policy-closed", "dated", "forever", "fired", "none"}
	var nf []NewFile
	for i, n := range names {
		nf = append(nf, f(n, "h"+strconv.Itoa(i)))
	}
	e.apply(Changes{New: nf})
	if err := e.s.AddPolicy(e.ctx, "bills", "1y", coversNow); err != nil {
		t.Fatal(err)
	}
	for n, ret := range map[string]string{"open": "1y", "dated": "2030-01-01", "forever": Forever, "fired": "1y"} {
		if _, err := e.s.db.Exec(`UPDATE files SET retention = ? WHERE id = ?`, ret, e.known()[n].FileID); err != nil {
			t.Fatal(err)
		}
	}
	e.onPolicy("policy-open", "bills", "")
	e.onPolicy("policy-closed", "bills", "")
	for _, n := range []string{"open", "policy-open", "dated", "forever", "fired"} {
		e.onCover(n, "2026-12-06..")
	}
	e.onCover("policy-closed", "2026-04-06..2027-04-05")
	e.onTrigger("fired", "prius-sold", "", "2026-11-01")
	if _, err := workOut(e, `1`); err != nil {
		t.Fatal(err)
	}

	want := map[string]struct {
		status Status
		keep   string
	}{
		"open":          {StatusInForce, ""},
		"policy-open":   {StatusInForce, ""},
		"policy-closed": {StatusKept, "2028-04-05"},
		"dated":         {StatusKept, "2030-01-01"},
		"forever":       {StatusForever, Forever},
		"fired":         {StatusChanged, "2026-11-01"},
		"none":          {StatusUndated, ""},
	}
	fs := e.files(coversToday)
	for _, n := range names {
		if got := fs[n]; got.Status != want[n].status || got.KeepUntil != want[n].keep {
			t.Errorf("%s: %s, keep_until %q; want %s, %q", n, got.Status, got.KeepUntil, want[n].status, want[n].keep)
		}
	}
	if StatusInForce.NeedsDecision() {
		t.Error("in force needs a decision")
	}
	if c := fs["open"].Cover(); c.String() != "2026-12-06.." || !c.Open() {
		t.Errorf("open: cover %q", c)
	}
	// In the combined CSV and a trigger's lists, a file in force reads "in force"; any other its keep_until.
	for _, n := range names {
		cell := want[n].keep
		if want[n].status == StatusInForce {
			cell = KeepUntilInForce
		}
		if got := fs[n].KeepUntilCell(); got != cell {
			t.Errorf("%s: keep_until cell %q, want %q", n, got, cell)
		}
		if got := fs[n].Until(); cell != "" && got.Cell != cell {
			t.Errorf("%s: until %+v, want %q", n, got, cell)
		}
	}
}

// workOut works out again the keep_until of the files cond selects, in one transaction.
func workOut(e *reviewEnv, cond string, args ...any) (int64, error) {
	tx, err := e.s.db.BeginTx(e.ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n, err := workOutKeepUntil(e.ctx, tx, cond, args...)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// TestRetentionsCountFromTheCover: every way of setting a retention counts a period from the cover's end, with no
// file_date needed (filo file set, filo update, a retention typed at filo dispose, a change of policy), and closing an
// open cover in the past leaves the file past its date when worked out again (scenario B3).
func TestRetentionsCountFromTheCover(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("set", "h1"), f("dispose", "h2"), f("policy", "h3"), f("update", "h4"),
		f("set-open", "h5"), f("closed", "h6")}})
	k := e.known()
	e.onCover("set", "2026-12-14..2027-12-13")
	e.onCover("dispose", "2025-04-06..2026-04-05")
	e.onCover("policy", "2026-10")
	e.onCover("update", "2026")
	e.onCover("set-open", "2026-12-06..")
	e.onCover("closed", "2019-01-01..")
	set := func(path, fileDate, retention string) {
		t.Helper()
		res, err := e.s.SetFiles(e.ctx, []int64{k[path].FileID}, SetValues{FileDate: fileDate, SetFileDate: true,
			Retention: retention, SetRetention: true}, coversNow, coversToday,
			SetOptions{Confirm: func(SetResult) bool { return true }})
		if err != nil || !res.Applied {
			t.Fatalf("set %s: %+v, %v", path, res, err)
		}
	}
	set("set", "2026-12-06", "1y")
	set("set-open", "", "1y")
	// filo dispose's new retention on the file in force says so.
	if got, err := e.s.SetRetention(e.ctx, k["set-open"].FileID, "2y", coversNow); err != nil ||
		got != (RetentionSet{Value: "2y"}) || !got.InForce() {
		t.Fatalf("set-open: %+v, %v; want in force with 2y", got, err)
	}
	set("set-open", "", "1y")
	if set, err := e.s.SetRetention(e.ctx, k["dispose"].FileID, "6y", coversNow); err != nil || set.InForce() {
		t.Fatalf("dispose: %+v, %v; want a keep_until", set, err)
	}
	if err := e.s.AddPolicy(e.ctx, "bills", "7y", coversNow); err != nil {
		t.Fatal(err)
	}
	e.onPolicy("policy", "bills", "2026-11-02")
	e.onPolicy("closed", "bills", "")
	e.workOut("bills")

	ex, _ := e.export(coversToday, coversNow)
	if _, err := e.update([]RetentionRow{{Line: 2, ExportID: ex, FileID: k["update"].FileID, Retention: "1m"}},
		coversNow, coversToday, false, func(FilesPending) bool { return true }); err != nil {
		t.Fatal(err)
	}

	// Every review records the cover as it is: one typed at filo dispose, and one recorded as the file stands.
	for _, p := range []string{"dispose", "policy"} {
		tx, err := e.s.db.BeginTx(e.ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		batch, err := newBatch(e.ctx, tx, coversNow, "set", "")
		if err == nil {
			err = reviewAsIs(e.ctx, tx, batch, k[p].FileID)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
	}
	for p, w := range map[string][]string{"dispose": {"2025-04-06..2026-04-05", "2025-04-06..2026-04-05"},
		"policy": {"2026-10"}} {
		got, err := queryAll(e.ctx, e.s.db, func(rows *sql.Rows) (string, error) {
			var c sql.NullString
			err := rows.Scan(&c)
			return c.String, err
		}, `SELECT covers FROM reviews WHERE file_id = ? ORDER BY id`, k[p].FileID)
		if err != nil || strings.Join(got, " ") != strings.Join(w, " ") {
			t.Errorf("%s: reviews' covers %q, %v; want %q", p, got, err, w)
		}
	}

	want := map[string]string{"set": "2028-12-13", "dispose": "2032-04-05", "policy": "2033-11-02",
		"update": "2027-01-31", "set-open": "", "closed": ""}
	fs := e.files(coversToday)
	for p, w := range want {
		if got := fs[p].KeepUntil; got != w {
			t.Errorf("%s: keep_until %q, want %q", p, got, w)
		}
	}
	if got := fs["set-open"].Status; got != StatusInForce {
		t.Errorf("set-open: %s, want in force", got)
	}

	// B3: the open cover closed in the past: worked out again, the file is past its date.
	e.onCover("closed", "2019-01")
	if _, err := workOut(e, `f.id = ?`, k["closed"].FileID); err != nil {
		t.Fatal(err)
	}
	if got := e.files(coversToday)["closed"]; got.KeepUntil != "2026-01-31" || got.Status != StatusExpired {
		t.Errorf("closed: %s, keep_until %q; want expired, 2026-01-31", got.Status, got.KeepUntil)
	}
}

// TestPoliciesCountTheCover: a file on a period policy with a cover and no file_date needs no file_date, so the
// policy list does not count it, and removing the policy (once the file is missing) leaves it its retention, which
// still has the cover to count from.
func TestPoliciesCountTheCover(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("covered", "h1"), f("undated", "h2"), f("dated", "h3")}})
	if err := e.s.AddPolicy(e.ctx, "bills", "7y", coversNow); err != nil {
		t.Fatal(err)
	}
	e.onCover("covered", "2026-10")
	e.onPolicy("covered", "bills", "")
	e.onPolicy("undated", "bills", "")
	e.onPolicy("dated", "bills", "2026-01-01")
	e.workOut("bills")
	p, err := e.s.Policy(e.ctx, "bills")
	if err != nil || p.Files != 3 || p.NoFileDate != 1 {
		t.Errorf("bills: %d files, %d without a file_date (%v); want 3 and 1, only undated", p.Files, p.NoFileDate,
			err)
	}

	k := e.known()
	e.apply(Changes{Close: []int64{k["covered"].PathID, k["undated"].PathID, k["dated"].PathID}})
	if err := e.s.RemovePolicy(e.ctx, "bills", coversNow); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"covered": "7y 2033-10-31", "undated": "none none",
		"dated": "7y 2033-01-01"} {
		var got string
		if err := e.s.db.QueryRow(`SELECT coalesce(retention, 'none') || ' ' || coalesce(keep_until, 'none')
			FROM files WHERE id = ?`, e.knownAll(path)).Scan(&got); err != nil || got != want {
			t.Errorf("%s after removing bills: retention and keep_until %s (%v), want %s", path, got, err, want)
		}
	}
}

// TestSetCovers is the store side of scenario D2: filo file set --covers sets a cover and works keep_until out again
// from it, records it in the review history, and asks before replacing or clearing one; a cover a period counts from
// cannot be cleared from a file with no file_date.
func TestSetCovers(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("dated", "h1"), f("undated", "h2")}})
	k := e.known()
	when := func(s string) covers.Cover {
		c, err := covers.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	asked := 0
	set := func(path string, v SetValues, confirm bool) SetResult {
		t.Helper()
		res, err := e.s.SetFiles(e.ctx, []int64{k[path].FileID}, v, coversNow, coversToday,
			SetOptions{Confirm: func(SetResult) bool { asked++; return confirm }})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	check := func(path, keep string, status Status, cover string) {
		t.Helper()
		got := e.files(coversToday)[path]
		if got.KeepUntil != keep || got.Status != status || got.Cover().String() != cover {
			t.Errorf("%s: %s, keep_until %q, covers %q; want %s, %q, %q", path, got.Status, got.KeepUntil,
				got.Cover(), status, keep, cover)
		}
	}
	lastReview := func(path string) string {
		t.Helper()
		var c sql.NullString
		if err := e.s.db.QueryRow(`SELECT covers FROM reviews WHERE file_id = ? ORDER BY id DESC LIMIT 1`,
			k[path].FileID).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c.String
	}

	// A cover with a period and a file_date, given together: nothing stored is replaced, so nothing is asked.
	res := set("dated", SetValues{FileDate: "2026-12-06", SetFileDate: true, Retention: "1y", SetRetention: true,
		Covers: when("2026-12-14..2027-12-13"), SetCovers: true}, true)
	if !res.Applied || asked != 0 || res.Rows[0].Until != "2028-12-13" {
		t.Fatalf("set: applied %v, asked %d, until %q", res.Applied, asked, res.Rows[0].Until)
	}
	check("dated", "2028-12-13", StatusKept, "2026-12-14..2027-12-13")
	if c := lastReview("dated"); c != "2026-12-14..2027-12-13" {
		t.Errorf("review covers %q", c)
	}
	// The same cover again: unchanged.
	if res := set("dated", SetValues{Covers: when("2026-12-14..2027-12-13"), SetCovers: true}, true); res.Changed() != 0 {
		t.Errorf("the same cover: %d changed", res.Changed())
	}
	// Another cover replaces it: asked, and declined writes nothing.
	res = set("dated", SetValues{Covers: when("2026-12-06.."), SetCovers: true}, false)
	if !res.Replacing() || res.Applied || asked != 1 || res.Rows[0].Until != KeepUntilInForce {
		t.Errorf("replace declined: replacing %v, applied %v, asked %d, until %q", res.Replacing(), res.Applied,
			asked, res.Rows[0].Until)
	}
	check("dated", "2028-12-13", StatusKept, "2026-12-14..2027-12-13")
	set("dated", SetValues{Covers: when("2026-12-06.."), SetCovers: true}, true)
	check("dated", "", StatusInForce, "2026-12-06..")
	// Cleared: asked, and the period counts from the file_date again.
	res = set("dated", SetValues{SetCovers: true}, true)
	if !res.Applied || !res.Replacing() {
		t.Errorf("clear: applied %v, replacing %v", res.Applied, res.Replacing())
	}
	check("dated", "2027-12-06", StatusKept, "")
	if c := lastReview("dated"); c != "" {
		t.Errorf("review covers after clearing: %q", c)
	}

	// With no file_date, a period counts from the cover alone, which then cannot be cleared.
	set("undated", SetValues{Retention: "6y", SetRetention: true, Covers: when("2025-04-06..2026-04-05"),
		SetCovers: true}, true)
	check("undated", "2032-04-05", StatusKept, "2025-04-06..2026-04-05")
	res = set("undated", SetValues{SetCovers: true}, true)
	if len(res.Refusals) != 1 || res.Applied ||
		res.Refusals[0].Reason.Text != "retention 6y counts from its cover: with none it needs a file_date" {
		t.Errorf("clear with no file_date: %+v", res)
	}
	// Given a file_date with it, it can.
	set("undated", SetValues{SetCovers: true, FileDate: "2026-11-02", SetFileDate: true}, true)
	check("undated", "2032-11-02", StatusKept, "")
}

// TestUpdateCovers is the store side of scenario D1: the combined CSV's covers cell. A cell as exported is no
// decision; a new one sets the cover and works keep_until out again; a blank one where a cover is stored clears it
// behind the update's one question, and is refused when a period counts from the cover alone. A file in force exports
// its keep_until as "in force", which reads back as untouched.
func TestUpdateCovers(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("dated", "h1"), f("undated", "h2"), f("open", "h3")}})
	k := e.known()
	when := func(s string) covers.Cover {
		c, err := covers.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for p, v := range map[string]SetValues{
		"dated":   {FileDate: "2026-12-06", SetFileDate: true, Retention: "1y", SetRetention: true},
		"undated": {Retention: "6y", SetRetention: true, Covers: when("2025-04-06..2026-04-05"), SetCovers: true},
		"open":    {Retention: "1y", SetRetention: true, Covers: when("2026-12-06.."), SetCovers: true},
	} {
		if _, err := e.s.SetFiles(e.ctx, []int64{k[p].FileID}, v, coversNow, coversToday, SetOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	// rows is every file's row as exported, its covers cell changed for the paths in cells.
	rows := func(ex int64, items []FileItem, cells map[string]string) []RetentionRow {
		var out []RetentionRow
		for i, it := range items {
			r := RetentionRow{Line: i + 2, ExportID: ex, FileID: it.FileID, Retention: it.Retention,
				Trigger: it.Trigger, TriggerAfter: it.TriggerAfter, KeepUntil: it.KeepUntilCell(), HasKeepUntil: true,
				Covers: it.Cover(), HasCovers: true}
			if cell, ok := cells[it.Path]; ok {
				r.Covers = when(cell)
			}
			out = append(out, r)
		}
		return out
	}
	var asked []FilesPending
	confirm := func(answer bool) func(FilesPending) bool {
		return func(p FilesPending) bool { asked = append(asked, p); return answer }
	}

	ex, items := e.export(coversToday, coversNow)
	var exported string
	if err := e.s.db.QueryRow(`SELECT keep_until FROM export_rows WHERE export_id = ? AND file_id = ?`, ex,
		k["open"].FileID).Scan(&exported); err != nil || exported != KeepUntilInForce {
		t.Fatalf("open: exported keep_until %q, %v", exported, err)
	}
	// Untouched: nothing happens, the "in force" cell included.
	res, err := e.update(rows(ex, items, nil), coversNow, coversToday, false, confirm(true))
	if err != nil || res.Unchanged != 3 || len(res.Refusals) != 0 || len(asked) != 0 {
		t.Fatalf("untouched: %+v, %v", res, err)
	}
	// A new cell sets the cover, without asking.
	res, err = e.update(rows(ex, items, map[string]string{"dated": "2026-12-14..2027-12-13"}), coversNow,
		coversToday, false, confirm(true))
	if err != nil || res.CoversSet != 1 || len(asked) != 0 {
		t.Fatalf("set: %+v, %v", res, err)
	}
	fs := e.files(coversToday)
	if got := fs["dated"]; got.KeepUntil != "2028-12-13" || got.Cover().String() != "2026-12-14..2027-12-13" {
		t.Errorf("dated: keep_until %q, covers %q", got.KeepUntil, got.Cover())
	}
	var reviewed sql.NullString
	if err := e.s.db.QueryRow(`SELECT covers FROM reviews WHERE file_id = ? ORDER BY id DESC LIMIT 1`,
		k["dated"].FileID).Scan(&reviewed); err != nil || reviewed.String != "2026-12-14..2027-12-13" {
		t.Errorf("dated: reviews.covers %q, %v", reviewed.String, err)
	}

	// A blank cell clears it: asked, and declined writes nothing.
	ex, items = e.export(coversToday, coversNow.Add(time.Minute))
	res, err = e.update(rows(ex, items, map[string]string{"dated": ""}), coversNow.Add(time.Minute), coversToday,
		false, confirm(false))
	if err != nil || !res.Declined || len(asked) != 1 {
		t.Fatalf("clear declined: %+v, %v", res, err)
	}
	if cc := asked[0].CoverClears; len(cc) != 1 || cc[0].Covers != "2026-12-14..2027-12-13" ||
		cc[0].KeepUntil != "2028-12-13" {
		t.Errorf("clear: pending %+v", cc)
	}
	res, err = e.update(rows(ex, items, map[string]string{"dated": ""}), coversNow.Add(time.Minute), coversToday,
		false, confirm(true))
	if err != nil || res.CoversCleared != 1 {
		t.Fatalf("clear: %+v, %v", res, err)
	}
	if got := e.files(coversToday)["dated"]; got.KeepUntil != "2027-12-06" || !got.Cover().IsZero() {
		t.Errorf("dated cleared: keep_until %q, covers %q", got.KeepUntil, got.Cover())
	}

	// A period counting from the cover alone: the blank cell is refused.
	res, err = e.update(rows(ex, items, map[string]string{"undated": ""}), coversNow.Add(time.Minute), coversToday,
		false, confirm(true))
	if err != nil || len(res.Refusals) != 1 ||
		res.Refusals[0].Reason.Text != "retention 6y counts from its cover: with none it needs a file_date" {
		t.Errorf("undated cleared: %+v, %v", res.Refusals, err)
	}
	// Closing the open cover gives it a date.
	res, err = e.update(rows(ex, items, map[string]string{"open": "2026-12-06..2027-12-05"}),
		coversNow.Add(time.Minute), coversToday, false, confirm(true))
	if err != nil || res.CoversSet != 1 {
		t.Fatalf("close: %+v, %v", res, err)
	}
	if got := e.files(coversToday)["open"]; got.KeepUntil != "2028-12-05" || got.Status != StatusKept {
		t.Errorf("open closed: %s, keep_until %q", got.Status, got.KeepUntil)
	}
}

// TestFindFilesCovers: filo find's rows carry each file's cover as stored, open ends included, and none for a file
// without one.
func TestFindFilesCovers(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("month", "h1"), f("open", "h2"), f("none", "h3")}})
	e.onCover("month", "2026-03")
	e.onCover("open", "2026-12-06..")
	got, err := e.s.FindFiles(e.ctx, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	cs := map[string]covers.Cover{}
	for _, r := range got {
		cs[r.Rel] = r.Cover
	}
	want := map[string]covers.Cover{"month": {From: "2026-03-01", To: "2026-03-31"},
		"open": {From: "2026-12-06", To: covers.OpenEnd}, "none": {}}
	if !maps.Equal(cs, want) {
		t.Errorf("covers = %v, want %v", cs, want)
	}
}

// TestCoversForTheJournal: a cover set on this device is in the review the journal publishes, Values gives a file's
// cover to apply another device's against, and a cover in conflict keeps a file from being a delete candidate
// (docs/design/covers.md, Sharing).
func TestCoversForTheJournal(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("bill", "h1")}})
	id := e.known()["bill"].FileID
	before, err := e.s.Latest(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	c, err := covers.Parse("2026-10")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetFiles(e.ctx, []int64{id}, SetValues{Covers: c, SetCovers: true}, coversNow, coversToday,
		SetOptions{}); err != nil {
		t.Fatal(err)
	}
	evs, err := e.s.ReviewsSince(e.ctx, before.Reviews)
	if err != nil || len(evs) != 1 || evs[0].Covers != "2026-10" {
		t.Errorf("reviews: %+v, %v; want one with covers 2026-10", evs, err)
	}
	if v, ok, err := e.s.Values(e.ctx, id); err != nil || !ok || v.Covers != c {
		t.Errorf("values: %+v, %v, %v; want covers %+v", v, ok, err, c)
	}
	if !decisionInConflict([]string{"tag:a:b", "covers"}) {
		t.Error("a cover in conflict does not keep a file")
	}
}
