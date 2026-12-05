// Package next says what the person can do next, as a value, never as a command: a package outside the command line
// returns a Step with its refusal, skip or error, and the front end words it (the CLI as a command to type, in its
// one table, internal/cli/next.go). See docs/design/terminal-output.md, "Hints are the CLI's".
package next

import "errors"

// Step is a kind of next step. Some take an argument (a path, a name), carried next to it as Arg.
type Step int

// The steps. Each names what to do, not how: the front end words it (in the CLI, a command to type).
const (
	None Step = iota // no next step: the text says all there is

	// The register and its database.
	UseDB                 // say which database to use
	DecideDuplicatesAgain // export the duplicates again to decide them (Arg: "it" or "them")

	// Lists to look a name up in.
	ListPolicies // the retention policies
	ListRules    // the directory rules
	ListRoots    // the roots
	ListIndexes  // the tag indexes

	// Roots and scans.
	AddRoot         // add the path as a root
	ScanInside      // scan the directory inside a root (Arg: its path)
	ScanToRead      // scan, so the file is read
	ScanIfMoved     // scan, if the file was moved
	CheckPathOrScan // check the path given, or scan
	GiveFileDate    // give a file_date along with the retention
	KeepFileDate    // a file_date cannot be cleared while the retention counts from it

	endSteps // after the last step: Valid stops here
)

// Valid says whether s is one of the steps, None left out (for a front end's test that it words them all).
func Valid(s Step) bool { return s > None && s < endSteps }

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
