package view

import "testing"

func TestCountAndPlural(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{{0, "0"}, {999, "999"}, {1000, "1,000"}, {52310, "52,310"}, {1234567, "1,234,567"}, {-1000, "-1,000"}}
	for _, tc := range tests {
		if got := Count(tc.n); got != tc.want {
			t.Errorf("Count(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
	if Plural(1, "group", "groups") != "1 group" || Plural(2, "group", "groups") != "2 groups" ||
		Plural(0, "file", "files") != "0 files" {
		t.Error("Plural")
	}
}
