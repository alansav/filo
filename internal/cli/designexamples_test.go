package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An example block in the design: the lines of a fenced block without a language tag, and where it starts.
type designExample struct {
	file  string
	line  int // the line of the block's first line, 1-based
	lines []string
}

// designExamples returns the fenced blocks of a Markdown document that have no language tag: the design's output
// examples (docs/design/terminal-output.md, "The design's examples are the app's output"). A block's indentation
// (that of its opening fence) is removed from its lines, and trailing spaces are dropped. A block closes only at a
// fence of at least as many backticks as opened it, with nothing after them, so a ```` block can show a ``` one. A
// fence left open, or indented with a tab, is an error, so no example goes unchecked.
func designExamples(file, text string) ([]designExample, error) {
	var out []designExample
	var cur *designExample
	indent, open, openLine := "", 0, 0
	for i, l := range strings.Split(text, "\n") {
		lead := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		trimmed := l[len(lead):]
		ticks := len(trimmed) - len(strings.TrimLeft(trimmed, "`"))
		if open > 0 {
			if ticks >= open && strings.TrimSpace(trimmed[ticks:]) == "" {
				if cur != nil {
					out = append(out, *cur)
				}
				cur, open = nil, 0
			} else if cur != nil {
				cur.lines = append(cur.lines, strings.TrimRight(strings.TrimPrefix(l, indent), " "))
			}
			continue
		}
		if ticks < 3 {
			continue
		}
		if strings.Contains(lead, "\t") {
			return nil, fmt.Errorf("%s:%d: a fence indented with a tab", file, i+1)
		}
		indent, open, openLine = lead, ticks, i+1
		if strings.TrimSpace(trimmed[ticks:]) == "" { // a tagged block (```sql) is not output: open, with no cur
			cur = &designExample{file: file, line: i + 2}
		}
	}
	if open > 0 {
		return nil, fmt.Errorf("%s:%d: a fence that is never closed", file, openLine)
	}
	return out, nil
}

// exampleGap is the line that stands for any number of golden lines.
const exampleGap = "…"

// matchExample reports how many of the example's lines were found in golden, in order and contiguous but for an
// exampleGap line, which matches any number of lines: len(ex) when the whole example is there. Lines are compared
// without trailing spaces.
func matchExample(ex, golden []string) int {
	g := make([]string, len(golden))
	for i, l := range golden {
		g[i] = strings.TrimRight(l, " ")
	}
	ex = append([]string(nil), ex...)
	for i, l := range ex {
		ex[i] = strings.TrimRight(l, " ")
	}
	best := 0
	var try func(ei, gi int, first bool)
	try = func(ei, gi int, first bool) {
		for ei < len(ex) && ex[ei] == exampleGap {
			ei, first = ei+1, true
		}
		if ei > best {
			best = ei
		}
		if ei == len(ex) || best == len(ex) {
			return
		}
		end := ei
		for end < len(ex) && ex[end] != exampleGap {
			end++
		}
		for start := gi; start < len(g); start++ {
			n := 0
			for ei+n < end && start+n < len(g) && g[start+n] == ex[ei+n] {
				n++
			}
			if ei+n > best {
				best = ei + n
			}
			if ei+n == end {
				try(end, start+n, false)
				if best == len(ex) {
					return
				}
			}
			if !first {
				break // contiguous with what came before
			}
		}
	}
	try(0, 0, true)
	return best
}

// checkExample returns "" when the example is in one of the golden files, or why not: the first of its lines that
// no golden file holds after the lines before it.
func checkExample(ex designExample, goldens map[string][]string) string {
	best := 0
	for _, g := range goldens {
		if n := matchExample(ex.lines, g); n == len(ex.lines) {
			return ""
		} else if n > best {
			best = n
		}
	}
	return fmt.Sprintf("%s:%d: example not in any golden file in internal/cli/testdata; first line not found: %q",
		ex.file, ex.line+best, ex.lines[best])
}

func TestMatchExample(t *testing.T) {
	golden := []string{"Scan #2   4 files", "", "Added   2", "  a.txt", "  b.txt  ", "Next: filo report"}
	tests := []struct {
		name string
		ex   []string
		want int
	}{
		{"whole", golden, 6},
		{"excerpt", []string{"Added   2", "  a.txt"}, 2},
		{"trailing spaces ignored", []string{"  b.txt", "Next: filo report"}, 2},
		{"gap", []string{"Scan #2   4 files", exampleGap, "Next: filo report"}, 3},
		{"empty gap", []string{"  a.txt", exampleGap, "  b.txt"}, 3},
		{"gap at the start", []string{exampleGap, "  b.txt"}, 2},
		{"not contiguous", []string{"Scan #2   4 files", "Added   2"}, 1},
		{"out of order", []string{"Next: filo report", exampleGap, "Added   2"}, 2},
		{"missing", []string{"Added   2", "  c.txt"}, 1},
		{"second place matches", []string{"", "Added   2", "  a.txt"}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := matchExample(tt.ex, golden); got != tt.want {
				t.Errorf("matchExample = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDesignExamplesParse(t *testing.T) {
	doc := "# T\ntext\n```\nScan   \n```\n\n```sql\nCREATE TABLE x;\n```\n- item\n  ```\n  Next: x\n    indented\n  ```\n"
	got, err := designExamples("d.md", doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d blocks, want 2: %+v", len(got), got)
	}
	if got[0].line != 4 || strings.Join(got[0].lines, "|") != "Scan" {
		t.Errorf("first block %+v", got[0])
	}
	if got[1].line != 12 || strings.Join(got[1].lines, "|") != "Next: x|  indented" {
		t.Errorf("second block %+v", got[1])
	}
	goldens := map[string][]string{"a.txt": {"Next: x", "  other"}}
	if msg := checkExample(got[1], goldens); !strings.Contains(msg, `d.md:13:`) || !strings.Contains(msg, `"  indented"`) {
		t.Errorf("miss reported as %q, want line 13 and its text", msg)
	}
	if msg := checkExample(designExample{file: "d.md", line: 1, lines: []string{"Next: x"}}, goldens); msg != "" {
		t.Errorf("match reported as %q", msg)
	}
}

func TestDesignExamplesFences(t *testing.T) {
	tests := []struct {
		name, doc string
		want      string // the blocks' lines, | between lines, / between blocks
		err       string
	}{
		{"longer fence shows a fence", "````\na\n```\nb\n```\n````\n```\nc\n```\n", "a|```|b|```/c", ""},
		{"tagged longer fence", "````md\n```\nx\n```\n````\n```\nc\n```\n", "c", ""},
		{"text after ticks does not close", "```\na\n``` x\n```\n", "a|``` x", ""},
		{"never closed", "text\n```\na\n", "", "d.md:2: a fence that is never closed"},
		{"tagged never closed", "```sql\nx\n", "", "d.md:1: a fence that is never closed"},
		{"tab indentation", "-\n\t```\n\ta\n\t```\n", "", "d.md:2: a fence indented with a tab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := designExamples("d.md", tt.doc)
			if tt.err != "" {
				if err == nil || err.Error() != tt.err {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var blocks []string
			for _, ex := range got {
				blocks = append(blocks, strings.Join(ex.lines, "|"))
			}
			if s := strings.Join(blocks, "/"); s != tt.want {
				t.Errorf("blocks = %q, want %q", s, tt.want)
			}
		})
	}
}

// TestDesignExamplesAreGoldenOutput: every output example in docs/design/ and README.md is an excerpt of a golden
// file, so a change to the output that is not carried into the design or the README fails here.
func TestDesignExamplesAreGoldenOutput(t *testing.T) {
	goldenFiles, err := filepath.Glob(filepath.Join("testdata", "*.txt"))
	if err != nil || len(goldenFiles) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	goldens := map[string][]string{}
	for _, f := range goldenFiles {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		goldens[f] = strings.Split(string(b), "\n")
	}
	docs, err := filepath.Glob(filepath.Join("..", "..", "docs", "design", "*.md"))
	if err != nil || len(docs) == 0 {
		t.Fatalf("no design documents: %v", err)
	}
	docs = append(docs, filepath.Join("..", "..", "README.md")) // its tour is testdata/readme-tour.txt
	examples := 0
	for _, d := range docs {
		b, err := os.ReadFile(d)
		if err != nil {
			t.Fatal(err)
		}
		exs, err := designExamples(filepath.ToSlash(strings.TrimPrefix(d, filepath.Join("..", "..")+string(filepath.Separator))), string(b))
		if err != nil {
			t.Error(err)
			continue
		}
		for _, ex := range exs {
			examples++
			if msg := checkExample(ex, goldens); msg != "" {
				t.Error(msg)
			}
		}
	}
	if examples == 0 {
		t.Error("no examples found in docs/design")
	}
}
