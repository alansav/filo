package info

import (
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestShared: decisions as filo info lists them: named by their device, a tag removed said so, two values of one
// key in conflict, two spellings of one added tag not, and a once key's values in conflict.
func TestShared(t *testing.T) {
	dec := func(key, value, dev string) store.Decision {
		var d store.Decision
		d.Key, d.Value, d.Dev = key, value, dev
		return d
	}
	ds := []store.Decision{
		dec("date", "2026-01-01", "L"), dec("retention", "7y", "L"), dec("retention", "forever", "D"),
		dec("tag:bill", "bill", "L"), dec("tag:bill", "Bill", "D"), dec("tag:draft", "", "D"),
		dec("tag:sender:edf", "sender:EDF", "L"), dec("tag:sender:engie", "sender:Engie", "X"),
	}
	got := shared(ds, map[string]string{"L": "laptop", "D": "desktop"}, []string{"tag:sender"})
	want := []Shared{
		{What: "file_date", Value: "2026-01-01", Device: "laptop"},
		{What: "retention", Value: "7y", Device: "laptop", Conflict: true},
		{What: "retention", Value: "forever", Device: "desktop", Conflict: true},
		{What: "tag", Value: "bill", Device: "laptop"},
		{What: "tag", Value: "Bill", Device: "desktop"},
		{What: "tag", Value: "draft removed", Device: "desktop"},
		{What: "tag", Value: "sender:EDF", Device: "laptop", Conflict: true},
		{What: "tag", Value: "sender:Engie", Device: "X", Conflict: true},
	}
	if len(got) != len(want) {
		t.Fatalf("%d shared, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}
