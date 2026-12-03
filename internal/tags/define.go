package tags

import "time"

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
