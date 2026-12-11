package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestGoVersionAgrees: go.mod, the dev container's image and the README name the same Go version, so a half-done bump
// does not pass (docs/design/releases.md, "One Go version").
func TestGoVersionAgrees(t *testing.T) {
	sources := []struct {
		file string
		re   *regexp.Regexp
	}{
		{"go.mod", regexp.MustCompile(`(?m)^go (\S+)$`)},
		{".devcontainer/Containerfile", regexp.MustCompile(`(?m)^ARG GO_IMAGE=\S*/golang:(\S+)$`)},
		{"README.md", regexp.MustCompile(`Go (\S+) or later`)},
	}
	versions := make([]string, len(sources))
	for i, src := range sources {
		data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(src.file)))
		if err != nil {
			t.Fatal(err)
		}
		m := src.re.FindAllSubmatch(data, -1)
		if len(m) != 1 {
			t.Fatalf("%s: found %d Go versions matching %s, want 1", src.file, len(m), src.re)
		}
		versions[i] = string(m[0][1])
	}
	for i, v := range versions {
		if v != versions[0] {
			t.Errorf("%s names Go %s, but %s names Go %s", sources[i].file, v, sources[0].file, versions[0])
		}
	}
}
