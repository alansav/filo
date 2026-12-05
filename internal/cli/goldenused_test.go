package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
)

// The golden files compared in this run, by name, recorded by golden.
var goldenUsed = struct {
	sync.Mutex
	names map[string]bool
}{names: map[string]bool{}}

func useGolden(name string) {
	goldenUsed.Lock()
	defer goldenUsed.Unlock()
	goldenUsed.names[name] = true
}

// TestMain runs the tests, then, when the whole package ran and passed, fails on a golden file that no test compared:
// one left behind by a test that was removed or renamed would still count as a command's golden output
// (TestEveryCommandHasGoldenOutput) and as the source of design examples (TestDesignExamplesAreGoldenOutput).
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && wholeRun() {
		orphans, err := unusedGoldens()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
		for _, name := range orphans {
			fmt.Fprintf(os.Stderr, "testdata/%s: no test compares it; remove it or its test's golden call\n", name)
			code = 1
		}
	}
	os.Exit(code)
}

// wholeRun reports whether every test ran: no -run or -skip filter, and not on Windows, where skipWindows skips tests
// that hold golden files.
func wholeRun() bool {
	for _, name := range []string{"test.run", "test.skip"} {
		if f := flag.Lookup(name); f != nil && f.Value.String() != "" {
			return false
		}
	}
	return runtime.GOOS != "windows"
}

// unusedGoldens returns the golden files in testdata that no test compared in this run, sorted.
func unusedGoldens() ([]string, error) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.txt"))
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("no golden files: %v", err)
	}
	goldenUsed.Lock()
	defer goldenUsed.Unlock()
	var out []string
	for _, f := range files {
		if name := filepath.Base(f); !goldenUsed.names[name] {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, nil
}
