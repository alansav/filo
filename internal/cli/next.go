package cli

import (
	"strings"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/view"
)

// hints words each next step a package returns as what to type, the one table of them (docs/design/terminal-output.md,
// "Hints are the CLI's"). Each is added after the reason or error it follows, separator included, so it reads as one
// sentence; %s is the step's argument.
var hints = map[next.Step]string{
	next.UseDB:                 "; use --db",
	next.DecideDuplicatesAgain: "; run filo duplicates export again to decide %s",
	next.ListPolicies:          " (filo retention lists them)",
	next.ListTriggers:          " (filo triggers lists them)",
	next.ListRules:             " (filo rules lists them)",
	next.ListRoots:             " (filo roots lists them)",
	next.ListIndexes:           " (filo indexes lists them)",
	next.AddRoot:               "; add it with `filo roots add`",
	next.AddOwnRoot:            "; add it as its own root",
	next.ScanTheirRoot:         ": scan the root they are in first",
	next.RemoveRulesFirst:      ": remove them first, or add the rules by hand",
	next.ScanInside:            "; scan just that directory with: filo scan %s",
	next.ScanToRead:            " (run filo scan)",
	next.ScanIfMoved:           " (run filo scan if it was moved)",
	next.CheckPathOrScan:       ": check the path, or run filo scan",
	next.GiveFileDate:          ": add --file-date DATE",
	next.KeepFileDate:          ": --no-file-date cannot clear it",

	next.ListJournals:              " (filo journal lists them)",
	next.ForgetIgnored:             ": filo journal remove %s forgets that, then it can be joined",
	next.MarkMoved:                 ": if it moved, filo journal add %s says so; nothing is written here meanwhile",
	next.RejoinAsNewDevice:         "; to share decisions again, filo device new, then join again",
	next.RetireFromAnother:         ": retire it from another device",
	next.TrustAgain:                " (filo journal trust %s trusts it again)",
	next.NewDeviceID:               " (filo device new gives this register a new one)",
	next.NewDeviceIDNothingWritten: " (filo device new gives this register a new one); nothing is written there",
	next.NewDeviceIDHere:           " (filo device new gives this one a new ID)",
	next.IncludeToShare:            " (filo duplicates include it to share that)",
	next.RemoveIndexPages:          ": filo indexes remove %s removes them",

	next.ExportAgain:       "; export again",
	next.NewRetention:      "; it needs a new retention",
	next.Scan:              "; run filo scan",
	next.ScanThenRetention: "; run filo scan, then give it a new retention",
	next.ScanAndExport:     "; run filo scan and export again",

	next.ScanThenExport:   ": run filo scan, then export again",
	next.SetPolicyValue:   " (filo retention set %s VALUE)",
	next.FilesCSVToUpdate: " from filo export: record it with filo update",
	next.PutRowBack:       "; put the row back, or export again",
	next.PutActionBack:    "; put it back with that name, or export again",

	next.ChangeRootSettings: "; filo roots include or filo roots set --include-hidden changes %s",
	next.ScanFinds:          "; run filo scan, which finds it",
	next.ScanPairs:          "; run filo scan, which pairs it",
	next.AllowEmpty:         " If they really are gone, use --allow-empty",
	next.TagTakesFiles:      ": filo tag takes files",
	next.WriteOutsideGit:    "; write it outside, or pass --in-git",
	next.WriteOutsideSynced: "; write it outside, or pass --in-synced",
	next.PutColumnBack:      "; put it back with that name, or export again with filo export",
	next.UpdateThere:        ": filo update it there",
	next.ApplyThere:         ": filo duplicates apply it there",
}

// hint words a next step, "" for none.
func hint(s next.Step, arg string) string {
	h, ok := hints[s]
	if !ok {
		return ""
	}
	return strings.ReplaceAll(h, "%s", arg)
}

// says words a reason with its next step.
func says(r next.Reason) string { return r.Text + hint(r.Step, r.Arg) }

// reasonOf words a reason with its next step for the view, its paths kept apart so each is shown as lists show
// paths, never found by searching the text (docs/design/terminal-output.md, Long lists).
func reasonOf(r next.Reason) view.Reason {
	var x view.Reason
	for _, p := range r.Parts() {
		if p.IsPath {
			x = x.Path(p.Path.Root, p.Path.Rel)
		} else {
			x = x.Text(p.Text)
		}
	}
	return x.Text(hint(r.Step, r.Arg))
}

// errText words an error with the next step it carries, if any: every error a command shows goes through it.
func errText(err error) string {
	s, arg := next.Of(err)
	return err.Error() + hint(s, arg)
}
