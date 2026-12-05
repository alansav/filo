package view

import (
	"slices"
	"strings"
)

// Reason is filo's own text about something (why it was refused or skipped), with the paths in it kept apart: each
// is shown as lists show paths (Path: relative to the heading's root if it is in it, else in full, escaped as a
// name), never found by searching the text (docs/design/terminal-output.md, Long lists).
type Reason struct{ parts []reasonPart }

type reasonPart struct {
	text      string
	root, rel string
	path      bool
}

// Says is a reason of text alone.
func Says(text string) Reason { return Reason{}.Text(text) }

// Text is the reason with text after it.
func (x Reason) Text(s string) Reason {
	if s == "" {
		return x
	}
	return Reason{append(slices.Clip(x.parts), reasonPart{text: s})}
}

// Path is the reason with a path after it: a root and a path in it ('/' separators), or a path in no root (root "").
func (x Reason) Path(root, rel string) Reason {
	return Reason{append(slices.Clip(x.parts), reasonPart{root: root, rel: rel, path: true})}
}

// empty reports whether the reason says nothing.
func (x Reason) empty() bool { return len(x.parts) == 0 }

// key is the reason's whole text, paths in full: two problems with the same key have the same reason.
func (x Reason) key() string {
	var b strings.Builder
	for _, p := range x.parts {
		if p.path {
			b.WriteString("\x00" + join(p.root, p.rel) + "\x00") // a path never reads as the same text
		} else {
			b.WriteString(p.text)
		}
	}
	return b.String()
}

// reason is the spans that show a reason.
func (r *Renderer) reason(x Reason) []span {
	spans := make([]span, 0, len(x.parts))
	for _, p := range x.parts {
		switch {
		case p.path && (p.rel == "." || p.rel == ""):
			spans = append(spans, name(r.Full(p.root, ""))) // a root itself, in full: "." would say nothing
		case p.path:
			spans = append(spans, name(r.Path(p.root, p.rel)))
		default:
			spans = append(spans, plain(r.shorten(p.text)))
		}
	}
	return spans
}
