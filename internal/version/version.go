// Package version is the build's version, read from the build info Go stamps into the binary
// (docs/design/releases.md, "The version"): the module version from the git tag, or a pseudo-version, and the
// commit it was built from.
package version

import (
	"runtime/debug"
	"time"
)

// Info is one build's version.
type Info struct {
	Version  string    // "v0.1.0", a pseudo-version after a tag, or "dev" for a build with none
	Revision string    // the commit, "" when the build records none (go install, or no .git)
	Time     time.Time // the commit's time, zero when not recorded
	Modified bool      // built from a tree with uncommitted changes
}

// Get is this build's version.
func Get() Info { return from(debug.ReadBuildInfo()) }

// from reads Info from build info; ok false (no build info) or the version "(devel)" (a build with no version,
// such as go test's) gives "dev".
func from(bi *debug.BuildInfo, ok bool) Info {
	info := Info{Version: "dev"}
	if !ok || bi == nil {
		return info
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		info.Version = v
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			info.Revision = s.Value
		case "vcs.time":
			info.Time, _ = time.Parse(time.RFC3339, s.Value) // unreadable: not shown
		case "vcs.modified":
			info.Modified = s.Value == "true"
		}
	}
	return info
}
