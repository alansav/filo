package store

import (
	"testing"

	"github.com/alansav/filo/internal/tags"
)

// TestJournalKeyDefinitions: a definition another device decided is applied as it is, never refused and never
// touching a tag; one deduced there is held here while no file has the key, and a removal deduces the key again
// from the values here.
func TestJournalKeyDefinitions(t *testing.T) {
	type step struct {
		do      func(e *reviewEnv) (bool, error)
		changed bool
		keys    string // keyLines afterwards
	}
	typ := func(key string, ty tags.Type, set bool) func(e *reviewEnv) (bool, error) {
		return func(e *reviewEnv) (bool, error) { return e.s.JournalKeyType(e.ctx, key, ty, set, tagNow) }
	}
	several := func(key string, v bool) func(e *reviewEnv) (bool, error) {
		return func(e *reviewEnv) (bool, error) { return e.s.JournalKeySeveral(e.ctx, key, v, tagNow) }
	}
	value := func(key, v string, add bool) func(e *reviewEnv) (bool, error) {
		return func(e *reviewEnv) (bool, error) { return e.s.JournalKeyValue(e.ctx, key, v, add, tagNow) }
	}
	remove := func(key string) func(e *reviewEnv) (bool, error) {
		return func(e *reviewEnv) (bool, error) { return e.s.JournalRemoveKey(e.ctx, key, tagNow) }
	}
	untag := func(file, tag string) func(e *reviewEnv) (bool, error) {
		return func(e *reviewEnv) (bool, error) {
			s, err := tags.ParseSearch(tag)
			if err != nil {
				return false, err
			}
			ids := map[string]int64{}
			for rel, k := range e.known() {
				ids[rel] = k.FileID
			}
			r, err := e.s.UntagFiles(e.ctx, []int64{ids[file]}, []tags.Search{s}, tagNow)
			return len(r.Changed) > 0, err
		}
	}
	tests := []struct {
		name   string
		untags bool // a step changes the tags
		steps  []step
	}{
		{"a deduced definition of a key no file has is held, and kept", false, []step{
			{do: typ("sender", tags.TypeString, false), changed: true, keys: "paid string; sender string held"},
			{do: typ("sender", tags.TypeString, false), keys: "paid string; sender string held"},
			{do: several("sender", true), changed: true, keys: "paid string; sender string several held"},
		}},
		{"a type that values here do not fit is applied: they are kept", false, []step{
			{do: typ("paid", tags.TypeDate, false), changed: true, keys: "paid date"},
		}},
		{"a key a file has is not held: it goes with its last value", true, []step{
			{do: typ("paid", tags.TypeUnknown, false), changed: true, keys: "paid unknown"},
			{do: untag("b", "paid:soon"), changed: true, keys: ""},
		}},
		{"set, then deduced again", false, []step{
			{do: typ("type", tags.TypeList, true), changed: true, keys: "paid string; type list set"},
			{do: value("type", "Bill", true), changed: true, keys: "paid string; type list set Bill"},
			{do: value("type", "bill", true), keys: "paid string; type list set Bill"},
			{do: value("type", "BILL", false), changed: true, keys: "paid string; type list set"},
			{do: typ("type", tags.TypeList, false), changed: true, keys: "paid string; type list held"},
		}},
		{"several and values of a key with no definition are left alone", false, []step{
			{do: several("sender", true), keys: "paid string"},
			{do: value("sender", "x", true), keys: "paid string"},
		}},
		{"several and values of a stale definition are left alone", true, []step{
			{do: func(e *reviewEnv) (bool, error) {
				_, err := e.s.db.ExecContext(e.ctx, `DELETE FROM tags WHERE key = 'paid'`) // as a dispose leaves it
				return false, err
			}, keys: ""},
			{do: several("paid", true), keys: ""},
			{do: value("paid", "x", true), keys: ""},
			{do: typ("paid", tags.TypeList, false), changed: true, keys: "paid list held"},
		}},
		{"a removal deduces the key again from the values here", false, []step{
			{do: typ("paid", tags.TypeDate, true), changed: true, keys: "paid date set"},
			{do: remove("paid"), changed: true, keys: "paid string"},
			{do: typ("sender", tags.TypeDate, false), changed: true, keys: "paid string; sender date held"},
			{do: remove("sender"), changed: true, keys: "paid string"},
			{do: remove("sender"), keys: "paid string"},
		}},
		{"a held definition is removed here by filo tags remove", false, []step{
			{do: typ("sender", tags.TypeString, false), changed: true, keys: "paid string; sender string held"},
			{do: func(e *reviewEnv) (bool, error) {
				c, err := e.s.RemoveKey(e.ctx, "sender", tagNow)
				return c.Changed, err
			}, changed: true, keys: "paid string"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, _ := keyEnv(t, "b", "paid:soon")
			before, _ := e.tagLines()
			for i, st := range tt.steps {
				changed, err := st.do(e)
				if err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
				if changed != st.changed {
					t.Errorf("step %d: changed = %v, want %v", i, changed, st.changed)
				}
				if got := keyLines(t, e.s); got != st.keys {
					t.Errorf("step %d: keys = %q, want %q", i, got, st.keys)
				}
			}
			if after, _ := e.tagLines(); after != before && !tt.untags {
				t.Errorf("tags changed: %q, was %q", after, before)
			}
		})
	}
}
