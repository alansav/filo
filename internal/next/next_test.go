package next

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

const testStep Step = 1

func TestError(t *testing.T) {
	base := errors.New("no such thing")
	inner := Wrap(base, testStep, "arg")
	tests := []struct {
		name     string
		err      error
		wantMsg  string
		wantStep Step
		wantArg  string
	}{
		{"plain error", base, "no such thing", None, ""},
		{"wrapped", inner, "no such thing", testStep, "arg"},
		{"wrapped again with a prefix", fmt.Errorf("x: %w", inner), "x: no such thing", testStep, "arg"},
		{"outermost wins", Wrap(inner, testStep+1, "b"), "no such thing", testStep + 1, "b"},
		{"from text", New("gone", testStep, ""), "gone", testStep, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.wantMsg {
				t.Errorf("message %q, want %q", got, tt.wantMsg)
			}
			s, arg := Of(tt.err)
			if s != tt.wantStep || arg != tt.wantArg {
				t.Errorf("Of = %v %q, want %v %q", s, arg, tt.wantStep, tt.wantArg)
			}
		})
	}
	if !errors.Is(fmt.Errorf("x: %w", inner), base) {
		t.Error("errors.Is does not see through a next.Error")
	}
	if Wrap(nil, testStep, "") != nil {
		t.Error("Wrap(nil) is not nil")
	}
}

func TestReason(t *testing.T) {
	if r := Text("gone"); r != (Reason{Text: "gone"}) {
		t.Errorf("Text = %+v", r)
	}
	if r := With("gone", testStep, "p"); r != (Reason{Text: "gone", Step: testStep, Arg: "p"}) {
		t.Errorf("With = %+v", r)
	}
}

func TestValid(t *testing.T) {
	if Valid(None) || !Valid(None+1) || Valid(endSteps) {
		t.Errorf("Valid: None %v, the first step %v, past the last %v", Valid(None), Valid(None+1), Valid(endSteps))
	}
}

func TestReasonFromError(t *testing.T) {
	r := Because("not done: ", fmt.Errorf("x: %w", New("gone", testStep, "a")))
	if r != (Reason{Text: "not done: x: gone", Step: testStep, Arg: "a"}) {
		t.Errorf("Because = %+v", r)
	}
	if r := Because("not done: ", errors.New("gone")); r != (Reason{Text: "not done: gone"}) {
		t.Errorf("Because without a step = %+v", r)
	}
	if r := With("gone", testStep, "a").Prefix("p: "); r != (Reason{Text: "p: gone", Step: testStep, Arg: "a"}) {
		t.Errorf("Prefix = %+v", r)
	}
	err := With("gone", testStep, "a").Err()
	if s, arg := Of(err); err.Error() != "gone" || s != testStep || arg != "a" {
		t.Errorf("Err = %v, step %v %q", err, s, arg)
	}
}

func TestJoin(t *testing.T) {
	tests := []struct {
		name    string
		reasons []Reason
		want    Reason
	}{
		{"none", nil, Reason{}},
		{"empty ones left out", []Reason{{}, Text("a"), {}}, Text("a")},
		{"each text once, the step at the end", []Reason{With("a", testStep, "x"), Text("b"), With("a", testStep, "x")},
			Reason{Text: "a; b", Step: testStep, Arg: "x"}},
		{"the first step", []Reason{Text("a"), With("b", testStep, "x"), With("c", testStep+1, "y")},
			Reason{Text: "a; b; c", Step: testStep, Arg: "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Join(tt.reasons...); got != tt.want {
				t.Errorf("Join = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestWithPaths(t *testing.T) {
	p := Path{Root: "/data", Rel: "a /data/b.txt"}
	tests := []struct {
		name     string
		template string
		values   []any
		text     string
		parts    []Part
	}{
		{"a path", "the copy kept, %p, changed", []any{p}, "the copy kept, /data/a /data/b.txt, changed",
			[]Part{{Text: "the copy kept, "}, {Path: p, IsPath: true}, {Text: ", changed"}}},
		{"a value holding %p is text", "now a symlink (%p to %s)", []any{Path{"/data", "a"}, "x%py"},
			"now a symlink (/data/a to x%py)",
			[]Part{{Text: "now a symlink ("}, {Path: Path{"/data", "a"}, IsPath: true}, {Text: " to x%py)"}}},
		{"%% and other verbs", "100%% %d%é%", nil, "100% %d%é%", []Part{{Text: "100% %d%é%"}}},
		{"a missing value", "at %p and %s", []any{"a"}, "at %!p(MISSING) and a",
			[]Part{{Text: "at %!p(MISSING) and a"}}},
		{"the root itself, and a path in no root", "%p, %p", []any{Path{"/data", "."}, Path{"", "/x/y"}}, "/data, /x/y",
			[]Part{{Path: Path{"/data", "."}, IsPath: true}, {Text: ", "}, {Path: Path{"", "/x/y"}, IsPath: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := WithPaths(tt.template, testStep, "a", tt.values...)
			if r.Text != tt.text || r.Step != testStep || r.Arg != "a" {
				t.Errorf("WithPaths = %q, step %v %q, want %q", r.Text, r.Step, r.Arg, tt.text)
			}
			if got := r.Parts(); !slices.Equal(got, tt.parts) {
				t.Errorf("Parts = %+v, want %+v", got, tt.parts)
			}
		})
	}
}

func TestPartsCarried(t *testing.T) {
	p := Path{Root: "/data", Rel: "x"}
	r := WithPaths("kept %p", testStep, "a", p).Prefix("b: ")
	want := []Part{{Text: "b: kept "}, {Path: p, IsPath: true}}
	if r.Text != "b: kept /data/x" || r.Step != testStep || !slices.Equal(r.Parts(), want) {
		t.Errorf("Prefix = %q %v, parts %+v", r.Text, r.Step, r.Parts())
	}
	j := Join(Text("one"), WithPaths("kept %p", None, "", p), Text("one"))
	want = []Part{{Text: "one; kept "}, {Path: p, IsPath: true}}
	if j.Text != "one; kept /data/x" || !slices.Equal(j.Parts(), want) {
		t.Errorf("Join = %q, parts %+v", j.Text, j.Parts())
	}
	if got := Text("plain").Parts(); !slices.Equal(got, []Part{{Text: "plain"}}) {
		t.Errorf("Parts of a text = %+v", got)
	}
	if got := (Reason{}).Parts(); got != nil {
		t.Errorf("Parts of no reason = %+v", got)
	}
	if WithPaths("kept %p", None, "", p) == (Reason{}) {
		t.Error("a reason with paths equals no reason")
	}
	if a, b := WithPaths("kept %p", None, "", p), WithPaths("kept %p", None, "", p); a.Text != b.Text ||
		!slices.Equal(a.Parts(), b.Parts()) {
		t.Error("the same reason twice differs in its text or parts")
	}
}

func TestCat(t *testing.T) {
	p := Path{Root: "/data", Rel: "x"}
	r := Cat(Text("none ("), WithPaths("%p: ", None, "", p), With("gone", testStep, "a"), Text("; gone"),
		With(")", testStep+1, "b"))
	want := []Part{{Text: "none ("}, {Path: p, IsPath: true}, {Text: ": gone; gone)"}}
	if r.Text != "none (/data/x: gone; gone)" || r.Step != testStep || r.Arg != "a" || !slices.Equal(r.Parts(), want) {
		t.Errorf("Cat = %q, step %v %q, parts %+v", r.Text, r.Step, r.Arg, r.Parts())
	}
	if r := Cat(Text("a"), Text("b")); r != Text("ab") {
		t.Errorf("Cat of texts = %+v", r)
	}
}
