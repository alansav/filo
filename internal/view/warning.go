package view

// Warning writes a warning that must not be missed, before a question about something that cannot be undone from
// Filo (filo roots remove): a first line with the attention marker and title in bold ("! WARNING: this forgets
// every decision about these files:"), then each line under it, indented. In colour the title is yellow as well.
func (r *Renderer) Warning(title string, lines ...string) {
	st := bold
	if r.o.Color {
		st = bold + yellow
	}
	r.write(r.mark(Attention), plain(" "), styled("WARNING: "+title, st))
	for _, l := range lines {
		r.write(spaces(4), plain(l))
	}
}
