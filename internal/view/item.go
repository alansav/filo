package view

import (
	"strconv"
	"strings"
)

// Item writes the head of a select-mode item: its place in the run and what it is, "[3/14]  past its retention ·
// until 2024-12-31 · 12 MB". The lines under it (ItemPath) show full paths: it is the last look before a deletion.
func (r *Renderer) Item(n, total int, facts ...string) {
	r.write(styled("["+strconv.Itoa(n)+"/"+strconv.Itoa(total)+"]", bold), plain("  "+strings.Join(facts, r.sep())))
}

// ItemPath writes a file under an item, in full, with what happens to it ("keep", "delete", or "" for a file alone)
// and a note.
func (r *Renderer) ItemPath(word, root, rel, note string) {
	spans := []span{spaces(10)}
	switch word {
	case "keep":
		spans = append(spans, styled("keep", green), spaces(5))
	case "delete":
		spans = append(spans, styled("delete", red), spaces(3))
	case "":
	default:
		spans = append(spans, plain(word), spaces(9-len(word)))
	}
	spans = append(spans, name(r.Full(root, rel)))
	if note != "" {
		spans = append(spans, spaces(3), styled(note, dim))
	}
	r.write(spans...)
}

// ItemTakes writes, under a copy kept in a select-mode item, the tags it takes from the copies deleted:
// "                   -> takes the tags urgent; type:bill from the copies deleted". Nothing when tags is empty.
func (r *Renderer) ItemTakes(tags []string) {
	if len(tags) > 0 {
		r.write(spaces(19), plain(r.arrow()+" "), plain(takesText(tags)))
	}
}

// ResultFile writes what was done with a file under an item: "        ✓ deleted b/contract.pdf", or with a reason
// after the file. The file is shown as a name (a trailing space as \x20).
func (r *Renderer) ResultFile(m Mark, what, root, rel string, reason Reason) {
	spans := []span{spaces(8), r.mark(m), plain(" " + what + " "), name(r.Path(root, rel))}
	if !reason.empty() {
		spans = append(spans, plain(": "))
		spans = append(spans, r.reason(reason)...)
	}
	r.write(spans...)
}

// Result writes what was done with an item, under its choices: "        ✓ deleted".
func (r *Renderer) Result(m Mark, text string) { r.write(spaces(8), r.mark(m), plain(" "+text)) }

// ResultWhy writes what was done with an item and why: "        ! not deleted: a directory on its path changed (a)",
// each path in the reason shown as lists show paths.
func (r *Renderer) ResultWhy(m Mark, text string, why Reason) {
	r.write(append([]span{spaces(8), r.mark(m), plain(" " + text + ": ")}, r.reason(why)...)...)
}
