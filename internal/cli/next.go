package cli

import (
	"strings"

	"github.com/alansav/filo/internal/next"
)

// hints words each next step a package returns as what to type, the one table of them (docs/design/terminal-output.md,
// "Hints are the CLI's"). Each is added after the reason or error it follows, separator included, so it reads as one
// sentence; %s is the step's argument.
var hints = map[next.Step]string{}

// hint words a next step, "" for none.
func hint(s next.Step, arg string) string {
	h, ok := hints[s]
	if !ok {
		return ""
	}
	return strings.ReplaceAll(h, "%s", arg)
}

// errText words an error with the next step it carries, if any: every error a command shows goes through it.
func errText(err error) string {
	s, arg := next.Of(err)
	return err.Error() + hint(s, arg)
}
