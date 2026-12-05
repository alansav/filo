package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/cli/complete"
)

// TestEveryCommandHasGoldenOutput: each command and subcommand in help.go (the one list of commands) appears as a
// `$ filo GROUP VERB` line in some golden file, and every golden file but the help pages shows its commands as such
// lines (docs/design/terminal-output.md, "Every command has golden output"; docs/design/commands.md, rule 7).
func TestEveryCommandHasGoldenOutput(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	known := map[string]bool{} // every command and subcommand in help.go: "roots", "roots add"
	for _, h := range commandHelps {
		for _, p := range h.pages() {
			for _, u := range complete.Usages(p.usage) {
				known[strings.Join(u.Words, " ")] = true
			}
		}
	}
	shown := map[string]bool{} // "roots add" for a line $ filo roots add DIR, "roots" only for $ filo roots
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := 0
		for _, l := range strings.Split(string(b), "\n") {
			w := strings.Fields(l)
			if len(w) < 3 || w[0] != "$" || w[1] != "filo" {
				continue
			}
			lines++
			if len(w) > 3 && known[w[2]+" "+w[3]] {
				shown[w[2]+" "+w[3]] = true
			} else {
				shown[w[2]] = true
			}
		}
		if lines == 0 && !strings.HasPrefix(filepath.Base(f), "help") {
			t.Errorf("%s: no $ filo line: a golden file shows the commands it runs", f)
		}
	}
	if len(known) == 0 {
		t.Fatal("no commands in help.go")
	}
	var missing []string
	for cmd := range known {
		if !shown[cmd] {
			missing = append(missing, cmd)
		}
	}
	slices.Sort(missing)
	for _, cmd := range missing {
		t.Errorf("filo %s: no golden file in internal/cli/testdata shows it as a $ filo line", cmd)
	}
}
