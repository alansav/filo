package view

import (
	"fmt"
	"strings"
)

// Choice is one answer to a question: its key (a letter), the word that also selects it, and what it does, for the
// line that lists the choices.
type Choice struct {
	Key, Word, Label string
}

// Ask writes a question and its choices, without a newline, for the answer to follow on the same line: "Delete all
// 5, select one by one, or none? [a/s/N] ". The question is a template marking each choice's word with %c, in the
// order of the choices ("Delete %c 5, %c one by one, or %c?"); the word is shown with its key, its first letter,
// underlined (docs/design/terminal-output.md, Prompts), and capitalised when it starts the question. The template is
// never searched for a word, and its text is escaped as any text is. The default is capitalised in the list; it is
// always the safe choice, and Enter or the end of input takes it. A template whose markers do not match the
// choices, or a word that does not start with its key, is a programming error: Ask panics.
func (r *Renderer) Ask(template string, choices []Choice, def string) {
	parts := strings.Split(template, "%c")
	if len(parts) != len(choices)+1 {
		panic(fmt.Sprintf("view.Ask: %q has %d %%c markers for %d choices", template, len(parts)-1, len(choices)))
	}
	spans := []span{styled(parts[0], bold)}
	for i, c := range choices {
		if len(c.Key) != 1 || !strings.HasPrefix(c.Word, c.Key) {
			panic(fmt.Sprintf("view.Ask: the word %q does not start with its key %q", c.Word, c.Key))
		}
		word := c.Word
		if i == 0 && parts[0] == "" {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		spans = append(spans, styled(word[:1], bold+underline), styled(word[1:], bold), styled(parts[i+1], bold))
	}
	r.prompt(append(spans, r.keys(choices, def))...)
}

// Confirm writes a yes/no question (its choices y and n, and l when the list above it was cut) and its choices,
// without a newline: "Delete these 300 files? [y/N/l] ". The question is plain text, never read as a template, so a
// name in it is shown as it is; its words are not in it, so only the list names the keys.
func (r *Renderer) Confirm(question string, choices []Choice, def string) {
	for _, c := range choices {
		if c.Key != "y" && c.Key != "n" && c.Key != "l" {
			panic(fmt.Sprintf("view.Confirm: %q is not a yes/no question's choice; use Ask", c.Key))
		}
	}
	r.prompt(styled(question, bold), r.keys(choices, def))
}

// keys is the list of choices at the end of a question, " [a/s/N] ", the default capitalised.
func (r *Renderer) keys(choices []Choice, def string) span {
	keys := make([]string, len(choices))
	for i, c := range choices {
		keys[i] = c.Key
		if c.Key == def {
			keys[i] = strings.ToUpper(c.Key)
		}
	}
	return plain(" [" + strings.Join(keys, "/") + "] ")
}

// Choose writes a select-mode item's choices on one line, indented under it, for the answer to follow: "d delete ·
// r new retention · s skip · q quit  › ".
func (r *Renderer) Choose(choices []Choice) {
	parts := make([]string, len(choices))
	for i, c := range choices {
		parts[i] = c.Key + " " + c.Label
	}
	r.prompt(spaces(8), plain(strings.Join(parts, r.sep())), plain("  "+r.chevron()+" "))
}

// AskText writes a question asking for a value (a retention), indented under a select-mode item.
func (r *Renderer) AskText(question string) {
	r.prompt(spaces(8), plain(question), plain("  "+r.chevron()+" "))
}

// prompt writes spans with no newline, in one call.
func (r *Renderer) prompt(spans ...span) { r.out(r.render(spans)) }

// Again says which answers a question takes, after one it did not understand: "  answer a (all), s (select), l
// (list) or n (none)".
func (r *Renderer) Again(choices []Choice) {
	parts := make([]string, len(choices))
	for i, c := range choices {
		parts[i] = c.Key + " (" + c.Word + ")"
	}
	text := strings.Join(parts, ", ")
	if i := strings.LastIndex(text, ", "); i >= 0 {
		text = text[:i] + " or " + text[i+2:]
	}
	r.write(spaces(2), styled("answer "+text, yellow))
}

// Pick matches an answer to a choice: its key or its word, in any case, with spaces around it ignored; a blank
// answer is the default. ok is false for an answer that matches nothing.
func Pick(answer string, choices []Choice, def string) (key string, ok bool) {
	a := strings.ToLower(strings.TrimSpace(answer))
	if a == "" {
		return def, true
	}
	for _, c := range choices {
		if a == c.Key || a == c.Word {
			return c.Key, true
		}
	}
	return "", false
}

// chevron is "›" in colour, ">" plain.
func (r *Renderer) chevron() string { return r.pick("›", ">") }
