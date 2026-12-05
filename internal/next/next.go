// Package next says what the person can do next, as a value, never as a command: a package outside the command line
// returns a Step with its refusal, skip or error, and the front end words it (the CLI as a command to type, in its
// one table, internal/cli/next.go). See docs/design/terminal-output.md, "Hints are the CLI's".
package next

import (
	"errors"
	"slices"
	"strings"
)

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
	AddRoot          // add the path as a root
	AddOwnRoot       // a path on another filesystem than the root it is in: add it as its own root
	ScanTheirRoot    // scan the root the files are in first
	RemoveRulesFirst // a directory with rules already: remove them first, or add the rules by hand
	ScanInside       // scan the directory inside a root (Arg: its path)
	ScanToRead       // scan, so the file is read
	ScanIfMoved      // scan, if the file was moved
	CheckPathOrScan  // check the path given, or scan
	GiveFileDate     // give a file_date along with the retention
	KeepFileDate     // a file_date cannot be cleared while the retention counts from it

	// Synced directories and devices.
	ListJournals              // the devices and synced directories, which the journal command lists
	ForgetIgnored             // forget that a synced directory was ignored, so it can be joined (Arg: its path)
	MarkMoved                 // say the synced directory moved to where its mark was found (Arg: that path)
	RejoinAsNewDevice         // a retired device: make a new device, then join again
	RetireFromAnother         // this device cannot retire itself: retire it from another device
	TrustAgain                // trust a device again (Arg: its ID's start)
	NewDeviceID               // another machine uses this ID: give this register a new one
	NewDeviceIDNothingWritten // the same, nothing written there meanwhile
	NewDeviceIDHere           // two machines write as this device: give this one a new ID
	IncludeToShare            // include the excluded directory, to share its inclusion
	RemoveIndexPages          // remove the pages a removed tag index left (Arg: its directory)

	// Deleting and renaming.
	ExportAgain       // export again: the CSV, or the file, changed since the export
	NewRetention      // the file changed since its retention was set: give it a new retention
	Scan              // scan again: the file or a directory on its path changed since the last scan
	ScanThenRetention // scan, then give the file a new retention
	ScanAndExport     // scan, then export again

	// Duplicates.
	ScanThenExport   // scan, then export the duplicates again
	SetPolicyValue   // give the policy a value (Arg: its name)
	FilesCSVToUpdate // a combined CSV, given where a duplicates CSV goes: record it with the update
	PutRowBack       // a duplicates row deleted from the CSV, its file still there: put the row back, or export again
	PutActionBack    // a duplicates CSV lost its action column: put it back, or export again

	// Scanning, registering and exporting.
	ChangeRootSettings // the root's settings skip it: include it, or the hidden files (Arg: "them" or "that")
	ScanFinds          // scan: it finds the file back at its path
	ScanPairs          // scan: it pairs the file with the one it looks moved from
	AllowEmpty         // a scan that finds nothing where files were known: allow it, if they are gone
	TagTakesFiles      // a directory given to tag: it takes files
	WriteOutsideGit    // a CSV inside a git repository: write it outside, or allow it
	WriteOutsideSynced // a CSV inside a synced directory: write it outside, or allow it
	PutColumnBack      // a combined CSV lost a column: put it back, or export again
	UpdateThere        // a combined CSV exported on another device: record it there
	ApplyThere         // a duplicates CSV exported on another device: apply it there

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

// Prefix is the reason with text before it.
func (r Reason) Prefix(text string) Reason { r.Text = text + r.Text; return r }

// Join is one reason made of several, for something refused for more than one: each text once, in order, joined by
// "; ", then the first step among them, said once at the end (a front end shows one step per reason). Empty texts
// are left out.
func Join(reasons ...Reason) Reason {
	var out Reason
	var texts []string
	for _, r := range reasons {
		if r.Text != "" && !slices.Contains(texts, r.Text) {
			texts = append(texts, r.Text)
		}
		if out.Step == None && r.Step != None {
			out.Step, out.Arg = r.Step, r.Arg
		}
	}
	out.Text = strings.Join(texts, "; ")
	return out
}

// Err is the reason as an error, its step kept.
func (r Reason) Err() error { return New(r.Text, r.Step, r.Arg) }

// Because is a reason ending in err's message, err's step its own: text is what comes before it.
func Because(text string, err error) Reason {
	s, arg := Of(err)
	return Reason{Text: text + err.Error(), Step: s, Arg: arg}
}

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
