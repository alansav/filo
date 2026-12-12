package view

import "testing"

// TestNumberedField: each word's number under its first column, pushed right past a number before it.
func TestNumberedField(t *testing.T) {
	r, b := plainView()
	r.NumberedField(9, "matches", []NumberedPart{{"ABC", 1}, {" ", 0}, {"British", 2}, {" ", 0}, {"Gas", 3}, {" ", 0},
		{"Invoice", 4}, {" {date}.pdf", 0}})
	r.NumberedField(0, "matches", []NumberedPart{{"a", 1}, {" ", 0}, {"b", 2}, {"c", 3}, {"d", 4}, {"e", 5}, {"f", 6},
		{"g", 7}, {"h", 8}, {"i", 9}, {"j", 10}, {"k", 11}, {".pdf", 0}})
	want := "" +
		"    matches    ABC British Gas Invoice {date}.pdf\n" +
		"               1   2       3   4\n" +
		"    matches  a bcdefghijk.pdf\n" +
		"             1 2 3 4 5 6 7 8 9 10 11\n"
	if got := b.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
