package info

import (
	"context"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/store"
)

// SharedOf is what the devices sharing a file's synced directory decided about it, in effect now, for filo info.
func SharedOf(ctx context.Context, s *store.Store, fileID int64) ([]Shared, error) {
	ds, err := s.FileDecisions(ctx, fileID)
	if err != nil || len(ds) == 0 {
		return nil, err
	}
	devs, err := s.KnownDevices(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range devs {
		names[d.Dev] = d.Name
	}
	// Two values of a once key given on two devices: the tag decisions of that key that add a value are in conflict.
	conflicted, err := s.ConflictedFiles(ctx)
	if err != nil {
		return nil, err
	}
	return shared(ds, names, conflicted[fileID]), nil
}

// shared is SharedOf's list from a file's decisions, the devices' names, and the file's keys in conflict.
func shared(ds []store.Decision, names map[string]string, conflicted []string) []Shared {
	onceKey := func(d store.Decision) bool {
		return d.Value != "" && slices.ContainsFunc(conflicted, func(k string) bool {
			return strings.Count(k, ":") == 1 && strings.HasPrefix(d.Key, k+":")
		})
	}
	values := map[string]map[string]bool{}
	for _, d := range ds {
		if values[d.Key] == nil {
			values[d.Key] = map[string]bool{}
		}
		v := d.Value
		if strings.HasPrefix(d.Key, "tag:") && v != "" {
			v = "added" // two spellings of one tag agree: only added against removed is a conflict
		}
		values[d.Key][v] = true
	}
	out := make([]Shared, 0, len(ds))
	for _, d := range ds {
		what := d.Key
		switch {
		case d.Key == "date":
			what = "file_date"
		case strings.HasPrefix(d.Key, "tag:"):
			what = "tag"
		}
		value := d.Value
		if what == "tag" && value == "" {
			value = strings.TrimPrefix(d.Key, "tag:") + " removed"
		}
		name := names[d.Dev]
		if name == "" {
			name = d.Dev
		}
		out = append(out, Shared{What: what, Value: value, Device: name, Decided: d.Decided,
			Conflict: len(values[d.Key]) > 1 || onceKey(d)})
	}
	return out
}
