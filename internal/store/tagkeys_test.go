package store

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/tags"
)

// keyLines is the definitions in effect as "key type [several] [set] [held] [allowed,...]" lines.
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
		if k.Held {
			l += " held"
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
		tag(1, "sender", "Acme Energy"), tag(2, "sender", "ZAP"),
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

// TestTagWritesDeduceNewKeys: each command that adds tags gives a new key the definition its first values make (a mix
// of dates and other values a string, two values on a file several); a key that has one keeps it; a deduced one goes
// with the key's last value, and one set by the person stays.
func TestTagWritesDeduceNewKeys(t *testing.T) {
	setup := func(t *testing.T) (*reviewEnv, map[string]Known) {
		e := newReviewEnv(t)
		e.apply(Changes{New: []NewFile{f("a", "ha"), f("b", "hb"), f("c", "hc")}})
		return e, e.known()
	}
	tagFiles := func(e *reviewEnv, ids []int64, ts ...string) {
		e.t.Helper()
		var add []tags.Tag
		for _, s := range ts {
			add = append(add, mustTag(e.t, s))
		}
		if _, err := e.s.TagFiles(e.ctx, ids, add, tagNow); err != nil {
			e.t.Fatal(err)
		}
	}
	untag := func(e *reviewEnv, id int64, q string) {
		e.t.Helper()
		if _, err := e.s.UntagFiles(e.ctx, []int64{id}, []tags.Search{mustRemoval(e.t, q)}, tagNow); err != nil {
			e.t.Fatal(err)
		}
	}
	check := func(e *reviewEnv, want string) {
		e.t.Helper()
		if got := keyLines(e.t, e.s); got != want {
			e.t.Errorf("definitions:\n got %s\nwant %s", got, want)
		}
	}

	t.Run("filo tag", func(t *testing.T) {
		e, k := setup(t)
		a, b := k["a"].FileID, k["b"].FileID
		tagFiles(e, []int64{a, b}, "paid:2026-01-31", "sender:ZAP", "urgent")
		tagFiles(e, []int64{a}, "project:x", "project:y", "due:2026-01-01", "due:soon")
		check(e, "due string several; paid date; project string several; sender string")
		tagFiles(e, []int64{k["c"].FileID}, "paid:later") // a key with a definition keeps it
		check(e, "due string several; paid date; project string several; sender string")
	})

	t.Run("the last value removed", func(t *testing.T) {
		e, k := setup(t)
		a, b := k["a"].FileID, k["b"].FileID
		tagFiles(e, []int64{a, b}, "paid:2026-01-31", "type:bill")
		if _, err := e.s.exec(e.ctx, `UPDATE tag_keys SET set_utc = 'x' WHERE key = 'type'`); err != nil {
			t.Fatal(err)
		}
		untag(e, a, "paid:")
		check(e, "paid date; type string set")
		untag(e, b, "paid:2026-01-31")
		untag(e, a, "type:")
		untag(e, b, "type:")
		check(e, "type string set") // set: kept with no file
		var rows int
		if err := e.s.db.QueryRow(`SELECT count(*) FROM tag_keys`).Scan(&rows); err != nil || rows != 1 {
			t.Errorf("%d tag_keys rows (%v), want the set one only", rows, err)
		}
		tagFiles(e, []int64{a}, "paid:soon") // back with another kind of value: deduced afresh
		check(e, "paid string; type string set")
	})

	t.Run("a key whose files went is deduced afresh", func(t *testing.T) {
		e, k := setup(t)
		tagFiles(e, []int64{k["a"].FileID}, "ref:2026-01-01")
		if _, err := e.s.exec(e.ctx, `UPDATE files SET deleted_utc = 'x' WHERE id = ?`, k["a"].FileID); err != nil {
			t.Fatal(err)
		}
		check(e, "")
		tagFiles(e, []int64{k["b"].FileID}, "ref:abc")
		check(e, "ref string")
	})

	t.Run("a copy's tags, the journal and the CSV", func(t *testing.T) {
		e, k := setup(t)
		nf := f("d", "hd")
		nf.Tags = []tags.Tag{mustTag(t, "paid:2026-01-31")}
		e.apply(Changes{New: []NewFile{nf}})
		if _, err := e.s.JournalTag(e.ctx, k["a"].FileID, mustTag(t, "sender:ZAP"), true, tagNow); err != nil {
			t.Fatal(err)
		}
		id, _ := e.filesExport("2026-11-27", tagNow)
		e.updateTags([]TagRow{{Line: 2, ExportID: id, FileID: k["b"].FileID, Tags: cell(t, "kind:a; kind:b")}}, false,
			nil)
		check(e, "kind string several; paid date; sender string")
		if _, err := e.s.JournalTag(e.ctx, k["a"].FileID, mustTag(t, "sender:ZAP"), false, tagNow); err != nil {
			t.Fatal(err)
		}
		id, _ = e.filesExport("2026-11-27", tagNow) // b's tags changed since the first
		e.updateTags([]TagRow{{Line: 2, ExportID: id, FileID: k["b"].FileID, Tags: nil}}, false,
			func(FilesPending) bool { return true })
		check(e, "paid date")
	})
}

// TestRenameCarriesTheDefinition: a key renamed to a key no file has takes its definition with it, allowed values
// and all; renamed into a key that has one, that key keeps its own.
func TestRenameCarriesTheDefinition(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "ha"), f("b", "hb")}})
	k := e.known()
	a, b := k["a"].FileID, k["b"].FileID
	for id, ts := range map[int64][]tags.Tag{a: {mustTag(t, "kind:bill")}, b: {mustTag(t, "doc:Bill")}} {
		if _, err := e.s.TagFiles(e.ctx, []int64{id}, ts, tagNow); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.s.exec(e.ctx, `UPDATE tag_keys SET type = 'list', set_utc = 'x' WHERE key = 'kind'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.exec(e.ctx, `INSERT INTO tag_key_values (key, value, folded, added_utc)
		VALUES ('kind', 'bill', 'bill', 'x')`); err != nil {
		t.Fatal(err)
	}
	rename := func(from, to string) {
		t.Helper()
		if _, err := e.s.RenameTag(e.ctx, mustRemoval(t, from), mustRemoval(t, to), tagNow, nil); err != nil {
			t.Fatal(err)
		}
	}
	rename("kind:", "type:")
	if got, want := keyLines(t, e.s), "doc string; type list set bill"; got != want {
		t.Errorf("after renaming kind: to type::\n got %s\nwant %s", got, want)
	}
	rename("doc:", "type:")
	if got, want := keyLines(t, e.s), "type list set bill"; got != want {
		t.Errorf("after renaming doc: into type::\n got %s\nwant %s", got, want)
	}
}

// misfitsOf is ms without their paths, checking that each file's is its own.
func misfitsOf(t *testing.T, e *reviewEnv, ms []Misfit) []Misfit {
	t.Helper()
	paths := map[int64]string{}
	for rel, k := range e.known() {
		paths[k.FileID] = rel
	}
	var out []Misfit
	for _, m := range ms {
		if (m.FileID == 0) != (m.Path == "") || (m.FileID != 0 && !strings.HasSuffix(m.Path, "/"+paths[m.FileID])) {
			t.Errorf("misfit %+v: path is not its file's", m)
		}
		m.Path = ""
		out = append(out, m)
	}
	return out
}

// TestTagWritesCheckDefinitions: filo tag, an update's row and a rename refuse what does not fit a key's definition,
// changing nothing; filo tag says each value's problem once and each file's once.
func TestTagWritesCheckDefinitions(t *testing.T) {
	setup := func(t *testing.T) (*reviewEnv, int64, int64) {
		e := newReviewEnv(t)
		e.apply(Changes{New: []NewFile{f("a", "ha"), f("b", "hb")}})
		k := e.known()
		a, b := k["a"].FileID, k["b"].FileID
		for id, ts := range map[int64]string{a: "paid:2026-01-31; sender:ZAP; ref:x", b: "paid:2026-02-01; ref:y"} {
			if _, err := e.s.TagFiles(e.ctx, []int64{id}, cell(t, ts), tagNow); err != nil {
				t.Fatal(err)
			}
		}
		return e, a, b
	}
	const before = "paid:2026-01-31 |, paid:2026-02-01 |, ref:x |, ref:y |, sender:ZAP |"
	unchanged := func(e *reviewEnv) {
		e.t.Helper()
		if got, _ := e.tagLines(); got != before {
			e.t.Errorf("tags = %q, want them unchanged", got)
		}
	}

	t.Run("filo tag", func(t *testing.T) {
		e, a, b := setup(t)
		res, err := e.s.TagFiles(e.ctx, []int64{a, b}, cell(t, "paid:soon; sender:Bank; urgent"), tagNow)
		if err != nil {
			t.Fatal(err)
		}
		want := []Misfit{{Why: "paid:soon is not a date (YYYY-MM-DD)"},
			{FileID: a, Why: "paid: is once per file and the file has paid:2026-01-31"},
			{FileID: a, Why: "sender: is once per file and the file has sender:ZAP"},
			{FileID: b, Why: "paid: is once per file and the file has paid:2026-02-01"}}
		if fmt.Sprint(misfitsOf(t, e, res.Misfits)) != fmt.Sprint(want) || len(res.Changed) != 0 {
			t.Errorf("TagFiles = %+v, want misfits %v and no change", res, want)
		}
		unchanged(e)
		if res, err := e.s.TagFiles(e.ctx, []int64{b}, cell(t, "sender:Bank"), tagNow); err != nil ||
			len(res.Misfits) > 0 || !res.Changed[b] {
			t.Errorf("a once key's first value: %+v, %v", res, err)
		}
	})

	t.Run("checked before a new file is registered", func(t *testing.T) {
		e, a, _ := setup(t)
		got, err := e.s.CheckTags(e.ctx, []int64{a, 0}, cell(t, "paid:soon; sender:Bank; sender:Volta"))
		if err != nil {
			t.Fatal(err)
		}
		want := []Misfit{{Why: "paid:soon is not a date (YYYY-MM-DD)"},
			{FileID: a, Why: "paid: is once per file and the file has paid:2026-01-31"},
			{FileID: a, Why: "sender: is once per file and the file has sender:ZAP"},
			{Why: "sender: is once per file, not both sender:Bank and sender:Volta"}}
		if fmt.Sprint(misfitsOf(t, e, got)) != fmt.Sprint(want) {
			t.Errorf("CheckTags = %v, want %v", misfitsOf(t, e, got), want)
		}
		if got, err := e.s.CheckTags(e.ctx, []int64{0}, cell(t, "paid:2026-03-01; sender:Bank")); err != nil ||
			len(got) > 0 {
			t.Errorf("a new file's typed values that fit: %v, %v", got, err)
		}
		unchanged(e)
	})

	t.Run("a file just registered keeps its copies' value and takes the typed one", func(t *testing.T) {
		e, a, _ := setup(t)
		res, err := e.s.TagNewFiles(e.ctx, []int64{a}, map[int64]bool{a: true}, cell(t, "sender:Bank"), tagNow)
		if err != nil || len(res.Misfits) > 0 || !res.Changed[a] {
			t.Fatalf("TagNewFiles = %+v, %v", res, err)
		}
		if got, _ := e.tagLines(); !strings.Contains(got, "sender:Bank |, sender:ZAP |") {
			t.Errorf("tags = %q, want both senders", got)
		}
	})

	t.Run("an update's row", func(t *testing.T) {
		e, a, b := setup(t)
		id, _ := e.filesExport("2026-11-27", tagNow)
		res := e.updateTags([]TagRow{
			{Line: 2, ExportID: id, FileID: a, Tags: cell(t, "paid:31/01/2026; sender:ZAP; sender:Bank; ref:x")},
			{Line: 3, ExportID: id, FileID: b, Tags: cell(t, "paid:2026-03-01; ref:y")}, // a once key's value replaced
		}, false, func(FilesPending) bool { return true })
		if len(res.Refusals) != 1 || res.Refusals[0].Line != 2 || res.Refusals[0].Reason.Text !=
			"paid:31/01/2026 is not a date (YYYY-MM-DD); sender: is once per file and the file has sender:ZAP" {
			t.Errorf("refusals = %+v", res.Refusals)
		}
		if got, _ := e.tagLines(); got != "paid:2026-01-31 |, paid:2026-03-01 |, ref:x |, ref:y |, sender:ZAP |" {
			t.Errorf("tags = %q", got)
		}
	})

	t.Run("a rename", func(t *testing.T) {
		e, a, _ := setup(t)
		rename := func(from, to string) Renamed {
			t.Helper()
			res, err := e.s.RenameTag(e.ctx, mustRemoval(t, from), mustRemoval(t, to), tagNow,
				func(Renamed) (bool, error) { t.Error("asked"); return false, nil })
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		for _, tt := range []struct {
			from, to string
			want     []Misfit
		}{
			{"paid:2026-01-31", "paid:soon", []Misfit{{Why: "paid:soon is not a date (YYYY-MM-DD)"}}},
			{"ref:", "paid:", []Misfit{{Why: "paid:x is not a date (YYYY-MM-DD)"},
				{FileID: a, Why: "paid: is once per file and the file has paid:2026-01-31"},
				{Why: "paid:y is not a date (YYYY-MM-DD)"},
				{FileID: e.known()["b"].FileID, Why: "paid: is once per file and the file has paid:2026-02-01"}}},
			{"ref:x", "sender:Bank", []Misfit{{FileID: a, Why: "sender: is once per file and the file has sender:ZAP"}}},
		} {
			if res := rename(tt.from, tt.to); fmt.Sprint(misfitsOf(t, e, res.Misfits)) != fmt.Sprint(tt.want) || res.Applied {
				t.Errorf("rename %s to %s = %+v, want misfits %v", tt.from, tt.to, res, tt.want)
			}
			unchanged(e)
		}
		if got := keyLines(t, e.s); got != "paid date; ref string; sender string" {
			t.Errorf("definitions = %s", got)
		}
	})
}
