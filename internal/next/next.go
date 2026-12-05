// Package next says what the person can do next, as a value, never as a command: a package outside the command line
// returns a Step with its refusal, skip or error, and the front end words it (the CLI as a command to type, in its
// one table, internal/cli/next.go). See docs/design/terminal-output.md, "Hints are the CLI's".
package next

import "errors"

// Step is a kind of next step. Some take an argument (a path, a name), carried next to it as Arg.
type Step int

// None is no next step: the text says all there is.
const None Step = 0

// Reason is a refusal or a skip reason: its text, then the step that deals with it.
type Reason struct {
	Text string
	Step Step
	Arg  string // the step's argument, if it takes one
}

// Text is a reason with no next step.
func Text(text string) Reason { return Reason{Text: text} }

// With is a reason with a next step.
func With(text string, s Step, arg string) Reason { return Reason{Text: text, Step: s, Arg: arg} }

// Error is an error with a next step. Its message is the error's alone: the step is the front end's to word, after
// the whole message (so an error wrapping it with a prefix, "PATH: %w", still ends where the step goes).
type Error struct {
	Err  error
	Step Step
	Arg  string
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// Wrap gives err a next step; a nil err stays nil.
func Wrap(err error, s Step, arg string) error {
	if err == nil {
		return nil
	}
	return &Error{Err: err, Step: s, Arg: arg}
}

// New is an error with a next step, from its text.
func New(text string, s Step, arg string) error { return Wrap(errors.New(text), s, arg) }

// Of finds the next step an error carries, the outermost one if it carries several; None if it carries none.
func Of(err error) (Step, string) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Step, e.Arg
	}
	return None, ""
}
