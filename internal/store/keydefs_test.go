package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/tags"
)

// keyEnv is a register with files a, b and c, each tagged in turn with its cell (cells is file, cell, file, cell...),
// and the files' ids by name.
func keyEnv(t *testing.T, cells ...string) (*reviewEnv, map[string]int64) {
	t.Helper()
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("a", "ha"), f("b", "hb"), f("c", "hc")}})
	ids := map[string]int64{}
	for rel, k := range e.known() {
		ids[rel] = k.FileID
	}
	for i := 0; i+1 < len(cells); i += 2 {
		if _, err := e.s.TagFiles(e.ctx, []int64{ids[cells[i]]}, cell(t, cells[i+1]), tagNow); err != nil {
			t.Fatal(err)
		}
	}
	return e, ids
}

// fileLines is files as "rel:value,value" (the path's last element), missing ones marked.
func fileLines(files []KeyFile) string {
	var out []string
	for _, f := range files {
		l := f.Path[strings.LastIndex(f.Path, "/")+1:] + ":" + strings.Join(f.Values, ",")
		if f.Missing {
			l += " missing"
		}
		out = append(out, l)
	}
	return strings.Join(out, " ")
}

// TestKeyFiles: each key's files with their values; one key's with paths, a missing file's its last one.
func TestKeyFiles(t *testing.T) {
	e, _ := keyEnv(t, "a", "project:x; project:Y; paid:2026-01-31; urgent", "b", "project:x")
	all, err := e.s.KeyFiles(e.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, key := range []string{"paid", "project", ""} {
		for _, f := range all[key] {
			if f.Path != "" {
				t.Errorf("KeyFiles(\"\") gave %s a path", key)
			}
			got = append(got, fmt.Sprintf("%s=%v", key, f.Values))
		}
	}
	if fmt.Sprint(got) != "[paid=[2026-01-31] project=[x Y] project=[x]]" || len(all) != 2 {
		t.Errorf("KeyFiles(\"\") = %v (%d keys)", got, len(all))
	}

	e.apply(Changes{Close: []int64{e.known()["b"].PathID}})
	one, err := e.s.KeyFiles(e.ctx, "project")
	if err != nil {
		t.Fatal(err)
	}
	if got := fileLines(one["project"]); got != "a:x,Y b:x missing" || len(one) != 1 {
		t.Errorf("KeyFiles(project) = %s (%d keys)", got, len(one))
	}
}

// TestChangeKeyDefinitions: tags set, add and remove change a definition only when every value the files have fits
// it, and never change a tag.
func TestChangeKeyDefinitions(t *testing.T) {
	// b first: paid: is deduced a string from its value.
	cells := []string{"b", "paid:soon; type:Receipt", "a", "paid:2026-01-31; type:bill; ref:x; ref:y"}
	const tagsBefore = "paid:2026-01-31 |, paid:soon |, ref:x |, ref:y |, type:bill |, type:Receipt |"
	type step struct {
		do      func(e *reviewEnv) (KeyChange, error)
		err     error
		unfit   string // the files refused, as fileLines
		changed bool
		keys    string // keyLines afterwards
	}
	setType := func(key string, typ tags.Type) func(e *reviewEnv) (KeyChange, error) {
		return func(e *reviewEnv) (KeyChange, error) { return e.s.SetKeyType(e.ctx, key, typ, tagNow) }
	}
	several := func(key string, v bool) func(e *reviewEnv) (KeyChange, error) {
		return func(e *reviewEnv) (KeyChange, error) { return e.s.SetKeySeveral(e.ctx, key, v, tagNow) }
	}
	add := func(key, v string) func(e *reviewEnv) (KeyChange, error) {
		return func(e *reviewEnv) (KeyChange, error) { return e.s.AddKeyValue(e.ctx, key, v, tagNow) }
	}
	remove := func(key, v string) func(e *reviewEnv) (KeyChange, error) {
		return func(e *reviewEnv) (KeyChange, error) { return e.s.RemoveKeyValue(e.ctx, key, v, tagNow) }
	}
	drop := func(key string) func(e *reviewEnv) (KeyChange, error) {
		return func(e *reviewEnv) (KeyChange, error) { return e.s.RemoveKey(e.ctx, key, tagNow) }
	}
	const deduced = "paid string; ref string several; type string"
	tests := []struct {
		name  string
		steps []step
	}{
		{"date refused while a value is not one", []step{
			{do: setType("paid", tags.TypeDate), unfit: "b:soon", keys: deduced},
		}},
		{"string always fits, and is then kept as set", []step{
			{do: setType("paid", tags.TypeString), changed: true, keys: "paid string set; ref string several; type string"},
			{do: setType("paid", tags.TypeString), keys: "paid string set; ref string several; type string"},
		}},
		{"list takes the values there are", []step{
			{do: setType("type", tags.TypeList), changed: true,
				keys: "paid string; ref string several; type list set bill,Receipt"},
			{do: add("type", "Statement"), changed: true,
				keys: "paid string; ref string several; type list set bill,Receipt,Statement"},
			{do: add("type", "statement"), keys: "paid string; ref string several; type list set bill,Receipt,Statement"},
			{do: remove("type", "BILL"), unfit: "a:bill",
				keys: "paid string; ref string several; type list set bill,Receipt,Statement"},
			{do: remove("type", "statement"), changed: true,
				keys: "paid string; ref string several; type list set bill,Receipt"},
			{do: remove("type", "memo"), err: ErrNotAllowed},
			{do: setType("type", tags.TypeList), keys: "paid string; ref string several; type list set bill,Receipt"},
			{do: setType("type", tags.TypeString), changed: true,
				keys: "paid string; ref string several; type string set"},
		}},
		{"values only on a list", []step{
			{do: add("paid", "x"), err: ErrNotList},
			{do: remove("paid", "x"), err: ErrNotList},
			{do: add("status", "open"), err: ErrNotList},
		}},
		{"once refused while a file has two", []step{
			{do: several("ref", false), unfit: "a:x,y", keys: deduced},
			{do: several("paid", true), changed: true, keys: "paid string several set; ref string several; type string"},
			{do: several("paid", false), changed: true, keys: "paid string set; ref string several; type string"},
		}},
		{"a key no file has is defined ahead, and removed", []step{
			{do: setType("status", tags.TypeList), changed: true, keys: "paid string; ref string several; status list set; type string"},
			{do: add("status", "Open"), changed: true, keys: "paid string; ref string several; status list set Open; type string"},
			{do: drop("status"), changed: true, keys: deduced},
			{do: several("project", true), changed: true, keys: "paid string; project string several set; ref string several; type string"},
			{do: drop("project"), changed: true, keys: deduced},
		}},
		{"remove: refused while files have the key, a deduced one, or none", []step{
			{do: setType("paid", tags.TypeString), changed: true, keys: "paid string set; ref string several; type string"},
			{do: drop("paid"), unfit: "a:2026-01-31 b:soon", keys: "paid string set; ref string several; type string"},
			{do: drop("ref"), err: ErrKeyDeduced},
			{do: drop("status"), err: ErrNoKeyDefinition},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, _ := keyEnv(t, cells...)
			for i, s := range tt.steps {
				c, err := s.do(e)
				if !errors.Is(err, s.err) {
					t.Fatalf("step %d: error %v, want %v", i, err, s.err)
				}
				if err != nil {
					continue
				}
				if got := fileLines(c.Unfit); got != s.unfit || c.Changed != s.changed {
					t.Errorf("step %d: unfit %q, changed %v; want %q, %v", i, got, c.Changed, s.unfit, s.changed)
				}
				if got := keyLines(t, e.s); got != s.keys {
					t.Errorf("step %d: definitions\n got %s\nwant %s", i, got, s.keys)
				}
			}
			if got, _ := e.tagLines(); got != tagsBefore {
				t.Errorf("tags = %q, want them unchanged", got)
			}
		})
	}
}

// TestSetKeyAddSpellsAsAFile: a value added to a list is spelled as a file has it.
func TestSetKeyAddSpellsAsAFile(t *testing.T) {
	e, ids := keyEnv(t, "a", "type:bill")
	if _, err := e.s.SetKeyType(e.ctx, "type", tags.TypeList, tagNow); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.exec(e.ctx, `DELETE FROM tag_key_values`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AddKeyValue(e.ctx, "type", "BILL", tagNow); err != nil {
		t.Fatal(err)
	}
	if got := keyLines(t, e.s); got != "type list set bill" {
		t.Errorf("definitions = %s (file %d)", got, ids["a"])
	}
}
