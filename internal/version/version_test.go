package version

import (
	"runtime/debug"
	"testing"
	"time"
)

func TestFrom(t *testing.T) {
	vcs := func(rev, tm, modified string) []debug.BuildSetting {
		return []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: rev},
			{Key: "vcs.time", Value: tm}, {Key: "vcs.modified", Value: modified}}
	}
	when := time.Date(2026, 12, 1, 22, 21, 5, 0, time.UTC)
	tests := []struct {
		name string
		bi   *debug.BuildInfo
		ok   bool
		want Info
	}{
		{"no build info", nil, false, Info{Version: "dev"}},
		{"devel, no vcs (go test)", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true,
			Info{Version: "dev"}},
		{"empty version", &debug.BuildInfo{}, true, Info{Version: "dev"}},
		{"tagged", &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"},
			Settings: vcs("821e34402b387ca1deb6681bcd97998cb16981b4", "2026-12-01T22:21:05Z", "false")}, true,
			Info{Version: "v0.1.0", Revision: "821e34402b387ca1deb6681bcd97998cb16981b4", Time: when}},
		{"modified pseudo-version", &debug.BuildInfo{
			Main:     debug.Module{Version: "v0.0.0-20261201222105-821e34402b38+dirty"},
			Settings: vcs("821e34402b387ca1deb6681bcd97998cb16981b4", "2026-12-01T22:21:05Z", "true")}, true,
			Info{Version: "v0.0.0-20261201222105-821e34402b38+dirty",
				Revision: "821e34402b387ca1deb6681bcd97998cb16981b4", Time: when, Modified: true}},
		{"go install: a version, no vcs", &debug.BuildInfo{Main: debug.Module{Version: "v0.2.0"}}, true,
			Info{Version: "v0.2.0"}},
		{"unreadable time", &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"},
			Settings: vcs("abc", "yesterday", "false")}, true, Info{Version: "v0.1.0", Revision: "abc"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := from(tc.bi, tc.ok); got != tc.want {
				t.Errorf("from = %+v, want %+v", got, tc.want)
			}
		})
	}
}
