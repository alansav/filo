package tags

import (
	"slices"
	"testing"
)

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

func TestCheck(t *testing.T) {
	tag := func(s string) Tag {
		t, err := Parse(s)
		if err != nil {
			panic(err)
		}
		return t
	}
	list := func(ss ...string) []Tag {
		var out []Tag
		for _, s := range ss {
			out = append(out, tag(s))
		}
		return out
	}
	defs := map[string]Key{
		"paid":    {Definition: Definition{Type: TypeDate}},
		"sender":  {Definition: Definition{Type: TypeString}},
		"project": {Definition: Definition{Type: TypeString, Several: true}},
		"status":  {Definition: Definition{Type: TypeList}, Allowed: []string{"open", "Waiting"}},
		"kind":    {Definition: Definition{Type: TypeList}},
		"odd":     {Definition: Definition{Type: TypeUnknown}},
	}
	tests := []struct {
		name      string
		had, will []Tag
		want      []Misfit
	}{
		{"a date fits", nil, list("paid:2026-01-31"), nil},
		{"not a date", nil, list("paid:31/01/2026"),
			[]Misfit{{Why: "paid:31/01/2026 is not a date (YYYY-MM-DD)"}}},
		{"a value the file has is not checked", list("paid:31/01/2026"), list("paid:31/01/2026", "urgent"), nil},
		{"an allowed value, in another case", nil, list("status:WAITING"), nil},
		{"not an allowed value", nil, list("status:closed"),
			[]Misfit{{Why: "status:closed is not one of status:'s values: open, Waiting"}}},
		{"a list with no values", nil, list("kind:bill"),
			[]Misfit{{Why: "kind:bill is not one of kind:'s values (it has none yet)"}}},
		{"unknown takes any value", nil, list("odd:31/01/2026"), nil},
		{"unknown is still once per file", list("odd:x"), list("odd:x", "odd:2026-01-01"),
			[]Misfit{{Why: "odd: is once per file and the file has odd:x", Once: true}}},
		{"a new key is not checked", nil, list("new:a", "new:b"), nil},
		{"bare tags are not checked", nil, list("urgent", "late"), nil},
		{"a second value of a once key", list("sender:EDF"), list("sender:EDF", "sender:Bank"),
			[]Misfit{{Why: "sender: is once per file and the file has sender:EDF", Once: true}}},
		{"a once key's value replaced", list("sender:EDF"), list("sender:Bank"), nil},
		{"two new values of a once key", nil, list("sender:a", "sender:b"),
			[]Misfit{{Why: "sender: is once per file, not both sender:a and sender:b", Once: true}}},
		{"three new values", nil, list("sender:a", "sender:b", "sender:c"),
			[]Misfit{{Why: "sender: is once per file, not all of sender:a, sender:b, sender:c", Once: true}}},
		{"several takes two", list("project:a"), list("project:a", "project:b"), nil},
		{"two that arrived untyped are not held against a change", list("sender:a", "sender:b", "x"),
			list("sender:a", "sender:c"), nil},
		{"but a third is refused", list("sender:a", "sender:b"), list("sender:a", "sender:b", "sender:c"),
			[]Misfit{{Why: "sender: is once per file and the file has sender:a, sender:b", Once: true}}},
		{"both problems", list("paid:2026-01-01"), list("paid:2026-01-01", "paid:soon"), []Misfit{
			{Why: "paid:soon is not a date (YYYY-MM-DD)"},
			{Why: "paid: is once per file and the file has paid:2026-01-01", Once: true}}},
	}
	for _, tt := range tests {
		got := Check(tt.had, tt.will, defs)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: Check = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestUnfit(t *testing.T) {
	list := Key{Definition: Definition{Type: TypeList}, Allowed: []string{"bill", "receipt"}}
	tests := []struct {
		name   string
		k      Key
		values []string
		want   []string
	}{
		{"a date", Key{Definition: Definition{Type: TypeDate}}, []string{"2026-01-31"}, nil},
		{"not a date", Key{Definition: Definition{Type: TypeDate}}, []string{"31/01/2026"},
			[]string{"k:31/01/2026 is not a date (YYYY-MM-DD)"}},
		{"an allowed value, case aside", list, []string{"Bill"}, nil},
		{"not allowed", list, []string{"memo"}, []string{"k:memo is not one of k:'s values: bill, receipt"}},
		{"two of a once key", Key{Definition: Definition{Type: TypeString}}, []string{"a", "b"},
			[]string{"k: is once per file and the file has k:a, k:b"}},
		{"two of a several key", Key{Definition: Definition{Type: TypeString, Several: true}}, []string{"a", "b"}, nil},
		{"both", Key{Definition: Definition{Type: TypeDate}}, []string{"2026-01-31", "soon"},
			[]string{"k:soon is not a date (YYYY-MM-DD)", "k: is once per file and the file has k:2026-01-31, k:soon"}},
		{"unknown takes any value", Key{Definition: Definition{Type: TypeUnknown, Several: true}},
			[]string{"2026-01-31", "soon"}, nil},
	}
	for _, tt := range tests {
		if got := tt.k.Unfit("k", tt.values); !slices.Equal(got, tt.want) {
			t.Errorf("%s: Unfit = %q, want %q", tt.name, got, tt.want)
		}
	}
}
