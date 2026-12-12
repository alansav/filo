package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/cli/complete"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Bash completion (docs/design/bash-completion.md): filo completion bash prints the script, which on Tab runs
// filo __complete LINE WORD and gives bash its answer.

// completionScript is what filo completion bash prints: it hands filo the line up to the cursor and the word bash
// replaces, reads the answer with mapfile (never through word splitting or globbing), and sets bash's options for
// it. No tab and no backslash in it: the Renderer prints it line by line, escaped, unchanged.
const completionScript = `# bash completion for filo: source <(filo completion bash)
_filo() {
    local out
    mapfile -t out < <(command filo __complete "${COMP_LINE:0:COMP_POINT}" "$2" 2>/dev/null)
    [[ ${#out[@]} -gt 0 ]] || return 0
    if [[ ${out[0]} == files ]]; then
        compopt -o filenames
    else
        compopt -o nospace
    fi
    COMPREPLY=("${out[@]:1}")
}
complete -F _filo filo`

// completion is filo completion bash.
func (e *env) completion(args []string) error {
	fl := e.flags("completion")
	pos, err := e.parse(fl, "completion", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || pos[0] != "bash" {
		return usageError{"completion takes one shell: bash"}
	}
	for _, line := range strings.Split(completionScript, "\n") {
		e.view.Line(line)
	}
	return nil
}

// completeCmd is filo __complete LINE WORD: never an error, nothing on stderr; nothing to offer is an empty answer.
func (e *env) completeCmd(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return nil
	}
	c := &completer{e: e, ctx: ctx, l: complete.Parse(args[0], args[1])}
	c.home = e.getenv("HOME")
	c.cwd, _ = os.Getwd()
	if c.home != "" {
		c.realHome = real(c.home)
	}
	c.realCwd = real(c.cwd)
	mode, cands := "words", []cand(nil)
	if c.l.OK && len(c.l.Args) > 0 {
		mode, cands = c.answer()
	}
	if mode == filesMode && slices.ContainsFunc(cands, func(k cand) bool { return k.absent }) {
		// bash, quoting file names, ends a directory it cannot find on disk with a space, not its /: Filo quotes and
		// ends this answer itself.
		mode = wordsMode
	}
	if c.s != nil {
		c.s.Close()
	}
	e.view.Completions(mode, c.format(mode, cands))
	return nil
}

// cand is a candidate: the whole argument it completes to, and whether it is finished (a space follows), not a key
// or a directory to go on typing from. A path is matched in its case, as file names are (only tags ignore case); an
// absent directory is one only the register knows (missing or deleted), which bash cannot see on disk.
type cand struct {
	text   string
	done   bool
	path   bool
	absent bool
}

// The modes of an answer: files, which bash quotes itself (file names: a list shows only their last part, a
// directory gets its /), and words, which Filo quotes and ends itself.
const (
	filesMode = "files"
	wordsMode = "words"
)

type completer struct {
	e         *env
	ctx       context.Context
	l         complete.Line
	home, cwd string // as given ($HOME, the current directory), to write candidates as typed
	// realHome and realCwd are home and cwd with their symlinks resolved, as the register keeps paths.
	realHome, realCwd string
	db                string // --db typed on the line
	dbAsIs            bool   // given as --db=PATH, which the shell passes as it is: no ~ expanded
	s                 *store.Store
	opened            bool
	roots             []store.Root
	// given are the values of the flags given before the word being completed, by name without dashes
	// (rules set --directory DIR --name <Tab> completes DIR's patterns).
	given map[string]string
}

// dbArg is the register the line names: --db as typed (its ~ expanded unless given as --db=PATH), then $FILO_DB; ""
// for the default. ok is false for a ~ with no home directory.
func (c *completer) dbArg() (string, bool) {
	switch {
	case c.db == "":
		return c.e.getenv("FILO_DB"), true
	case c.dbAsIs:
		return c.db, true
	}
	db := c.expand(c.db)
	return db, db != ""
}

// store opens the register read only, once; nil if it cannot be read (completion then works from the disk alone).
func (c *completer) store() *store.Store {
	if c.opened {
		return c.s
	}
	c.opened = true
	db, ok := c.dbArg()
	if !ok {
		return nil
	}
	s, err := store.OpenReadOnly(c.ctx, db)
	if err != nil {
		return nil
	}
	c.s = s
	if c.roots, err = s.Roots(c.ctx); err != nil {
		c.roots = nil
	}
	return s
}

// format keeps the candidates that start with what is typed (a path in its case, the rest in any case, as tags
// match), each as what replaces bash's word, and leaves out what cannot be typed.
func (c *completer) format(mode string, cands []cand) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range cands {
		if !complete.Typable(k.text) || seen[k.text] {
			continue
		}
		seen[k.text] = true
		var s string
		var ok bool
		switch {
		case k.path && !strings.HasPrefix(k.text, c.l.Current),
			len(k.text) < len(c.l.Current) || !strings.EqualFold(k.text[:len(c.l.Current)], c.l.Current):
			continue
		case mode == filesMode:
			s, ok = c.l.Rest(k.text)
		default:
			s, ok = c.l.Insert(k.text, k.done)
		}
		if ok {
			out = append(out, s)
		}
	}
	return out
}

// answer works out what the argument being completed is, and what to offer for it.
func (c *completer) answer() (string, []cand) {
	words := c.l.Args[1:]
	cur := c.l.Current
	// The flags before the command: --db (and --version, which takes no command).
	i := 0
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		if words[i] == "--version" {
			return wordsMode, nil // it takes no command
		}
		if v, ok := flagValue(words[i], "db"); ok {
			c.db, c.dbAsIs = v, true
		} else if isFlag(words[i], "db") {
			if i+1 == len(words) {
				return filesMode, c.pathsOf(cur, plainPaths)
			}
			c.db, c.dbAsIs = words[i+1], false
			i++
		}
		i++
	}
	if i == len(words) {
		switch {
		case strings.HasPrefix(cur, "--db="):
			return filesMode, prefixed("--db=", c.pathsAsIs(strings.TrimPrefix(cur, "--db=")))
		case strings.HasPrefix(cur, "-"):
			return wordsMode, []cand{{text: "--db", done: true}, {text: "--version", done: true}}
		}
		return wordsMode, commandCands()
	}
	cmd, rest := words[i], words[i+1:]
	switch cmd {
	case "help":
		if len(rest) == 0 {
			return wordsMode, commandCands()
		}
		return wordsMode, nil
	}
	h, ok := commandHelps[cmd]
	if !ok {
		return wordsMode, nil
	}
	if len(h.parts) > 0 {
		// A page of parts (file set, file get): the part of the subcommand typed, or all their usage lines to
		// offer the subcommands.
		sub, _ := fileSub(rest)
		if p := h.part(sub); len(p.parts) == 0 {
			h = p
		} else {
			var all commandHelp
			for _, p := range h.parts {
				all.usage = append(all.usage, p.usage...)
			}
			h = all
		}
	}
	return c.command(cmd, h, rest)
}

// commandCands are the commands, for the word after filo (or after filo help).
func commandCands() []cand {
	out := []cand{{text: "help", done: true}}
	for name := range commandHelps {
		out = append(out, cand{text: name, done: true})
	}
	return out
}

// command completes an argument of cmd, whose arguments before it are rest.
func (c *completer) command(cmd string, h commandHelp, rest []string) (string, []cand) {
	usages := complete.Usages(h.usage)
	list := flagList(h)
	valued := map[string]complete.Flag{"db": {Name: "--db", Value: "PATH"}}
	for _, u := range usages {
		for _, f := range u.Flags {
			if f.Value != "" {
				valued[strings.TrimLeft(f.Name, "-")] = f
			}
		}
	}
	for _, f := range list {
		if f.Value != "" {
			valued[strings.TrimLeft(f.Name, "-")] = f
		}
	}
	// The positional arguments before this one, and a flag waiting for its value (this argument).
	var pos []string
	var pending *complete.Flag
	ended := false
	c.given = map[string]string{}
	for j := 0; j < len(rest); j++ {
		w := rest[j]
		switch {
		case !ended && w == "--":
			ended = true
		case !ended && strings.HasPrefix(w, "-") && w != "-":
			name, value, inline := strings.Cut(strings.TrimLeft(w, "-"), "=")
			f, takes := valued[name]
			switch {
			case name == "db" && inline:
				c.db, c.dbAsIs = value, true
			case takes && inline:
				c.given[name] = value
			case takes && j+1 == len(rest):
				pending = &f
			case takes:
				if name == "db" {
					c.db, c.dbAsIs = rest[j+1], false
				}
				c.given[name] = rest[j+1]
				j++
			}
		default:
			pos = append(pos, w)
		}
	}
	// The subcommand, if the first positional argument is one, and the usage lines that apply.
	subs := map[string]bool{}
	for _, u := range usages {
		if len(u.Words) > 1 {
			subs[u.Words[1]] = true
		}
	}
	sub, args := "", pos
	if len(pos) > 0 && subs[pos[0]] {
		sub, args = pos[0], pos[1:]
	}
	var apply []complete.Usage
	for _, u := range usages {
		if (sub == "" && len(u.Words) == 1) || (sub != "" && len(u.Words) > 1 && u.Words[1] == sub) {
			apply = append(apply, u)
		}
	}
	cur := c.l.Current
	switch {
	case pending != nil:
		return c.fetch(flagSource(cmd, sub, *pending), cur, args)
	case !ended && strings.HasPrefix(cur, "-"):
		if name, value, ok := strings.Cut(strings.TrimLeft(cur, "-"), "="); ok {
			if f, takes := valued[name]; takes {
				k := flagSource(cmd, sub, f)
				if k == srcPlainPaths {
					// --o=PATH: the shell passes it as it is, so no ~ is offered.
					return filesMode, prefixed(cur[:len(cur)-len(value)], c.pathsAsIs(value))
				}
				mode, cands := c.fetch(k, value, args)
				return mode, prefixed(cur[:len(cur)-len(value)], cands)
			}
			return wordsMode, nil
		}
		return wordsMode, flagCands(cmd, apply, h)
	case cmd == "tag" || cmd == "untag":
		return c.tagArgs(cmd == "untag", pos)
	}
	mode, cands := "", []cand(nil)
	if len(pos) == 0 {
		for s := range subs {
			cands = append(cands, cand{text: s, done: true})
		}
		mode = wordsMode
	}
	for _, u := range apply {
		for _, a := range slots(u.Args, len(args)) {
			k := argSource(cmd, sub, a.Name)
			if k == srcNothing || k == srcUnknown {
				continue
			}
			m, cs := c.fetch(k, cur, args)
			cands = append(cands, cs...)
			if mode == "" || m == filesMode {
				mode = m // files wins: a subcommand reads as a file name there too
			}
		}
	}
	if mode == "" {
		mode = wordsMode
	}
	return mode, cands
}

// flagList is a command's flag list, each name of a flag known by two given apart.
func flagList(h commandHelp) []complete.Flag {
	var out []complete.Flag
	for _, t := range h.flags {
		out = append(out, complete.ParseFlag(t.Name)...)
	}
	return out
}

// flagCands are the flags the usage lines that apply name (their command's whole list for "[flags]"), each by every
// name the flag list gives it (-r and --recursive), and --db, which every command but completion takes.
func flagCands(cmd string, apply []complete.Usage, h commandHelp) []cand {
	var out []cand
	if cmd != "completion" {
		out = append(out, cand{text: "--db", done: true})
	}
	names := map[string][]complete.Flag{} // a flag's name -> every name of it
	for _, t := range h.flags {
		fs := complete.ParseFlag(t.Name)
		for _, f := range fs {
			names[f.Name] = fs
		}
	}
	for _, u := range apply {
		fs := u.Flags
		if u.AllFlags {
			fs = flagList(h)
		}
		for _, f := range fs {
			if all, ok := names[f.Name]; ok {
				for _, a := range all {
					out = append(out, cand{text: a.Name, done: true})
				}
			} else {
				out = append(out, cand{text: f.Name, done: true})
			}
		}
	}
	return out
}

// slots are the arguments the argument at index n of a usage line's arguments can be, allowing for optional ones
// left out and repeated ones given again: tag FILE... TAG...'s second is a FILE or a TAG.
func slots(args []complete.Arg, n int) []complete.Arg {
	var out []complete.Arg
	seen := map[int]bool{}
	var walk func(slot, given int)
	walk = func(slot, given int) {
		if slot >= len(args) {
			return
		}
		a := args[slot]
		if given == n {
			if !seen[slot] {
				seen[slot] = true
				out = append(out, a)
			}
		} else {
			walk(slot+1, given+1)
			if a.Repeat {
				walk(slot, given+1)
			}
		}
		if a.Optional {
			walk(slot+1, given)
		}
	}
	walk(0, 0)
	return out
}

// srcKind is where the candidates for an argument or a flag's value come from.
type srcKind int

const (
	srcUnknown         srcKind = iota // a placeholder completion does not know: TestEveryPlaceholderHasASource fails
	srcNothing                        // a new value Filo cannot guess (N, VALUE, a new name, a pattern)
	srcPlainPaths                     // any file name: a file to write (-o FILE, --db PATH)
	srcAnyDirs                        // any directory (roots add)
	srcRootDirs                       // directories inside the roots
	srcCSVPaths                       // .csv files (update, duplicates apply)
	srcRegisteredPaths                // files and directories, on disk and in the register
	srcRoots                          // the roots (roots set)
	srcIndexDirs                      // directories with an index (indexes remove, refresh)
	srcIndexNames                     // the names of a directory's indexes (indexes --page)
	srcRuleDirs                       // directories with rules (rules set and remove --directory, move, copy)
	srcRulePatterns                   // the patterns of a directory's rules (rules set and remove --name)
	srcRuleIDs                        // every rule's short ID, as filo rules lists it (rules set, remove, …)
	srcNotCounted                     // what filo duplicates lists (duplicates include)
	srcPolicies                       // policy names
	srcTriggers                       // trigger names
	srcDevices                        // the names of the devices met in a journal
	srcSnapshots                      // the restorable snapshots, by time as listed (snapshots restore)
	srcTags                           // tags in use
	srcTagsAndKeys                    // tags in use, and key: for each key (tags rename OLD)
	srcKeys                           // key: for each key in use or defined (tags info KEY:)
	srcKeyWords                       // date, string, list, once, several (tags set)
	srcListValues                     // a list key's values in use and not allowed yet (tags add)
	srcAllowedValues                  // a list key's allowed values, and key: for a key set (tags remove)
	srcDecisions                      // always, records, counted (set --duplicates)
	srcCoverWords                     // today, open, none (find --covers)
	srcRootRelDirs                    // directories inside the root given, relative to it (roots ignore ENTRY)
	srcIgnoreEntries                  // the ignore list of the root given (roots include ENTRY)
)

// argSource is where an argument of a usage line completes from (docs/design/bash-completion.md, "What each
// argument completes"): an override for the subcommand, or its placeholder word's default.
func argSource(cmd, sub, name string) srcKind {
	switch cmd + " " + sub + " " + name {
	case "roots add DIR":
		return srcAnyDirs
	case "roots set DIR", "roots remove DIR", "roots ignore ROOT", "roots include ROOT":
		return srcRoots
	case "roots ignore ENTRY":
		return srcRootRelDirs
	case "roots include ENTRY":
		return srcIgnoreEntries
	case "update  FILE", "duplicates apply FILE":
		return srcCSVPaths
	case "indexes remove DIR", "indexes refresh DIR":
		return srcIndexDirs
	case "rules move OLD", "rules copy OLD":
		return srcRuleDirs
	case "rules move NEW", "rules copy NEW":
		return srcRootDirs
	case "rules set ID", "rules remove ID", "rules disable ID", "rules enable ID", "rules copy ID":
		return srcRuleIDs
	case "duplicates include PATH":
		return srcNotCounted
	case "journal trust DEVICE", "journal untrust DEVICE", "journal retire DEVICE", "journal restore DEVICE":
		return srcDevices
	case "snapshots restore SNAPSHOT":
		return srcSnapshots
	case "retention add NAME", "retention add VALUE", "retention set VALUE", "device name NAME", "triggers add NAME":
		return srcNothing
	case "triggers set NAME", "triggers rename OLD", "triggers rename NEW", "triggers remove NAME",
		"triggers info NAME":
		return srcTriggers
	case "retention set NAME", "retention rename OLD", "retention rename NEW", "retention remove NAME",
		"retention info NAME":
		return srcPolicies
	case "tags rename OLD":
		return srcTagsAndKeys
	case "tags rename NEW":
		return srcTags
	case "tags info KEY:", "tags set KEY:":
		return srcKeys
	case "tags set date|string|list|once|several":
		return srcKeyWords
	case "tags add KEY:VALUE":
		return srcListValues
	case "tags remove KEY:VALUE|KEY:":
		return srcAllowedValues
	}
	switch name {
	case "DIR":
		return srcRootDirs
	case "FILE", "PATH":
		return srcRegisteredPaths
	case "TAG":
		return srcTags
	case "POLICY":
		return srcPolicies
	}
	return srcUnknown
}

// flagSource is where a flag's value completes from.
func flagSource(cmd, sub string, f complete.Flag) srcKind {
	switch {
	case f.Name == "--db" || f.Value == "FILE" || f.Value == "PATH":
		return srcPlainPaths
	case f.Value == "TAG":
		return srcTags
	case f.Name == "--retention":
		return srcPolicies
	case f.Name == "--duplicates":
		return srcDecisions
	case cmd == "find" && f.Name == "--covers":
		return srcCoverWords
	case f.Name == "--trigger":
		return srcTriggers
	case cmd == "triggers" && (f.Name == "--description" || f.Name == "--frequency" || f.Name == "--next-review"):
		return srcNothing
	case cmd == "rules" && f.Name == "--directory" && sub != "add":
		return srcRuleDirs
	case cmd == "rules" && f.Name == "--directory":
		return srcRootDirs
	case cmd == "rules" && f.Name == "--name" && sub != "add":
		return srcRulePatterns
	case cmd == "rules" && f.Name == "--inbox":
		return srcRootDirs
	case f.Value == "TEMPLATE", cmd == "rules" && f.Value == "VALUE":
		return srcNothing
	case cmd == "indexes" && f.Name == "--page" && sub != "add":
		return srcIndexNames
	case cmd == "indexes" && f.Name == "--page", f.Name == "--name" && f.Value == "PATTERN",
		f.Value == "N", f.Value == "DATE", f.Value == "CELL", f.Value == "WHEN":
		return srcNothing
	}
	return srcUnknown
}

// fetch gets the candidates of a source for typed, the argument or value being completed; args are the positional
// arguments given before it, after the subcommand.
func (c *completer) fetch(k srcKind, typed string, args []string) (string, []cand) {
	switch k {
	case srcPlainPaths:
		return filesMode, c.pathsOf(typed, plainPaths)
	case srcAnyDirs:
		return filesMode, c.pathsOf(typed, anyDirs)
	case srcRootDirs:
		return filesMode, c.pathsOf(typed, rootDirs)
	case srcCSVPaths:
		return filesMode, c.pathsOf(typed, csvPaths)
	case srcRegisteredPaths:
		return filesMode, c.pathsOf(typed, registeredPaths)
	case srcRoots:
		return filesMode, c.registered(typed, c.rootPaths())
	case srcIndexDirs:
		return filesMode, c.registered(typed, c.indexDirs())
	case srcRuleDirs:
		return filesMode, c.registered(typed, c.ruleDirs())
	case srcNotCounted:
		return filesMode, c.registered(typed, c.notCounted())
	case srcIndexNames:
		return wordsMode, c.indexNames(args)
	case srcRulePatterns:
		return wordsMode, c.rulePatterns()
	case srcRuleIDs:
		return wordsMode, c.ruleIDCands()
	case srcPolicies:
		return wordsMode, c.policyCands()
	case srcTriggers:
		return wordsMode, c.triggerCands()
	case srcDevices:
		return wordsMode, c.deviceCands()
	case srcSnapshots:
		return wordsMode, c.snapshotCands()
	case srcTags:
		return wordsMode, c.tagCandsFor(typed, false)
	case srcTagsAndKeys:
		return wordsMode, c.tagCandsFor(typed, true)
	case srcKeys:
		return wordsMode, c.keyCands()
	case srcKeyWords:
		var out []cand
		for _, w := range []string{"date", "string", "list", "once", "several"} {
			out = append(out, cand{text: w, done: true})
		}
		return wordsMode, out
	case srcListValues:
		return wordsMode, c.listValueCands(typed, false)
	case srcAllowedValues:
		return wordsMode, c.listValueCands(typed, true)
	case srcDecisions:
		return wordsMode, []cand{{text: "always", done: true}, {text: "records", done: true}, {text: "counted", done: true}}
	case srcCoverWords:
		return wordsMode, []cand{{text: "today", done: true}, {text: "open", done: true}, {text: "none", done: true}}
	case srcRootRelDirs:
		return wordsMode, c.rootRelDirs(typed, args)
	case srcIgnoreEntries:
		return wordsMode, c.ignoreEntries(args)
	}
	return wordsMode, nil
}

// prefixed puts before each candidate the part of the argument before the value being completed (--db=).
func prefixed(before string, cands []cand) []cand {
	out := make([]cand, len(cands))
	for i, k := range cands {
		k.text = before + k.text
		out[i] = k
	}
	return out
}

// flagValue reports whether arg is -name=value or --name=value, with the value.
func flagValue(arg, name string) (string, bool) {
	n, v, ok := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	return v, ok && n == name
}

// isFlag reports whether arg is -name or --name.
func isFlag(arg, name string) bool { return arg == "-"+name || arg == "--"+name }

// pathKind is which entries of a directory a path argument completes to.
type pathKind int

const (
	plainPaths      pathKind = iota // every entry: a file to write (-o FILE, --db PATH)
	anyDirs                         // every directory (roots add)
	rootDirs                        // directories inside the roots, and those on the way to one
	csvPaths                        // directories, and .csv files
	registeredPaths                 // files and directories, on disk and in the register (missing and deleted too)
	diskFiles                       // files and directories on disk (tag, untag)
)

// pathsOf completes typed as a path, one level at a time as bash does: the entries of the directory typed so far
// whose names start with the rest. A hidden entry only once the name typed starts with '.'.
func (c *completer) pathsOf(typed string, kind pathKind) []cand {
	if strings.HasPrefix(typed, "~") && c.home == "" {
		return nil // no home directory to expand ~ to
	}
	if typed == "~" {
		return []cand{{text: "~/", path: true}}
	}
	if strings.HasPrefix(typed, "~") && !strings.HasPrefix(typed, "~/") {
		return nil // ~user: not Filo's to expand
	}
	dirPart, prefix := "", typed
	if k := strings.LastIndexByte(typed, '/'); k >= 0 {
		dirPart, prefix = typed[:k+1], typed[k+1:]
	}
	dir := c.abs(dirPart)
	if dir == "" {
		return nil
	}
	var out []cand
	seen := map[string]bool{}
	add := func(name string, isDir, absent bool) {
		if seen[name] || !strings.HasPrefix(name, prefix) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")) {
			return
		}
		seen[name] = true
		if isDir {
			out = append(out, cand{text: dirPart + name + "/", path: true, absent: absent})
		} else {
			out = append(out, cand{text: dirPart + name, done: true, path: true})
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && fi.IsDir() {
				isDir = true
			}
		}
		switch kind {
		case anyDirs:
			if !isDir {
				continue
			}
		case rootDirs:
			if !isDir || !c.nearRoot(filepath.Join(dir, name)) {
				continue
			}
		case csvPaths:
			if !isDir && !strings.EqualFold(filepath.Ext(name), ".csv") {
				continue
			}
		}
		add(name, isDir, false)
	}
	if kind == registeredPaths {
		if root, rel, ok := c.locate(dir); ok {
			if es, err := c.store().EntriesIn(c.ctx, root.ID, rel, prefix, 100); err == nil {
				for _, e := range es {
					add(e.Name, e.Dir, e.Dir) // a directory not on disk: the disk's entries came first
				}
			}
		}
	}
	return out
}

// pathsAsIs completes typed as a plain path the shell passes as it is (after --db= or --o=): no ~ expanded, so
// none is offered.
func (c *completer) pathsAsIs(typed string) []cand {
	if strings.HasPrefix(typed, "~") {
		return nil
	}
	return c.pathsOf(typed, plainPaths)
}

// abs is the directory a typed directory part names: the current directory for "", the home directory for ~/.
func (c *completer) abs(dirPart string) string {
	switch {
	case dirPart == "":
		return c.cwd
	case strings.HasPrefix(dirPart, "~/"):
		if c.home == "" {
			return ""
		}
		return filepath.Join(c.home, dirPart[2:])
	case filepath.IsAbs(dirPart):
		return filepath.Clean(dirPart)
	}
	return filepath.Join(c.cwd, dirPart)
}

// expand is a typed path, absolute: ~/ the home directory, a relative path from the current directory.
func (c *completer) expand(p string) string {
	if p == "~" {
		return c.home
	}
	return c.abs(p)
}

// real is p with its symlinks resolved, as the register keeps roots: for a path no longer on disk (a directory
// deleted since), the longest part of it still there, resolved, and the rest after it as it is.
func real(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(p, rest)
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// locate finds the root holding the directory dir and dir's path in it ('/'-separated, "" for the root).
func (c *completer) locate(dir string) (store.Root, string, bool) {
	if c.store() == nil {
		return store.Root{}, "", false
	}
	p := real(dir)
	var best store.Root
	for _, r := range c.roots {
		if (p == r.Path || within(p, r.Path)) && len(r.Path) > len(best.Path) {
			best = r
		}
	}
	if best.Path == "" {
		return store.Root{}, "", false
	}
	rel, err := filepath.Rel(best.Path, p)
	if err != nil {
		return store.Root{}, "", false
	}
	if rel == "." {
		rel = ""
	}
	return best, filepath.ToSlash(rel), true
}

// within reports whether p is strictly inside dir.
func within(p, dir string) bool {
	return strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

// nearRoot reports whether the directory p is a root, inside one, or on the way to one; with no register, every
// directory is.
func (c *completer) nearRoot(p string) bool {
	if c.store() == nil {
		return true
	}
	p = real(p)
	for _, r := range c.roots {
		if p == r.Path || within(p, r.Path) || within(r.Path, p) {
			return true
		}
	}
	return false
}

// registered completes typed from a list of registered absolute paths, each written as typed starts: from ~/,
// relative to the current directory, or absolute.
func (c *completer) registered(cur string, paths []string) []cand {
	var out []cand
	for _, p := range paths {
		var form string
		// The register's paths have their symlinks resolved: compared with the home and current directories
		// resolved too, and written from them as given.
		switch {
		case strings.HasPrefix(cur, "~"):
			if c.home == "" || (p != c.realHome && !within(p, c.realHome)) {
				continue
			}
			form = "~" + strings.TrimPrefix(p, c.realHome)
			if form == "~" {
				form = "~/"
			}
		case cur == "" || filepath.IsAbs(cur):
			form = p
		default:
			rel, err := filepath.Rel(c.realCwd, p)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			form = rel
		}
		out = append(out, cand{text: form, done: true, path: true})
	}
	return out
}

func (c *completer) rootPaths() []string {
	if c.store() == nil {
		return nil
	}
	var out []string
	for _, r := range c.roots {
		out = append(out, r.Path)
	}
	return out
}

func (c *completer) indexDirs() []string {
	s := c.store()
	if s == nil {
		return nil
	}
	ixs, err := s.TagIndexes(c.ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, ix := range ixs {
		out = append(out, ix.DirAbs())
	}
	return out
}

// indexNames are the names of the indexes on the directory given (args[0]), or the current directory.
func (c *completer) indexNames(args []string) []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	dir := c.cwd
	if len(args) > 0 {
		dir = c.expand(args[0])
	}
	dir = real(dir)
	ixs, err := s.TagIndexes(c.ctx)
	if err != nil {
		return nil
	}
	var out []cand
	for _, ix := range ixs {
		if ix.DirAbs() == dir {
			out = append(out, cand{text: ix.Name, done: true})
		}
	}
	return out
}

func (c *completer) ruleDirs() []string {
	s := c.store()
	if s == nil {
		return nil
	}
	rs, err := s.Rules(c.ctx, 0, "")
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range rs {
		out = append(out, filepath.Join(r.RootPath, filepath.FromSlash(r.Dir)))
	}
	return out
}

// givenRoot is the root args[0] names, if it is one.
func (c *completer) givenRoot(args []string) (store.Root, bool) {
	if len(args) == 0 || c.store() == nil {
		return store.Root{}, false
	}
	p := real(c.expand(args[0]))
	for _, r := range c.roots {
		if r.Path == p {
			return r, true
		}
	}
	return store.Root{}, false
}

// rootRelDirs completes typed as a directory inside the root given (args[0]), relative to it, one level at a time; a
// hidden one only once the name typed starts with '.'.
func (c *completer) rootRelDirs(typed string, args []string) []cand {
	root, ok := c.givenRoot(args)
	if !ok || strings.HasPrefix(typed, "/") {
		return nil
	}
	dirPart, prefix := "", typed
	if k := strings.LastIndexByte(typed, '/'); k >= 0 {
		dirPart, prefix = typed[:k+1], typed[k+1:]
	}
	entries, _ := os.ReadDir(filepath.Join(root.Path, filepath.FromSlash(dirPart)))
	var out []cand
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !strings.HasPrefix(name, prefix) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")) {
			continue
		}
		out = append(out, cand{text: dirPart + name + "/"})
	}
	return out
}

// ignoreEntries is the ignore list of the root given (args[0]).
func (c *completer) ignoreEntries(args []string) []cand {
	root, ok := c.givenRoot(args)
	if !ok {
		return nil
	}
	var out []cand
	for _, e := range root.Ignore {
		out = append(out, cand{text: e, done: true})
	}
	return out
}

// rulePatterns are the patterns of the rules at the directory given (args[0]).
func (c *completer) rulePatterns() []cand {
	if c.given["directory"] == "" || c.store() == nil {
		return nil
	}
	root, rel, ok := c.locate(c.expand(c.given["directory"]))
	if !ok {
		return nil
	}
	rs, err := c.s.Rules(c.ctx, root.ID, rel)
	if err != nil {
		return nil
	}
	var out []cand
	for _, r := range rs {
		if r.Dir == rel {
			out = append(out, cand{text: r.Pattern, done: true})
		}
	}
	return out
}

// notCounted are the paths filo duplicates lists: the excluded directories, and the copies of the contents kept out
// of the groups on purpose.
func (c *completer) notCounted() []string {
	s := c.store()
	if s == nil {
		return nil
	}
	var out []string
	if dirs, err := s.ExcludedDirs(c.ctx); err == nil {
		for _, d := range dirs {
			out = append(out, filepath.Join(d.RootPath, filepath.FromSlash(d.Path)))
		}
	}
	if always, records, err := s.AlwaysAndRecords(c.ctx); err == nil {
		for _, a := range always {
			for _, cp := range a.Copies {
				out = append(out, filepath.Join(cp.RootPath, filepath.FromSlash(cp.Path)))
			}
		}
		for _, r := range records {
			for _, cp := range r.Copies {
				out = append(out, filepath.Join(cp.RootPath, filepath.FromSlash(cp.Path)))
			}
		}
	}
	return out
}

func (c *completer) policyCands() []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	ps, err := s.Policies(c.ctx)
	if err != nil {
		return nil
	}
	var out []cand
	for _, p := range ps {
		out = append(out, cand{text: p.Name, done: true})
	}
	return out
}

// ruleIDCands are every rule's short ID, of both kinds, as filo rules lists them.
func (c *completer) ruleIDCands() []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	ids, err := s.RuleIDs(c.ctx)
	if err != nil {
		return nil
	}
	short := ruleid.Short(ids)
	var out []cand
	for _, id := range ids {
		out = append(out, cand{text: short[id], done: true})
	}
	return out
}

func (c *completer) triggerCands() []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	ts, err := s.Triggers(c.ctx)
	if err != nil {
		return nil
	}
	var out []cand
	for _, t := range ts {
		out = append(out, cand{text: t.Name, done: true})
	}
	return out
}

// tagCandsFor completes typed as a tag, from the tags in use; with keys, key: for each key too, a finished argument
// (tags rename OLD).
func (c *completer) tagCandsFor(typed string, keys bool) []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	in, err := s.TagsInUse(c.ctx)
	if err != nil {
		return nil
	}
	return tagCands(in, typed, keys)
}

// keyCands is key: for each key in use or with a definition, each a finished argument (tags info KEY:).
func (c *completer) keyCands() []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	in, err := s.TagsInUse(c.ctx)
	if err != nil {
		return nil
	}
	defs, err := s.TagKeys(c.ctx)
	if err != nil {
		return nil
	}
	var keys []string
	for _, t := range in {
		keys = append(keys, t.Key)
	}
	for _, d := range defs {
		keys = append(keys, d.Key)
	}
	slices.Sort(keys)
	var out []cand
	for _, k := range slices.Compact(keys) {
		if k != "" {
			out = append(out, cand{text: k + ":", done: true})
		}
	}
	return out
}

// listValueCands completes typed as a list key's value, in two steps as tagCands: for tags add (allowed false), each
// value files have that is not allowed yet; for tags remove, each allowed value, and key: (finished) for each key
// whose definition was set.
func (c *completer) listValueCands(typed string, allowed bool) []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	defs, err := s.TagKeys(c.ctx)
	if err != nil {
		return nil
	}
	var in []tags.Tag
	if !allowed {
		if in, err = s.TagsInUse(c.ctx); err != nil {
			return nil
		}
	}
	var ts []tags.Tag
	for _, d := range defs {
		if d.Type != tags.TypeList {
			continue
		}
		if allowed {
			for _, v := range d.Allowed {
				ts = append(ts, tags.Tag{Key: d.Key, Value: v})
			}
			continue
		}
		for _, t := range in {
			if t.Key == d.Key && !slices.ContainsFunc(d.Allowed, func(v string) bool { return tags.Fold(v) == t.Folded() }) {
				ts = append(ts, t)
			}
		}
	}
	if !allowed {
		return tagCands(ts, typed, false)
	}
	// Every list key was set, so key: is a finished argument (tagCands offers it once typed); a key set with no
	// allowed value has only key:.
	out := tagCands(ts, typed, true)
	if strings.Contains(typed, ":") {
		return out
	}
	for _, d := range defs {
		if d.Set && !slices.ContainsFunc(ts, func(t tags.Tag) bool { return t.Key == d.Key }) {
			out = append(out, cand{text: d.Key + ":", done: true})
		}
	}
	return out
}

// tagCands completes typed from the tags ts, in two steps (docs/design/bash-completion.md, "Tags"): before a colon,
// each key as key: (to go on typing) and the bare tags; after a key and its colon, that key's values. With keys,
// key: is a finished argument (it stands for every value of the key).
func tagCands(ts []tags.Tag, typed string, keys bool) []cand {
	var out []cand
	key, _, hasKey := strings.Cut(typed, ":")
	if hasKey && tags.ValidKey(strings.ToLower(key)) {
		k := strings.ToLower(key)
		if keys {
			out = append(out, cand{text: k + ":", done: true})
		}
		for _, t := range ts {
			if t.Key == k {
				out = append(out, cand{text: t.String(), done: true})
			}
		}
		return out
	}
	seen := map[string]bool{}
	for _, t := range ts {
		if t.Key == "" {
			out = append(out, cand{text: t.Value, done: true})
		} else if !seen[t.Key] {
			seen[t.Key] = true
			out = append(out, cand{text: t.Key + ":", done: keys})
		}
	}
	return out
}

// tagArgs completes an argument of filo tag or untag, by the command's own rule (splitFilesTags): the arguments on
// disk from the first are the files, the first that is not starts the tags. While every argument before is a file,
// this one can be a file on disk or a tag; after a tag, only a tag. untag offers only the tags the files named have.
func (c *completer) tagArgs(untag bool, pos []string) (string, []cand) {
	files := 0
	for files < len(pos) {
		if _, err := os.Lstat(c.expand(pos[files])); err != nil {
			break
		}
		files++
	}
	var cands []cand
	if files == len(pos) {
		cands = c.pathsOf(c.l.Current, diskFiles)
		if files == 0 {
			return wordsMode, cands // the files come first
		}
	}
	if !untag {
		return wordsMode, append(cands, c.tagCandsFor(c.l.Current, false)...)
	}
	return wordsMode, append(cands, tagCands(c.tagsOf(pos[:files]), c.l.Current, true)...)
}

// tagsOf are the tags the files at paths have, each once.
func (c *completer) tagsOf(paths []string) []tags.Tag {
	if c.store() == nil {
		return nil
	}
	var ids []int64
	for _, p := range paths {
		abs := c.expand(p) // its directory is resolved (locate), the file itself not: a symlink is its own file
		root, rel, ok := c.locate(filepath.Dir(abs))
		if !ok {
			continue
		}
		f, err := c.s.FileAt(c.ctx, root.ID, pathJoin(rel, filepath.Base(abs)))
		if err == nil {
			ids = append(ids, f.FileID)
		}
	}
	byFile, err := c.s.FileTags(c.ctx, ids)
	if err != nil {
		return nil
	}
	var out []tags.Tag
	for _, id := range ids {
		for _, t := range byFile[id] {
			if !slices.ContainsFunc(out, t.Same) {
				out = append(out, t)
			}
		}
	}
	return out
}

// pathJoin joins a '/'-separated directory in a root ("" for the root) and a name.
func pathJoin(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// snapshotCands are the snapshots filo snapshots restore can restore, by their time as listed, or by file name when
// two share a time. It reads the snapshot directory as filo snapshots does, never opening the register.
func (c *completer) snapshotCands() []cand {
	db, ok := c.dbArg()
	if !ok {
		return nil
	}
	files, err := store.ListSnapshots(c.ctx, db)
	if err != nil {
		return nil
	}
	times := map[string]int{}
	for _, f := range files {
		times[f.Time.Local().Format(snapshotTime)]++
	}
	var out []cand
	for _, f := range files {
		if !f.Restorable() {
			continue
		}
		t := f.Time.Local().Format(snapshotTime)
		if times[t] > 1 {
			t = f.Name
		}
		out = append(out, cand{text: t, done: true})
	}
	return out
}

// deviceCands are the names of the devices met in a journal, but this one's: filo journal trust, retire, restore.
func (c *completer) deviceCands() []cand {
	s := c.store()
	if s == nil {
		return nil
	}
	me, err := s.Device(c.ctx)
	if err != nil {
		return nil
	}
	devs, err := s.KnownDevices(c.ctx)
	if err != nil {
		return nil
	}
	names := map[string]int{}
	for _, d := range devs {
		if d.Dev != me.ID {
			names[d.Name]++
		}
	}
	var out []cand
	for _, d := range devs {
		if d.Dev != me.ID && names[d.Name] == 1 { // a name two devices share names neither: give the ID
			out = append(out, cand{text: d.Name, done: true})
		}
	}
	return out
}
