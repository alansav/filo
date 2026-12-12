package ruleid

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestNew(t *testing.T) {
	a, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if !Valid(a) || !Valid(b) || a == b {
		t.Errorf("New = %q, %q: want two different valid IDs", a, b)
	}
}

func TestDerived(t *testing.T) {
	base := Derived("sync1", "bank", "*statement*")
	if !Valid(base) {
		t.Fatalf("Derived = %q, not a valid ID", base)
	}
	if again := Derived("sync1", "bank", "*statement*"); again != base {
		t.Errorf("Derived twice = %q and %q, want the same", base, again)
	}
	for _, tc := range []struct{ name, sync, rel, key string }{
		{"another synced directory", "sync2", "bank", "*statement*"},
		{"another directory", "sync1", "banking", "*statement*"},
		{"another pattern", "sync1", "bank", "*statements*"},
		{"parts run together", "sync1", "bank*", "statement*"},
		{"the top", "sync1", "", "*statement*"},
	} {
		if got := Derived(tc.sync, tc.rel, tc.key); got == base {
			t.Errorf("%s: Derived = %q, the same as the rule's", tc.name, got)
		}
	}
}

func TestValid(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{strings.Repeat("a", Len), true},
		{"0123456789abcdef0123456789abcdef", true},
		{strings.Repeat("a", Len-1), false},
		{strings.Repeat("a", Len+1), false},
		{strings.Repeat("A", Len), false},
		{strings.Repeat("g", Len), false},
		{"", false},
	} {
		if got := Valid(tc.in); got != tc.want {
			t.Errorf("Valid(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestShort(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  []string
		want map[string]string
	}{
		{"none", nil, map[string]string{}},
		{"one", []string{"3f9a00"}, map[string]string{"3f9a00": "3f9"}},
		{"different from the first", []string{"3f9a00", "a10000"},
			map[string]string{"3f9a00": "3f9", "a10000": "a10"}},
		{"sharing 3", []string{"3f9a00", "3f9b00", "a10000"},
			map[string]string{"3f9a00": "3f9a", "3f9b00": "3f9b", "a10000": "a10"}},
		{"sharing 5, unsorted", []string{"3f9ab1", "000000", "3f9ab2", "3f9c00"},
			map[string]string{"3f9ab1": "3f9ab1", "3f9ab2": "3f9ab2", "3f9c00": "3f9c", "000000": "000"}},
		{"a run of three", []string{"abc1", "abc2", "abc3"},
			map[string]string{"abc1": "abc1", "abc2": "abc2", "abc3": "abc3"}},
		{"the same twice", []string{"3f9a00", "3f9a00"}, map[string]string{"3f9a00": "3f9"}},
		{"one the start of another", []string{"3f9a", "3f9a00"},
			map[string]string{"3f9a": "3f9a", "3f9a00": "3f9a0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Short(tc.ids); !maps.Equal(got, tc.want) {
				t.Errorf("Short(%v) = %v, want %v", tc.ids, got, tc.want)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	ids := []string{"3f9a00", "3f9b00", "a10000"}
	for _, tc := range []struct {
		prefix, want string
		err          error
		matches      []string // for an ambiguous prefix
	}{
		{"a10", "a10000", nil, nil},
		{"A10", "a10000", nil, nil},
		{"3f9a", "3f9a00", nil, nil},
		{"3f9a00", "3f9a00", nil, nil},
		{"3f9", "", nil, []string{"3f9a00", "3f9b00"}},
		{"3f8", "", ErrNone, nil},
		{"3f", "", ErrPrefix, nil},
		{"", "", ErrPrefix, nil},
		{"xyz", "", ErrPrefix, nil},
		{"3f9-", "", ErrPrefix, nil},
		{strings.Repeat("a", Len+1), "", ErrPrefix, nil},
	} {
		got, err := Resolve(tc.prefix, ids)
		var amb *AmbiguousError
		switch {
		case tc.matches != nil:
			if !errors.As(err, &amb) || !slices.Equal(amb.Matches, tc.matches) {
				t.Errorf("Resolve(%q) = %q, %v: want ambiguous between %v", tc.prefix, got, err, tc.matches)
			}
		case tc.err != nil:
			if !errors.Is(err, tc.err) {
				t.Errorf("Resolve(%q) = %q, %v: want %v", tc.prefix, got, err, tc.err)
			}
		case err != nil || got != tc.want:
			t.Errorf("Resolve(%q) = %q, %v: want %q", tc.prefix, got, err, tc.want)
		}
	}
}
