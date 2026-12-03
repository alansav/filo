package tags

import "testing"

func TestIsDate(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"2026-01-31", true},
		{"2024-02-29", true},
		{"2026-02-29", false}, // not a leap year
		{"2026-02-30", false},
		{"2026-13-01", false},
		{"2026-2-3", false},
		{"26-02-03", false},
		{"2026-02-03 ", false},
		{"31/01/2026", false},
		{"20260131", false},
		{"", false},
		{"bill", false},
	}
	for _, tt := range tests {
		if got := IsDate(tt.in); got != tt.want {
			t.Errorf("IsDate(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestDeduce(t *testing.T) {
	tests := []struct {
		name  string
		files [][]string
		mixed Type
		want  Definition
	}{
		{"dates", [][]string{{"2026-01-31"}, {"2025-12-01"}}, TypeString, Definition{TypeDate, false}},
		{"strings", [][]string{{"bill"}, {"00123"}}, TypeString, Definition{TypeString, false}},
		{"a date-like string", [][]string{{"2026-02-30"}}, TypeString, Definition{TypeString, false}},
		{"mixed from a command", [][]string{{"2026-01-31"}, {"soon"}}, TypeString, Definition{TypeString, false}},
		{"mixed at the upgrade", [][]string{{"2026-01-31"}, {"soon"}}, TypeUnknown, Definition{TypeUnknown, false}},
		{"two on one file", [][]string{{"a", "b"}, {"c"}}, TypeString, Definition{TypeString, true}},
		{"two dates on one file", [][]string{{"2026-01-01", "2026-02-01"}}, TypeUnknown, Definition{TypeDate, true}},
		{"no value", nil, TypeString, Definition{TypeString, false}},
	}
	for _, tt := range tests {
		if got := Deduce(tt.files, tt.mixed); got != tt.want {
			t.Errorf("%s: Deduce = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}
