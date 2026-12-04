package tags

import (
	"slices"
	"strings"
	"time"
)

// Type is what a key's values are (docs/design/tags.md, "Tag key definitions"). A type only checks a value; it never
// changes its spelling.
type Type string

// The types of a key.
const (
	TypeDate    Type = "date"    // a real calendar date written YYYY-MM-DD
	TypeString  Type = "string"  // any value
	TypeList    Type = "list"    // one of the allowed values the person set
	TypeUnknown Type = "unknown" // Filo cannot tell (values of both kinds, or devices that disagree): any value
)

// Definition is a key's definition: its type, and whether a file may have several values of the key (once by
// default). A bare tag has none.
type Definition struct {
	Type    Type
	Several bool
}

const dateLayout = "2006-01-02"

// IsDate reports whether v is a real calendar date written YYYY-MM-DD (2026-02-30 is not one, nor 2026-2-3).
func IsDate(v string) bool {
	d, err := time.Parse(dateLayout, v)
	return err == nil && d.Format(dateLayout) == v
}

// Deduce works out a key's definition from its values, each file's values together: all real dates make a date, no
// date a string, and a mix makes mixed (a string when a command gives a new key its first values, unknown at the
// upgrade to schema 25); a file with two values makes it several. A list is never deduced.
func Deduce(files [][]string, mixed Type) Definition {
	var d Definition
	dates, others := false, false
	for _, vs := range files {
		if len(vs) > 1 {
			d.Several = true
		}
		for _, v := range vs {
			if IsDate(v) {
				dates = true
			} else {
				others = true
			}
		}
	}
	switch {
	case dates && others:
		d.Type = mixed
	case dates:
		d.Type = TypeDate
	default:
		d.Type = TypeString
	}
	return d
}

// Key is a key's definition with a list key's allowed values, as spelled.
type Key struct {
	Definition
	Allowed []string
}

// Fits returns why a value of key does not fit k, or "" if it does: a date key takes a real date written YYYY-MM-DD,
// a list key one of its allowed values (ignoring case), and a string or unknown key any value.
func (k Key) Fits(key, value string) string {
	t := Tag{Key: key, Value: value}
	switch k.Type {
	case TypeDate:
		if !IsDate(value) {
			return t.String() + " is not a date (YYYY-MM-DD)"
		}
	case TypeList:
		for _, a := range k.Allowed {
			if Fold(a) == Fold(value) {
				return ""
			}
		}
		if len(k.Allowed) == 0 {
			return t.String() + " is not one of " + key + ":'s values (it has none yet)"
		}
		return t.String() + " is not one of " + key + ":'s values: " + strings.Join(k.Allowed, ", ")
	}
	return ""
}

// Misfit is why a file's tags would break their keys' definitions.
type Misfit struct {
	Why string
	// Once: a once key given another value, which is about the file; false: a value that does not fit its key's
	// type, which is about the value, whatever file it is given to.
	Once bool
}

// Check returns why a file's tags, going from had to will, break their keys' definitions (docs/design/tags.md, "Tag
// key definitions"): each value the file gains that does not fit its key, then each once key of which the file would
// have more than one value, and more than it had (a value that arrived untyped is kept, not held against the next
// change). defs holds the keys with a definition; any other key (a new one, deduced afterwards) and a bare tag are
// not checked.
func Check(had, will []Tag, defs map[string]Key) []Misfit {
	var out []Misfit
	for _, t := range will {
		k, ok := defs[t.Key]
		if !ok || t.Key == "" || slices.ContainsFunc(had, t.Same) {
			continue
		}
		if why := k.Fits(t.Key, t.Value); why != "" {
			out = append(out, Misfit{Why: why})
		}
	}
	var keys []string
	for _, t := range will {
		if k, ok := defs[t.Key]; ok && t.Key != "" && !k.Several && !slices.Contains(keys, t.Key) {
			keys = append(keys, t.Key)
		}
	}
	for _, key := range keys {
		var kept, given []string
		before := 0
		for _, t := range had {
			if t.Key == key {
				before++
			}
		}
		for _, t := range will {
			if t.Key != key {
				continue
			}
			if slices.ContainsFunc(had, t.Same) {
				kept = append(kept, t.String())
			} else {
				given = append(given, t.String())
			}
		}
		if n := len(kept) + len(given); n < 2 || n <= before {
			continue
		}
		why := key + ": is once per file and the file has " + strings.Join(kept, ", ")
		if len(kept) == 0 {
			why = key + ": is once per file, not both " + strings.Join(given, " and ")
			if len(given) > 2 {
				why = key + ": is once per file, not all of " + strings.Join(given, ", ")
			}
		}
		out = append(out, Misfit{Why: why, Once: true})
	}
	return out
}

// Unfit returns why one file's values of key break k, or nil if they fit: each value that does not fit k's type, then,
// for a once key, its values together. It is for values the file has already (filo tags, filo tags info), which a
// value that arrived untyped may break; Check is for a change being made.
func (k Key) Unfit(key string, values []string) []string {
	var out []string
	for _, v := range values {
		if why := k.Fits(key, v); why != "" {
			out = append(out, why)
		}
	}
	if !k.Several && len(values) > 1 {
		has := make([]string, len(values))
		for i, v := range values {
			has[i] = Tag{Key: key, Value: v}.String()
		}
		out = append(out, key+": is once per file and the file has "+strings.Join(has, ", "))
	}
	return out
}
