package walk

import "strings"

// isHidden reports whether an entry counts as hidden. Dot-prefixed names on every OS for now; on Windows the hidden
// file attribute should also count, which needs the entry's attributes and belongs here when Windows is supported.
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".")
}

// Skips reports whether a walk with these settings skips an entry with this name wherever it is: noise, a name the
// ignore list skips anywhere (an entry without a '/'), or a hidden one unless includeHidden. A path entry of the list
// is not looked at: SkipsPath answers for a path.
func Skips(name string, includeHidden bool, ignore []string) bool {
	if noise[name] || (!includeHidden && isHidden(name)) {
		return true
	}
	return mustParseIgnore(ignore).skipsName(name)
}

// Ignores reports whether the ignore list alone skips the file or directory at rel ('/'-separated, relative to the
// root) or a directory above it, whatever the hidden setting and the built-in noise: what the list's entries cover.
// The root itself ("") is never covered.
func Ignores(rel string, ignore []string) bool {
	if rel == "" {
		return false
	}
	list := mustParseIgnore(ignore)
	parts := strings.Split(rel, "/")
	for i := range parts {
		if list.skipsLast(parts[:i+1]) {
			return true
		}
	}
	return false
}

// SkipsPath reports whether a walk of a root with these settings never records the file at rel ('/'-separated,
// relative to the root): a name on the way that a walk skips (noise, hidden, the ignore list's names), a path on the
// way that the ignore list skips, or a directory a filo deletion left behind (DeletingPrefix).
func SkipsPath(rel string, includeHidden bool, ignore []string) bool {
	list := mustParseIgnore(ignore)
	names := strings.Split(rel, "/")
	for i, name := range names {
		if skipsRule(name, names[:i+1], includeHidden, list) {
			return true
		}
		if i < len(names)-1 && strings.HasPrefix(name, DeletingPrefix) {
			return true
		}
	}
	return false
}
