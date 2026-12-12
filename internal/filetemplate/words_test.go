package filetemplate

import (
	"errors"
	"slices"
	"testing"
)

func TestWords(t *testing.T) {
	tests := []struct {
		shape string
		want  []string
	}{
		{"ABC British Gas Invoice {date:YYYYMMDD}.pdf", []string{"ABC", "British", "Gas", "Invoice"}},
		{"British-Gas-Invoice_{date:YYYY-MM-DD}.pdf", []string{"British", "Gas", "Invoice"}},
		{"BritishGasInvoice12345.pdf", []string{"British", "Gas", "Invoice", "12345"}},
		{"EDFInvoice.pdf", []string{"EDFInvoice"}},
		{"Scan {n}.pdf", []string{"Scan"}},
		{"statement", []string{"statement"}},
		{"a.tar.gz", []string{"a", "tar"}},
		{".pdf", nil},
	}
	for _, tt := range tests {
		s, err := ParseShape(tt.shape)
		if err != nil {
			t.Fatalf("ParseShape(%q): %v", tt.shape, err)
		}
		var got []string
		for _, w := range s.Words() {
			got = append(got, w.Text)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q.Words() = %q, want %q", tt.shape, got, tt.want)
		}
	}
}

func TestPieces(t *testing.T) {
	for _, tt := range []struct{ shape, want string }{
		{"ABC British Gas {n} {date:YYYYMMDD}.pdf", "[ABC] [British] [Gas] {n} {date}.pdf"},
		{"BritishGas_{{x}.tar.gz", "[British][Gas]_{{[x]}.[tar].gz"},
		{".pdf", ".pdf"},
	} {
		s, err := ParseShape(tt.shape)
		if err != nil {
			t.Fatal(err)
		}
		got, n := "", 0
		for _, p := range s.Pieces() {
			if p.Word < 0 {
				got += p.Text
				continue
			}
			if p.Word != n {
				t.Errorf("%q: word %d numbered %d", tt.shape, n, p.Word)
			}
			got += "[" + p.Text + "]"
			n++
		}
		if got != tt.want || n != len(s.Words()) {
			t.Errorf("%q.Pieces() = %q (%d words), want %q", tt.shape, got, n, tt.want)
		}
	}
}

func TestWithParts(t *testing.T) {
	tests := []struct {
		shape string
		picks []Pick
		want  string // "" for refused
		texts []string
	}{
		{"ABC British Gas Invoice {date:YYYYMMDD}.pdf", []Pick{{1, 2, "issuer"}, {3, 3, "type"}},
			"ABC {issuer...} {type} {date:YYYYMMDD}.pdf", []string{"British Gas", "Invoice"}},
		{"British-Gas-Invoice_{date:YYYY-MM-DD}.pdf", []Pick{{0, 1, "issuer"}},
			"{issuer...}-Invoice_{date:YYYY-MM-DD}.pdf", []string{"British-Gas"}},
		{"BritishGasInvoice.pdf", []Pick{{1, 1, "x"}}, "British{x}Invoice.pdf", []string{"Gas"}},
		{"Scan {n} of {date:YYYYMMDD} x.pdf", []Pick{{0, 0, "a"}}, "{a} {n} of {date:YYYYMMDD} x.pdf", []string{"Scan"}},
		// Refused: across a part, overlapping, side by side, a name taken or not a name.
		{"Scan {n} of x.pdf", []Pick{{0, 1, "a"}}, "", nil},
		{"a b c.pdf", []Pick{{0, 1, "x"}, {1, 2, "y"}}, "", nil},
		{"ab.pdf", []Pick{{0, 0, "x"}}, "{x}.pdf", []string{"ab"}},
		{"AbCd.pdf", []Pick{{0, 0, "x"}, {1, 1, "y"}}, "", nil},
		{"Scan {n} x.pdf", []Pick{{1, 1, "n"}}, "", nil},
		{"a b.pdf", []Pick{{0, 0, "date"}}, "", nil},
		{"a b.pdf", []Pick{{0, 5, "x"}}, "", nil},
	}
	for _, tt := range tests {
		s, err := ParseShape(tt.shape)
		if err != nil {
			t.Fatalf("ParseShape(%q): %v", tt.shape, err)
		}
		got, err := s.WithParts(tt.picks)
		if tt.want == "" {
			if !errors.Is(err, ErrTemplate) {
				t.Errorf("%q.WithParts(%v) = %q, %v; want refused", tt.shape, tt.picks, got.String(), err)
			}
			continue
		}
		if err != nil || got.String() != tt.want {
			t.Errorf("%q.WithParts(%v) = %q, %v; want %q", tt.shape, tt.picks, got.String(), err, tt.want)
		}
		ws := s.Words()
		for i, p := range tt.picks {
			if text := p.Text(ws, s); text != tt.texts[i] {
				t.Errorf("%q pick %v text = %q, want %q", tt.shape, p, text, tt.texts[i])
			}
		}
	}
}

func TestSubstitute(t *testing.T) {
	tests := []struct{ t, text, name, want string }{
		{"{YYYY}-{MM}-{DD} ABC British Gas Invoice.pdf", "British Gas", "issuer",
			"{YYYY}-{MM}-{DD} ABC {issuer} Invoice.pdf"},
		{"{YYYY}-{MM}-{DD} ABC {issuer} Invoice.pdf", "invoice", "type", "{YYYY}-{MM}-{DD} ABC {issuer} {type}.pdf"},
		{"received/Gas/gas bills", "Gas", "x", "received/{x}/{x} bills"},
		{"Gasworks Gas", "Gas", "x", "Gasworks {x}"},
		{"BritishGas", "Gas", "x", "British{x}"},
		{"{{Gas}} Gas", "Gas", "x", "{{{x}}} {x}"},
		{"EDF", "EDF", "x", "{x}"},
		{"nothing here", "Gas", "x", "nothing here"},
	}
	for _, tt := range tests {
		if got := Substitute(tt.t, tt.text, tt.name); got != tt.want {
			t.Errorf("Substitute(%q, %q) = %q, want %q", tt.t, tt.text, got, tt.want)
		}
	}
}

func TestWiden(t *testing.T) {
	tests := []struct {
		rule, offer string
		want, text  string // want "" for not similar
	}{
		{"EDF-Invoice_{date:YYYY-MM-DD}.pdf", "British-Gas-Invoice_{date:YYYY-MM-DD}.pdf",
			"{1...}-Invoice_{date:YYYY-MM-DD}.pdf", "EDF"},
		{"EDF Bill {date:DD.MM.YYYY}.pdf", "Octopus Bill {date:DD.MM.YYYY}.pdf", "{1} Bill {date:DD.MM.YYYY}.pdf", "EDF"},
		{"edf bill {date:DD.MM.YYYY}.pdf", "EDF Water Bill {date:DD.MM.YYYY}.pdf", "", ""},
		{"Acme Energy Bill.pdf", "Acme Water Bill.pdf", "Acme {1} Bill.pdf", "Energy"},
		// Not similar: different dates, a stretch at an end with only the extension the same, two stretches,
		// the same name, or a part in the stretch.
		{"EDF {date:DD.MM.YYYY}.pdf", "EDF {date:YYYY-MM-DD}.pdf", "", ""},
		{"EDF-Invoice_{date:YYYY-MM-DD}.pdf", "Gas-Invoice_{date:YYYY-M-D}.pdf", "{1}-Invoice_{date:YYYY-MM-DD}.pdf",
			"EDF"},
		{"EDF.pdf", "Octopus.pdf", "", ""},
		{"A x B.pdf", "C x D.pdf", "", ""},
		{"Bill.pdf", "bill.pdf", "", ""},
		{"Bill {n} x.pdf", "Bill y x.pdf", "", ""},
		{"Bill.pdf", "Bill.txt", "", ""},
	}
	for _, tt := range tests {
		r, err := ParseShape(tt.rule)
		if err != nil {
			t.Fatal(err)
		}
		o, err := ParseShape(tt.offer)
		if err != nil {
			t.Fatal(err)
		}
		got, text, ok := r.Widen(o, "1")
		if tt.want == "" {
			if ok {
				t.Errorf("%q.Widen(%q) = %q, want not similar", tt.rule, tt.offer, got.String())
			}
			continue
		}
		if !ok || got.String() != tt.want || text != tt.text {
			t.Errorf("%q.Widen(%q) = %q, %q, %v; want %q, %q", tt.rule, tt.offer, got.String(), text, ok, tt.want,
				tt.text)
		}
	}
}
