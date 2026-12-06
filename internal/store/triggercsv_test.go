package store

import (
	"maps"
	"strings"
	"testing"
)

// The trigger cell of the combined CSV (docs/design/triggers.md, "Setting a file's trigger"): the register side.

// TestParseTriggerCell is scenario A2: a name, a period after a name, and the cells refused.
func TestParseTriggerCell(t *testing.T) {
	for _, tc := range []struct {
		in, name, after string
		bad             string // a word of the refusal; "" = read
	}{
		{"", "", "", ""},
		{"  ", "", "", ""},
		{"prius-sold", "prius-sold", "", ""},
		{" Prius-Sold ", "prius-sold", "", ""},
		{"1y after Prius-Sold", "prius-sold", "1y", ""},
		{"012M  AFTER  terms", "terms", "12m", ""},
		{"1y after", "", "", "not a trigger cell"},
		{"after x", "", "", "not a trigger cell"},
		{"7y", "", "", "is a period, not a trigger"},
		{"soon after x", "", "", "not a period"},
		{"1y after 7y", "", "", "trigger name"},
		{"1y before x", "", "", "not a trigger cell"},
		{"forever", "", "", "trigger name"},
	} {
		name, after, err := ParseTriggerCell(tc.in)
		if tc.bad != "" {
			if err == nil || !strings.Contains(err.Error(), tc.bad) {
				t.Errorf("%q: %q %q, %v; want refused with %q", tc.in, name, after, err, tc.bad)
			}
			continue
		}
		if err != nil || name != tc.name || after != tc.after {
			t.Errorf("%q: %q %q, %v; want %q %q", tc.in, name, after, err, tc.name, tc.after)
		}
	}
}

// triggerCSVEnv is a register with files a to d, the trigger prius-sold (waiting) and the trigger terms (fired on
// 2026-03-01): a has a date retention and prius-sold, b has none and prius-sold, c and d nothing; then a combined
// export.
func triggerCSVEnv(t *testing.T) (*reviewEnv, int64, map[string]FilesItem) {
	t.Helper()
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "ha"), f("b", "hb"), f("c", "hc"), f("d", "hd")}})
	e.addTrigger(NewTrigger{Name: "prius-sold", Description: "sold"})
	e.addTrigger(NewTrigger{Name: "terms", Description: "new terms"})
	if _, err := e.s.FireTrigger(e.ctx, "terms", "2026-03-01", triggerNow); err != nil {
		t.Fatal(err)
	}
	e.setOwn("a", "", "2030-01-01")
	e.onTrigger("a", "prius-sold", "", "")
	e.onTrigger("b", "prius-sold", "1y", "")
	id, items := e.filesExport(triggerToday, triggerNow.Add(1))
	return e, id, items
}

// trow is a row of the combined CSV as exported, with the trigger cell given (name and period).
func trow(line int, ex int64, it FilesItem, retention, name, after string) FilesRow {
	return FilesRow{RetentionRow: RetentionRow{Line: line, ExportID: ex, FileID: it.FileID, FileDate: it.FileDate,
		HasFileDate: true, Retention: retention, Trigger: name, TriggerAfter: after}, Tags: it.Tags}
}

// fileTriggerCell is the file's trigger cell and keep_until as stored, "cell|keep".
func (e *reviewEnv) fileTriggerCell(id int64) string {
	e.t.Helper()
	return rawQueryString(e.t, e.db, `SELECT coalesce(trg.name, '') || '|' || coalesce(f.trigger_after, '') || '|' ||
		coalesce(f.keep_until, '') FROM files f LEFT JOIN triggers trg ON trg.id = f.trigger_id WHERE f.id = `+itoa(id))
}

// TestFilesExportTrigger: each row keeps the trigger cell as exported, and keep_until as the CSV shows it, after NAME
// for a waiting file (scenario B1), the retention's date otherwise (B2).
func TestFilesExportTrigger(t *testing.T) {
	e, id, it := triggerCSVEnv(t)
	for _, tc := range []struct{ path, want string }{
		{"a", "prius-sold|2030-01-01"},
		{"b", "1y after prius-sold|after prius-sold"},
		{"c", "|"},
	} {
		got := rawQueryString(t, e.db, `SELECT coalesce(trigger, '') || '|' || coalesce(keep_until, '') FROM export_rows
			WHERE export_id = `+itoa(id)+` AND file_id = `+itoa(it[tc.path].FileID))
		if got != tc.want {
			t.Errorf("export row of %s = %q, want %q", tc.path, got, tc.want)
		}
	}
	if c := it["b"].KeepUntilCell(); c != "after prius-sold" {
		t.Errorf("b's keep_until cell = %q", c)
	}
}

func TestUpdateFilesTrigger(t *testing.T) {
	yes := FilesUpdateOptions{Confirm: func(FilesPending) bool { return true }}

	t.Run("cells as exported, or as stored, change nothing", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{
			trow(2, id, it["a"], "2030-01-01", "prius-sold", ""),
			trow(3, id, it["b"], "", "prius-sold", "1y"),
			trow(4, id, it["c"], "", "", ""),
		}, triggerNow.Add(2), triggerToday, "f.csv", FilesUpdateOptions{})
		if err != nil || res.Unchanged != 3 || !res.Pending.Empty() {
			t.Errorf("result %+v, %v", res, err)
		}
	})

	t.Run("a new trigger is asked about, then created waiting with the defaults (A1)", func(t *testing.T) {
		for _, confirmed := range []bool{false, true} {
			e, id, it := triggerCSVEnv(t)
			before, err := e.s.RowCounts(e.ctx)
			if err != nil {
				t.Fatal(err)
			}
			res, err := e.s.UpdateFiles(e.ctx, []FilesRow{
				trow(2, id, it["c"], "", "car-sold", ""), // as ParseTriggerCell gives it
				trow(3, id, it["d"], "", "car-sold", "6m"),
			}, triggerNow.Add(2), triggerToday, "f.csv",
				FilesUpdateOptions{Confirm: func(FilesPending) bool { return confirmed }})
			if err != nil {
				t.Fatal(err)
			}
			if p := res.Pending.NewTriggers; len(p) != 1 || p[0] != (NewPolicy{Name: "car-sold", Rows: 2}) {
				t.Errorf("pending %+v", res.Pending)
			}
			after, err := e.s.RowCounts(e.ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !confirmed {
				if !res.Declined || !maps.Equal(before, after) {
					t.Errorf("declined: %+v, wrote %v", res, !maps.Equal(before, after))
				}
				continue
			}
			if res.TriggersCreated != 1 || res.TriggersSet != 2 || res.Set != 0 {
				t.Errorf("result %+v", res)
			}
			tr, err := e.s.Trigger(e.ctx, "car-sold")
			if err != nil || tr.Fired != "" || tr.Review != DefaultReview || tr.NextReview != "2027-03-06" ||
				tr.Description != "" || tr.Files != 2 {
				t.Errorf("trigger %+v, %v", tr, err)
			}
			if c, d := e.fileTriggerCell(it["c"].FileID), e.fileTriggerCell(it["d"].FileID); c != "car-sold||" ||
				d != "car-sold|6m|" {
				t.Errorf("c %q, d %q", c, d)
			}
			items, err := e.s.Files(e.ctx, triggerToday, Filter{})
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				if item.Path == "c" && item.Status != StatusWaiting {
					t.Errorf("c is %s, want waiting (B1)", item.Status)
				}
			}
			if v := rawQueryString(t, e.db, `SELECT trigger FROM reviews WHERE file_id = `+itoa(it["d"].FileID)+
				` ORDER BY id DESC LIMIT 1`); v != "6m after car-sold" {
				t.Errorf("review's trigger cell = %q", v)
			}
		}
	})

	t.Run("a fired trigger gives the file its date, listed when past (C1)", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{
			trow(2, id, it["c"], "", "terms", ""),
			trow(3, id, it["d"], "", "terms", "2y"),
			trow(4, id, it["a"], "2030-01-01", "terms", "1y"), // the earlier of its date and the trigger's
		}, triggerNow.Add(2), triggerToday, "f.csv", FilesUpdateOptions{})
		if err != nil || res.TriggersSet != 3 || !res.Pending.Empty() {
			t.Fatalf("result %+v, %v", res, err)
		}
		if len(res.NowPast) != 1 || res.NowPast[0].Trigger != "terms" || res.NowPast[0].KeepUntil != "2026-03-01" {
			t.Errorf("now past %+v", res.NowPast)
		}
		for path, want := range map[string]string{"c": "terms||2026-03-01", "d": "terms|2y|2028-03-01",
			"a": "terms|1y|2027-03-01"} {
			if got := e.fileTriggerCell(it[path].FileID); got != want {
				t.Errorf("%s = %q, want %q", path, got, want)
			}
		}
		if r := retentionOfFile(e, it["a"].FileID); r != "2030-01-01" {
			t.Errorf("a's retention %q, want it kept", r)
		}
	})

	t.Run("a policy with no value is counted so, though a fired trigger dates the file", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{trow(2, id, it["c"], "bills", "terms", "")}, triggerNow.Add(2),
			triggerToday, "f.csv", yes)
		if err != nil || res.Set != 1 || res.PoliciesCreated != 1 || res.NoValue != 1 {
			t.Fatalf("result %+v, %v", res, err)
		}
		if c := e.fileTriggerCell(it["c"].FileID); c != "terms||2026-03-01" {
			t.Errorf("c %q", c)
		}
	})

	t.Run("a cell left as exported keeps what is stored in the other half", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{
			trow(2, id, it["a"], "2031-01-01", "prius-sold", ""), // retention only: the trigger stays
			trow(3, id, it["b"], "", "prius-sold", "2y"),         // trigger only
		}, triggerNow.Add(2), triggerToday, "f.csv", FilesUpdateOptions{})
		if err != nil || res.Set != 1 || res.TriggersSet != 1 {
			t.Fatalf("result %+v, %v", res, err)
		}
		if a, b := e.fileTriggerCell(it["a"].FileID), e.fileTriggerCell(it["b"].FileID); a != "prius-sold||2031-01-01" ||
			b != "prius-sold|2y|" {
			t.Errorf("a %q, b %q", a, b)
		}
	})

	t.Run("a blank cell where a trigger is stored is asked about as a removal (F1)", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		var asked FilesPending
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{trow(2, id, it["b"], "", "", "")}, triggerNow.Add(2), triggerToday,
			"f.csv", FilesUpdateOptions{Confirm: func(p FilesPending) bool { asked = p; return true }})
		if err != nil || res.TriggersRemoved != 1 || res.Cleared != 0 {
			t.Fatalf("result %+v, %v", res, err)
		}
		if r := asked.TriggerRemovals; len(r) != 1 || r[0].Trigger != "1y after prius-sold" || r[0].Path == "" {
			t.Errorf("asked %+v", asked)
		}
		if b := e.fileTriggerCell(it["b"].FileID); b != "||" {
			t.Errorf("b %q, want no trigger (undated again)", b)
		}
	})

	t.Run("an old cell left as exported does nothing after a rename (F1)", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		if _, err := e.s.MoveTrigger(e.ctx, "prius-sold", "car-sold", triggerNow.Add(2)); err != nil {
			t.Fatal(err)
		}
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{trow(2, id, it["b"], "", "prius-sold", "1y")}, triggerNow.Add(3),
			triggerToday, "f.csv", yes)
		if err != nil || res.Unchanged != 1 || !res.Pending.Empty() {
			t.Errorf("result %+v, %v", res, err)
		}
		if b := e.fileTriggerCell(it["b"].FileID); b != "car-sold|1y|" {
			t.Errorf("b %q", b)
		}
	})

	t.Run("a changed trigger cell on a changed file is refused", func(t *testing.T) {
		e, id, it := triggerCSVEnv(t)
		e.apply(Changes{Updates: []FileUpdate{{FileID: it["c"].FileID, Size: 2, Hash: "hc2"}}})
		res, err := e.s.UpdateFiles(e.ctx, []FilesRow{trow(2, id, it["c"], "", "terms", "")}, triggerNow.Add(2),
			triggerToday, "f.csv", yes)
		if err != nil || len(res.Refusals) != 1 || !strings.Contains(res.Refusals[0].Reason.Text, "changed since") {
			t.Errorf("result %+v, %v", res, err)
		}
	})
}

func retentionOfFile(e *reviewEnv, id int64) string {
	e.t.Helper()
	return rawQueryString(e.t, e.db, `SELECT coalesce(retention, '') FROM files WHERE id = `+itoa(id))
}

// TestSetFilesTrigger is scenario F2's register side: filo file set --trigger sets the file's trigger and works its
// keep_until out again, creating a trigger not there yet without asking; replacing or removing one asks.
func TestSetFilesTrigger(t *testing.T) {
	e, _, it := triggerCSVEnv(t)
	asked := 0
	set := func(path string, v SetValues, confirm bool) SetResult {
		t.Helper()
		res, err := e.s.SetFiles(e.ctx, []int64{it[path].FileID}, v, triggerNow.Add(2), triggerToday,
			SetOptions{Confirm: func(SetResult) bool { asked++; return confirm }})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// A first trigger: no question. A new one is created, waiting.
	res := set("c", SetValues{Trigger: "car-sold", SetTrigger: true}, true)
	if !res.Applied || asked != 0 || len(res.NewTriggers) != 1 || res.NewTriggers[0] != "car-sold" ||
		res.Rows[0].Trigger != "car-sold" || res.Rows[0].OldTrigger != "" || res.Rows[0].OldUntil != "" ||
		res.Rows[0].Until != "after car-sold" {
		t.Errorf("first trigger: %+v (asked %d)", res, asked)
	}
	if c := e.fileTriggerCell(it["c"].FileID); c != "car-sold||" {
		t.Errorf("c = %q", c)
	}
	if v := rawQueryString(t, e.db, `SELECT trigger FROM reviews WHERE file_id = `+itoa(it["c"].FileID)+
		` ORDER BY id DESC LIMIT 1`); v != "car-sold" {
		t.Errorf("review's trigger cell = %q", v)
	}

	// A fired trigger gives a date, and a past one is listed.
	res = set("d", SetValues{Trigger: "terms", TriggerAfter: "1m", SetTrigger: true}, true)
	if !res.Applied || len(res.NowPast) != 1 || res.NowPast[0].Trigger != "1m after terms" ||
		res.NowPast[0].KeepUntil != "2026-04-01" {
		t.Errorf("fired: %+v", res)
	}

	// The same cell again changes nothing; another retention keeps the trigger.
	res = set("c", SetValues{Trigger: "car-sold", SetTrigger: true}, true)
	if res.Changed() != 0 || asked != 0 {
		t.Errorf("again: %+v (asked %d)", res, asked)
	}
	res = set("a", SetValues{Retention: "2031-01-01", SetRetention: true}, true)
	if a := e.fileTriggerCell(it["a"].FileID); !res.Applied || a != "prius-sold||2031-01-01" {
		t.Errorf("retention only: a = %q, %+v", a, res)
	}

	// Removing one asks; declined, nothing changes; confirmed, the file falls back to its retention.
	asked = 0
	res = set("b", SetValues{SetTrigger: true}, false)
	if res.Applied || asked != 1 || !res.Rows[0].Replaces || res.Rows[0].OldTrigger != "1y after prius-sold" {
		t.Errorf("declined: %+v (asked %d)", res, asked)
	}
	if b := e.fileTriggerCell(it["b"].FileID); b != "prius-sold|1y|" {
		t.Errorf("declined but b = %q", b)
	}
	res = set("b", SetValues{SetTrigger: true}, true)
	if b := e.fileTriggerCell(it["b"].FileID); !res.Applied || b != "||" || res.Rows[0].OldUntil != "after prius-sold" ||
		res.Rows[0].Until != "" {
		t.Errorf("removed: b = %q, %+v", b, res)
	}
}

// TestShowFileTrigger: a file shown carries its trigger, present or not (filo file get --trigger).
func TestShowFileTrigger(t *testing.T) {
	e, _, it := triggerCSVEnv(t)
	e.apply(Changes{Close: []int64{e.known()["b"].PathID}})
	for path, want := range map[string]string{"a": "prius-sold", "b": "1y after prius-sold", "c": ""} {
		sh, err := e.s.ShowFile(e.ctx, e.root.ID, path, triggerToday)
		if err != nil {
			t.Fatal(err)
		}
		if got := TriggerCell(sh.Trigger, sh.TriggerAfter); got != want || sh.FileID != it[path].FileID {
			t.Errorf("%s: trigger %q, want %q", path, got, want)
		}
	}
}
