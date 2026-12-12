package view

import "strings"

// InboxLine is an inbox's waiting line (docs/design/file-rules.md, "The waiting line"): the files a rule matches and
// can file (ToFile), those it matches that cannot be filed (Stuck), those no rule matches (NoRule), how many days
// the oldest of them has waited, the files with a question waiting, and the hint the command adds after it.
type InboxLine struct {
	Root, Dir     string // the inbox: its root, and its directory relative to it ("" for the root itself)
	ToFile, Stuck int
	NoRule        int
	OldestDays    int
	Questions     int
	Hint          string
}

// Inboxes writes each inbox's waiting line under the attention marker: "  ! inbox/: 2 to file, 5 no rule matches,
// the oldest 41 days; 2 waiting for an answer (filo rules apply)". A count of none is left out.
func (r *Renderer) Inboxes(ls []InboxLine) {
	for _, l := range ls {
		dir := r.Tilde(l.Root) + "/"
		if l.Dir != "" {
			dir = r.Path(l.Root, l.Dir) + "/"
		}
		var files []string
		if l.ToFile > 0 {
			files = append(files, Count(int64(l.ToFile))+" to file")
		}
		if l.Stuck > 0 {
			files = append(files, Count(int64(l.Stuck))+" that cannot be filed")
		}
		if l.NoRule > 0 {
			files = append(files, Count(int64(l.NoRule))+" no rule matches")
		}
		switch {
		case len(files) == 0:
		case l.OldestDays == 0:
			files = append(files, "the oldest under a day")
		default:
			files = append(files, "the oldest "+Plural(int64(l.OldestDays), "day", "days"))
		}
		parts := []string{}
		if len(files) > 0 {
			parts = append(parts, strings.Join(files, ", "))
		}
		if l.Questions > 0 {
			parts = append(parts, Count(int64(l.Questions))+" waiting for an answer")
		}
		after := ": " + strings.Join(parts, "; ")
		if l.Hint != "" {
			after += " (" + l.Hint + ")"
		}
		r.write(spaces(2), r.mark(Attention), plain(" "), name(dir), plain(after))
	}
}
