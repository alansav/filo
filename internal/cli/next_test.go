package cli

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/duplicates"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
)

// TestHintsWordEveryStep: every step a package can return has its wording here (docs/design/terminal-output.md,
// "Hints are the CLI's").
func TestHintsWordEveryStep(t *testing.T) {
	for s := next.None + 1; next.Valid(s); s++ {
		if hints[s] == "" {
			t.Errorf("next.Step %d has no hint", s)
		}
	}
	if len(hints) != int(countSteps()) {
		t.Errorf("%d hints for %d steps: one words a step that is not", len(hints), countSteps())
	}
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"error with a step", errText(fmt.Errorf("x: %w", next.New("gone", next.ScanInside, "/a b"))),
			"x: gone; scan just that directory with: filo scan /a b"},
		{"error without one", errText(errors.New("gone")), "gone"},
		{"reason with a step", says(next.With("gone", next.ListRoots, "")), "gone (filo roots lists them)"},
		{"reason without one", says(next.Text("gone")), "gone"},
		{"a step with words after its command", says(next.With("its mark is gone from here and was found at /b",
			next.MarkMoved, "/b")), "its mark is gone from here and was found at /b: if it moved, filo journal add " +
			"/b says so; nothing is written here meanwhile"},
		{"an error's step kept in a reason", says(next.Because("rule x not added here: ",
			fmt.Errorf("x: %w", next.New("no such root", next.ListRoots, "")))),
			"rule x not added here: x: no such root (filo roots lists them)"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func countSteps() next.Step {
	n := next.Step(0)
	for next.Valid(n + 1) {
		n++
	}
	return n
}

// TestStoreHints: the store's refusals, worded with their next step as before they carried one.
func TestStoreHints(t *testing.T) {
	ct := newCLITest(t)
	ct.write("a/f", "x")
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	other := filepath.Join(ct.work, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	ct.contains("not a root", ct.filo(ExitError, "", false, "roots", "set", other, "--include-hidden").stderr,
		"is not a root (filo roots lists them)\n")
	ct.contains("under no root", ct.filo(ExitError, "", false, "export", other, "-o",
		filepath.Join(ct.work, "l.csv")).stderr, other+"; add it with `filo roots add`\n")
	ct.contains("no such file", ct.filo(ExitError, "", false, "duplicates", "include",
		filepath.Join(ct.root, "zz")).stderr,
		"not a file in the register, nor an excluded directory: check the path, or run filo scan\n")
}

// TestPlainStepHints: errors whose next step is one of Filo's own actions in plain words, worded as before they
// carried a step (the "; export again" of duplicates and its ": export again" made one).
func TestPlainStepHints(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"no other scan", store.ErrNoOtherScan, "files that moved out of it name its scans, and no other root has " +
			"been scanned: scan the root they are in first"},
		{"rules there", store.RulesThereError{Rules: make([]store.Rule, 2)}, "2 rules: it has rules already: remove them first, or add the " +
			"rules by hand"},
		{"another filesystem", next.New("/r/m is on a different filesystem from root /r", next.AddOwnRoot, ""),
			"/r/m is on a different filesystem from root /r; add it as its own root"},
		{"an older duplicates CSV", duplicates.ErrOlderCSV, "this CSV is from an older export (a delete column of " +
			"Y and N); export again"},
		{"no action column", duplicates.ErrNoAction, "the CSV has no action column; put it back with that name, or " +
			"export again"},
	} {
		if got := errText(tt.err); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestDuplicatesHints: a combined CSV given to filo duplicates apply is refused with where it goes.
func TestDuplicatesHints(t *testing.T) {
	ct := newCLITest(t)
	ct.write("f", "x")
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	csv := filepath.Join(ct.work, "l.csv")
	ct.filo(ExitOK, "", false, "export", ct.root, "-o", csv)
	ct.contains("a combined CSV", ct.filo(ExitError, "", false, "duplicates", "apply", csv).stderr,
		"l.csv: this is a CSV from filo export: record it with filo update\n")
}

// TestScanAndExportHints: the hints of reconcile and export, worded as before they were next steps.
func TestScanAndExportHints(t *testing.T) {
	ct := newCLITest(t)
	ct.write(".h/f", "x")
	ct.filo(ExitOK, "", false, "roots", "add", ct.root)
	hidden := filepath.Join(ct.root, ".h")
	ct.contains("scan a skipped directory", ct.filo(ExitError, "", false, "scan", hidden).stderr,
		hidden+"; filo roots include or filo roots set --include-hidden changes that\n")
	ct.contains("tag a skipped file", ct.filo(ExitError, "", false, "tag", filepath.Join(hidden, "f"), "a").stdout,
		"its root's settings skip it (hidden or ignored); filo roots include or filo roots set --include-hidden "+
			"changes them\n")
	repo := filepath.Join(ct.work, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ct.contains("export into git", ct.filo(ExitError, "", false, "export", ct.root, "-o",
		filepath.Join(repo, "l.csv")).stderr, "could be committed by mistake; write it outside, or pass --in-git\n")
}

// hintsAllowed are string literals outside the CLI that name a command without being a hint: what is recorded (an
// event's detail, the command of a batch), a CSV named by the command that writes it, and a hash's domain.
var hintsAllowed = map[string]string{
	"content, found by filo dispose": "store: an event's detail",
	"filo dispose":                   "store: a batch's command",
	"renamed by filo update":         "store: an event's detail",
	"moved by filo update":           "store: an event's detail",
	"renamed by filo rules apply":    "store: an event's detail",
	"moved by filo rules apply":      "store: an event's detail",
	"filo file set":                  "store: an event's detail",
	"filo file\x00":                  "share: the domain of a file's shared ID",
	"not a filo duplicates CSV: the header needs id, export, group and action columns": "duplicates: the CSV's kind",
}

// TestNoHintsOutsideTheCLI: no package but the CLI and the view names a command (filo GROUP, or filo % with the
// command filled in by a format verb), says "export again" (a step in plain words) or names a flag in its strings:
// what to do next is a next.Step, worded by the CLI (docs/design/terminal-output.md, "Hints are the CLI's"). Tests,
// and the strings of hintsAllowed, are left out.
func TestNoHintsOutsideTheCLI(t *testing.T) {
	var groups []string
	for g := range commandHelps {
		groups = append(groups, regexp.QuoteMeta(g))
	}
	hint := regexp.MustCompile(`\bfilo (` + strings.Join(groups, "|") + `)\b|\bfilo %|\bexport again\b|(^|[\s(])--[a-z][a-z-]+`)
	used := map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (path == filepath.Join("..", "cli") || path == filepath.Join("..", "view")):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go"):
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !hint.MatchString(s) {
				return true
			}
			if _, ok := hintsAllowed[s]; ok {
				used[s] = true
				return true
			}
			t.Errorf("%s: %q names a command, a flag or a next step: return a next.Step for the CLI to "+
				"word", fset.Position(lit.Pos()), s)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for s, why := range hintsAllowed {
		if !used[s] {
			t.Errorf("hintsAllowed holds %q (%s), which no package has any more", s, why)
		}
	}
}
