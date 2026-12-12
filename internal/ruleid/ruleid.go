// Package ruleid makes the shared IDs of rules, of both kinds, and shortens them (docs/design/file-rules.md, "Rule
// IDs"). An ID is 128 bits in lower-case hex; it is shown as its shortest prefix that no other rule's ID starts with,
// never shorter than MinPrefix, as git shortens a commit, and a prefix the person types names the one rule whose ID
// starts with it. Nothing here reads the disk or the register.
package ruleid

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// MinPrefix is the fewest characters an ID is shown with, or typed with.
const MinPrefix = 3

// Len is the length of an ID: 128 bits in hex.
const Len = 32

var (
	// ErrPrefix means a prefix that cannot name a rule: too short, or not lower-case hex.
	ErrPrefix = fmt.Errorf("a rule ID is at least %d characters of 0-9 and a-f", MinPrefix)
	// ErrNone means no rule's ID starts with the prefix.
	ErrNone = errors.New("no rule has that ID")
)

// AmbiguousError is a prefix several rules' IDs start with: it is refused, with their IDs, never guessed.
type AmbiguousError struct {
	Prefix  string
	Matches []string // the IDs that start with it, in order
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("%s names %d rules: %s", e.Prefix, len(e.Matches), strings.Join(e.Matches, ", "))
}

// New returns a random ID, for a filing rule when it is accepted and for a directory rule outside every synced
// directory.
func New() (string, error) {
	var b [Len / 2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make a rule ID: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// Derived returns the ID of a directory rule inside a synced directory: the first 128 bits of a SHA-256 of the
// synced directory's ID, the rule's directory relative to the synced directory ("" for its top) and its pattern in
// lower case, so two devices that upgrade give the same rule the same ID.
func Derived(syncID, rel, patternKey string) string {
	sum := sha256.Sum256([]byte("filo rule\x00" + syncID + "\x00" + rel + "\x00" + patternKey))
	return hex.EncodeToString(sum[:Len/2])
}

// Valid reports whether s is a whole ID.
func Valid(s string) bool {
	return len(s) == Len && isHex(s)
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Short returns each ID's shortest prefix of at least MinPrefix characters that no other of ids starts with (the
// whole ID if another is the same up to its end). The IDs may come in any order.
func Short(ids []string) map[string]string {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	out := make(map[string]string, len(sorted))
	for i, id := range sorted {
		n := MinPrefix
		// In sorted order, the IDs sharing most of a prefix with id are its neighbours.
		for _, j := range []int{i - 1, i + 1} {
			if j >= 0 && j < len(sorted) {
				n = max(n, common(id, sorted[j])+1)
			}
		}
		out[id] = id[:min(n, len(id))]
	}
	return out
}

// common is the length of the prefix a and b share.
func common(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// Resolve returns the one of ids that starts with prefix: ErrPrefix if prefix is shorter than MinPrefix or not
// lower-case hex (upper case is folded), ErrNone if none starts with it, an *AmbiguousError if several do.
func Resolve(prefix string, ids []string) (string, error) {
	p := strings.ToLower(prefix)
	if len(p) < MinPrefix || len(p) > Len || !isHex(p) {
		return "", fmt.Errorf("%q: %w", prefix, ErrPrefix)
	}
	var matches []string
	for _, id := range ids {
		if strings.HasPrefix(id, p) && !slices.Contains(matches, id) {
			matches = append(matches, id)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("%s: %w", p, ErrNone)
	case 1:
		return matches[0], nil
	}
	slices.Sort(matches)
	return "", &AmbiguousError{Prefix: p, Matches: matches}
}
