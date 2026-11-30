package walk

import "testing"

func TestSkipsPath(t *testing.T) {
	tests := []struct {
		rel    string
		hidden bool
		ignore []string
		want   bool
	}{
		{"notes/a.txt", false, nil, false},
		{".config/a.txt", false, nil, true},
		{".config/a.txt", true, nil, false},
		{"notes/.a.txt", false, nil, true},
		{"build/a.txt", false, []string{"build"}, true},
		{"x/node_modules/a.js", true, nil, true},
		{"x/.filo-delete-123/a.txt", true, nil, true},
		{"x/.filo-delete-123", true, nil, false}, // a file named so is a file
		{"app/bin/a.dll", false, nil, false},     // no special case for bin and obj (beside a project file or not)
		{"app/bin/a.dll", false, []string{"bin"}, true},
		{"app/bin/a.dll", false, []string{"app/bin"}, true},
		{"app/bin/a.dll", false, []string{"app/bin/a.dll"}, true},
		{"x/app/bin/a.dll", false, []string{"app/bin"}, false}, // a path is relative to the root
		{"x/app/bin/a.dll", false, []string{"*/app"}, true},
		{"app/a.dll", false, []string{"app/"}, true},
		{"x/app/a.dll", false, []string{"app/"}, false},
		{"app/a.dll", false, []string{"app/a"}, false},    // whole parts only
		{"app/a.dll", false, []string{"*.dll"}, true},     // a name with a wildcard, anywhere
		{"app/sub/a.dll", false, []string{"app/*"}, true}, // a * matches one part, sub here
		{"app/a.dll", false, []string{"*/*/*"}, false},    // ... and never crosses a /
		{"app/bin/a.dll", false, []string{"a/[b"}, false}, // an entry that is not valid matches nothing
	}
	for _, tt := range tests {
		if got := SkipsPath(tt.rel, tt.hidden, tt.ignore); got != tt.want {
			t.Errorf("SkipsPath(%q, hidden %v, ignore %v) = %v, want %v", tt.rel, tt.hidden, tt.ignore, got, tt.want)
		}
	}
}

func TestSkips(t *testing.T) {
	tests := []struct {
		name   string
		ignore []string
		want   bool
	}{
		{"bin", []string{"bin"}, true},
		{"a.bak", []string{"*.bak"}, true},
		{"bin", []string{"app/bin"}, false}, // a path entry is SkipsPath's
		{"bin", []string{"bin/"}, false},
		{"bin", nil, false},
	}
	for _, tt := range tests {
		if got := Skips(tt.name, false, tt.ignore); got != tt.want {
			t.Errorf("Skips(%q, ignore %v) = %v, want %v", tt.name, tt.ignore, got, tt.want)
		}
	}
}

func TestCheckEntry(t *testing.T) {
	tests := []struct {
		entry string
		ok    bool
	}{
		{"bin", true},
		{"*.bak", true},
		{"Projects/old-vm", true},
		{"old-vm/", true},
		{"Projects/*/build", true},
		{"Photos/20[01]?", true},
		{"", false},
		{"/", false},
		{"/etc", false},
		{".", false},
		{"..", false},
		{"a/./b", false},
		{"a/../b", false},
		{"../a", false},
		{"a//b", false},
		{"a//", false},
		{"a\tb", false}, // a control character
		{"line\nbreak", false},
		{"a\x7fb", false},
		{"[b", false},
		{"a/[b", false},
		{`a\`, false},       // a \ at the end escapes nothing
		{`a\*b`, true},      // an escaped *: the name "a*b"
		{`a\\`, true},       // an escaped \
		{"Photos/[", false}, // malformed in a later part
	}
	for _, tt := range tests {
		if err := CheckEntry(tt.entry); (err == nil) != tt.ok {
			t.Errorf("CheckEntry(%q) = %v, want ok %v", tt.entry, err, tt.ok)
		}
	}
}

// TestIgnores: only the list's entries count, at rel or a directory above it; hidden names and noise do not.
func TestIgnores(t *testing.T) {
	tests := []struct {
		rel    string
		ignore []string
		want   bool
	}{
		{"Projects/old-vm/disk.img", []string{"Projects/old-vm"}, true},
		{"Projects/old-vm", []string{"Projects/old-vm"}, true},
		{"Projects", []string{"Projects/old-vm"}, false},
		{"Projects/old-vm2/a", []string{"Projects/old-vm"}, false},
		{"a/bin/x", []string{"bin"}, true},
		{"bin", []string{"bin"}, true},
		{"old-vm/a", []string{"old-vm/"}, true},
		{"x/old-vm/a", []string{"old-vm/"}, false},
		{"Projects/a/build/o", []string{"Projects/*/build"}, true},
		{"Projects/a/b/build", []string{"Projects/*/build"}, false},
		{".hidden/a", nil, false},
		{"node_modules/a", nil, false},
		{"node_modules/a", []string{"other"}, false},
		{"", []string{"*"}, false},
		{"a", []string{"*"}, true},
		{"a/b", []string{"/bad", "b"}, true},
		{"x/a\tb/c", []string{"a\tb"}, true}, // a name saved before schema 23 may hold a control character
	}
	for _, tt := range tests {
		if got := Ignores(tt.rel, tt.ignore); got != tt.want {
			t.Errorf("Ignores(%q, %q) = %v, want %v", tt.rel, tt.ignore, got, tt.want)
		}
	}
}

// TestEntryCovers: a path entry covers itself and what is under it, a name the paths with a part it matches; a path
// never covers a name; wildcards in the covered entry are read as plain characters.
func TestEntryCovers(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"Projects/old-vm", "Projects/old-vm/sub", true},
		{"Projects/old-vm/sub", "Projects/old-vm", false},
		{"Projects/old-vm", "Projects/old-vm/", true},
		{"bin", "Projects/x/bin", true},
		{"bin", "Projects/bin/x", true},
		{"Projects/x/bin", "bin", false},
		{"bin/", "bin", false},
		{"bin", "bin/", true},
		{"*.bak", "a.bak", true},
		{"a.bak", "*.bak", false},
		{"Photos/*", "Photos/20??", true},
		{"Photos/2000", "Photos/*", false},
		{"Photos/*", "Photos/2000", true},
		{"Projects/*/build", "Projects/a/build/o", true},
		{"build", "Projects", false},
		{"/bad", "x", false},
		{"x", "", false},
	}
	for _, tt := range tests {
		if got := EntryCovers(tt.a, tt.b); got != tt.want {
			t.Errorf("EntryCovers(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
