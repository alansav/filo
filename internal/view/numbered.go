package view

import "strconv"

// NumberedPart is a piece of a value shown with its words numbered: its text, and its number (0 for none).
type NumberedPart struct {
	Text string
	N    int
}

// NumberedField writes a field as Fields does, its value made of parts, then a line with each numbered part's
// number under its first column, pushed right past the number before it (docs/design/file-rules.md, "Editing"):
//
//	matches    ABC British Gas Invoice {date}.pdf
//	           1   2       3   4
func (r *Renderer) NumberedField(labelWidth int, label string, parts []NumberedPart) {
	w := max(labelWidth, width(plain(label)))
	value := []span{spaces(4), plain(label), spaces(w - width(plain(label)) + 2)}
	numbers := []span{spaces(4 + w + 2)}
	col, at := 0, 0 // the column in the value, and where the numbers line has reached
	for _, p := range parts {
		s := plain(p.Text)
		if p.N > 0 {
			n := strconv.Itoa(p.N)
			if col > at {
				numbers = append(numbers, spaces(col-at))
				at = col
			} else if at > 0 {
				numbers = append(numbers, spaces(1))
				at++
			}
			numbers = append(numbers, plain(n))
			at += len(n)
		}
		value = append(value, s)
		col += width(s)
	}
	r.write(value...)
	r.write(numbers...)
}
