package view

import (
	"strings"
	"testing"
)

// TestWarning: a warning is its marked title, then its lines indented; plain when piped, bold and coloured in a
// terminal with colour; and its text escaped like every other.
func TestWarning(t *testing.T) {
	r, b := plainView()
	r.Warning("this forgets every decision about these files:", "312 retentions, 85 tagged files", "a \x1b[2Jname")
	want := "[!] WARNING: this forgets every decision about these files:\n" +
		"    312 retentions, 85 tagged files\n" +
		"    a \\x1b[2Jname\n"
	if b.String() != want {
		t.Errorf("plain:\n%q\nwant\n%q", b.String(), want)
	}
	r, b = termView(80, true)
	r.Warning("x")
	if got := b.String(); !strings.Contains(got, bold+yellow+"WARNING: x") || !strings.Contains(got, "!") {
		t.Errorf("rich: %q, want the title bold and yellow after the marker", got)
	}
}
