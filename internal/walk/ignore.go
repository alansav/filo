package walk

import (
	"fmt"
	"path"
	"strings"
	"unicode"
)

// An ignore list entry (docs/design/roots.md, "The ignore list") is a name skipped anywhere in the root when it holds
// no '/', and one path relative to the root when it does (a trailing '/' makes a top-level name a path). Each part may
// hold path.Match's wildcards, matched one part at a time, so a '*' never crosses a '/'.

// entry is one parsed ignore list entry: its parts, and whether it is a path.
type entry struct {
	parts []string
	path  bool
}

// CheckEntry says why e cannot be an ignore list entry: empty, starting with '/', a part that is empty, "." or "..",
// a control character, or a malformed wildcard. nil if it can.
func CheckEntry(e string) error {
	if strings.ContainsFunc(e, unicode.IsControl) {
		return fmt.Errorf("ignore %q: holds a control character (a tab, a line break or the like)", e)
	}
	_, err := parseEntry(e)
	return err
}

// parseEntry reads e as CheckEntry does, except that a control character is allowed: a name saved before schema 23
// may hold one (docs/design/roots.md, "The ignore list"), and is matched as that plain name.
func parseEntry(e string) (entry, error) {
	bad := func(why string) (entry, error) { return entry{}, fmt.Errorf("ignore %q: %s", e, why) }
	switch {
	case e == "":
		return bad("an entry cannot be empty")
	case strings.HasPrefix(e, "/"):
		return bad("a path is relative to the root, so it cannot start with /")
	}
	isPath := strings.Contains(e, "/")
	parts := strings.Split(strings.TrimSuffix(e, "/"), "/")
	for _, p := range parts {
		switch {
		case p == "":
			return bad("a path cannot hold an empty part (//)")
		case p == "." || p == "..":
			return bad("a path cannot hold . or ..")
		}
		if _, err := path.Match(p, ""); err != nil {
			return bad("malformed wildcard (a [ without its ], or a \\ at the end)")
		}
	}
	return entry{parts: parts, path: isPath}, nil
}

// ignoreList is a root's ignore list, parsed.
type ignoreList []entry

// parseIgnore parses every entry of a list, refusing the first one that is not valid.
func parseIgnore(entries []string) (ignoreList, error) {
	var l ignoreList
	for _, e := range entries {
		en, err := parseEntry(e)
		if err != nil {
			return nil, err
		}
		l = append(l, en)
	}
	return l, nil
}

// mustParseIgnore parses a list that may hold entries never checked (from the register): an entry that is not valid
// matches nothing.
func mustParseIgnore(entries []string) ignoreList {
	var l ignoreList
	for _, e := range entries {
		if en, err := parseEntry(e); err == nil {
			l = append(l, en)
		}
	}
	return l
}

// skipsLast reports whether the list skips the entry at parts (a path relative to the root, split at '/') by its
// last part: a name entry matching that name, or a path entry of as many parts matching each one. A path entry with
// fewer parts would have skipped a directory above it.
func (l ignoreList) skipsLast(parts []string) bool {
	for _, en := range l {
		if !en.path {
			if match(en.parts[0], parts[len(parts)-1]) {
				return true
			}
			continue
		}
		if len(en.parts) != len(parts) {
			continue
		}
		all := true
		for i, p := range en.parts {
			if !match(p, parts[i]) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// skipsName reports whether a name entry of the list matches name.
func (l ignoreList) skipsName(name string) bool {
	for _, en := range l {
		if !en.path && match(en.parts[0], name) {
			return true
		}
	}
	return false
}

// match is path.Match on one part, whose pattern parseEntry has checked.
func match(pattern, name string) bool {
	ok, _ := path.Match(pattern, name)
	return ok
}

// EntryCovers reports whether ignore list entry a skips everything entry b does, judged on b's text read as a path
// (b's wildcards taken as plain characters, so this is for notes, never for deciding what a scan skips): a path entry
// covers itself and the paths under it, a name entry the paths with a part it matches; a path entry never covers a
// name entry, which matches anywhere. False when either is not a valid entry.
func EntryCovers(a, b string) bool {
	ea, err := parseEntry(a)
	if err != nil {
		return false
	}
	eb, err := parseEntry(b)
	if err != nil || (ea.path && !eb.path) {
		return false
	}
	return Ignores(strings.Join(eb.parts, "/"), []string{a})
}
