package next

import (
	"errors"
	"fmt"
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
	if r := With("gone", testStep, "p"); r != (Reason{"gone", testStep, "p"}) {
		t.Errorf("With = %+v", r)
	}
}

func TestValid(t *testing.T) {
	if Valid(None) || !Valid(None+1) || Valid(endSteps) {
		t.Errorf("Valid: None %v, the first step %v, past the last %v", Valid(None), Valid(None+1), Valid(endSteps))
	}
}
