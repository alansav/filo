// Package cli is Filo's command line: argument parsing, dispatch and printing. cmd/filo only calls Run.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// env is one invocation's surroundings.
type env struct {
	out       *firstError // stdout, keeping its first write error
	stdin     io.Reader
	view      *view.Renderer // stdout: the terminal output components (docs/design/terminal-output.md)
	rawStderr io.Writer      // stderr: only through errorLine, and the progress line (scan.go)
	getenv    func(string) string
	cmd       string // the command run, for a usage error's pointer to its help
	// indexesDone: the command wrote or reported the tag index pages itself (filo indexes), so the end of the run
	// does not; indexFailed: an index was not brought up to date at the end of the run, which then exits 1.
	indexesDone, indexFailed bool
	written                  *share.Written // the tag index files other devices wrote, read once (othersFor)
	// syncedDirs are the joined synced directories, and imported what reading their journals found, when the
	// register was opened.
	syncedDirs []store.SyncedDir
	imported   share.Report
	// dryRun: --dry-run was given to a command that asks; every question it would ask is shown and answered no,
	// without a terminal (docs/design/commands.md, "Consistent flags").
	dryRun bool
}

// usageError is reported with exit code 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// Run executes one command line (without the program name) and returns the exit code.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	// Every command's output goes through out, which keeps the first write error: output that did not get through
	// (a full disk, a closed pipe) is not success.
	out := &firstError{w: stdout}
	e := &env{out: out, stdin: stdin, view: newView(stdout, out, getenv), rawStderr: stderr, getenv: getenv}
	err := e.run(ctx, args)
	if err == nil && out.err != nil {
		err = fmt.Errorf("write output: %w", out.err)
	}
	if err == nil && e.indexFailed {
		err = errReported // the line is written already (refreshIndexes)
	}
	var ue usageError
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case errors.As(err, &ue):
		see := "filo help"
		if _, ok := commandHelps[e.cmd]; ok {
			see += " " + e.cmd
		}
		e.errorLine(ue.msg + " (see " + see + ")")
		return ExitUsage
	case errors.Is(err, errReported):
		return ExitError
	default:
		e.errorLine(errText(err))
		return ExitError
	}
}

// errorLine writes text to stderr as one line, plain (docs/design/terminal-output.md, Help and errors): "filo:
// <text>", escaped with view.Escape (a newline in it too, since a file name can hold one) and written in one write.
// Filo's own errors of several parts are split by the caller, part by part (closeStore). It and the progress line
// are the only writers to stderr (TestOutputGoesThroughTheRenderer).
func (e *env) errorLine(text string) {
	io.WriteString(e.rawStderr, "filo: "+view.Escape(text)+"\n")
}

// newView makes the Renderer, writing to out (stdout through firstError), and judging from stdout itself: rich and as wide as the terminal when stdout is one (colour unless NO_COLOR
// is set or TERM is dumb), plain otherwise. A character device that is not a terminal is plain too: reading the
// window size tells them apart. Where it cannot be read (Windows), a terminal stays one, without colour.
func newView(stdout, out io.Writer, getenv func(string) string) *view.Renderer {
	o := view.Options{Out: out, Terminal: isTerminal(stdout), Home: getenv("HOME")}
	color := true
	if f, ok := stdout.(*os.File); ok && o.Terminal {
		if view.CanCheck {
			o.Width, o.Terminal = view.Size(f)
		} else {
			color = false // a terminal, but an older console would show colour codes as text
		}
	}
	o.Color = color && o.Terminal && getenv("NO_COLOR") == "" && getenv("TERM") != "dumb"
	return view.New(o)
}

// outputErr is stdout's first write error: a command checks it before
// acting on what it showed (a question, a deletion).
func (e *env) outputErr() error {
	if e.out.err != nil {
		return fmt.Errorf("write output: %w", e.out.err)
	}
	return e.view.Err()
}

// firstError passes writes to w until one fails, keeps that error, and writes nothing after it.
type firstError struct {
	w   io.Writer
	err error
}

func (f *firstError) Write(p []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	n, err := f.w.Write(p)
	if err != nil {
		f.err = err
	}
	return n, err
}

// errReported means the details were already printed.
var errReported = errors.New("reported")

func (e *env) run(ctx context.Context, args []string) error {
	global := e.flags("filo")
	db := global.String("db", "", "")
	showVersion := global.Bool("version", false, "")
	pos, err := parseLeading(global, args)
	if errors.Is(err, flag.ErrHelp) {
		showOverview(e.view)
		return err
	}
	if err != nil {
		return err
	}
	if *showVersion {
		if len(pos) > 0 {
			return usageError{"--version takes no command"}
		}
		e.versionLine(buildVersion())
		return nil
	}
	if len(pos) == 0 {
		showOverview(e.view)
		return nil
	}
	cmd, rest := pos[0], pos[1:]
	e.cmd = cmd
	switch cmd {
	case "help", "-h", "--help":
		if len(rest) > 0 {
			if h, ok := commandHelps[rest[0]]; ok {
				showCommandHelp(e.view, h)
				return nil
			}
			return usageError{fmt.Sprintf("no help for %q", rest[0])}
		}
		showOverview(e.view)
		return nil
	case "roots":
		return e.roots(ctx, *db, rest)
	case "scan":
		return e.scan(ctx, *db, rest)
	case "report":
		return e.report(ctx, *db, rest)
	case "snapshots":
		return e.snapshots(ctx, *db, rest)
	case "export":
		return e.export(ctx, *db, "", rest)
	case "update":
		return e.update(ctx, *db, rest)
	case "dispose":
		return e.dispose(ctx, *db, rest)
	case "duplicates":
		return e.duplicates(ctx, *db, rest)
	case "retention":
		return e.retention(ctx, *db, rest)
	case "triggers":
		return e.triggers(ctx, *db, rest)
	case "rules":
		return e.rules(ctx, *db, rest)
	case "info":
		return e.info(ctx, *db, rest)
	case "file":
		switch sub, rest := fileSub(rest); sub {
		case "set":
			return e.fileSet(ctx, *db, rest)
		case "get":
			return e.fileGet(ctx, *db, rest)
		default:
			if slices.Contains(rest, "-h") || slices.Contains(rest, "--help") {
				showCommandHelp(e.view, commandHelps["file"])
				return flag.ErrHelp
			}
			if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
				return usageError{fmt.Sprintf("unknown file command %q", rest[0])}
			}
			return usageError{"file needs set or get"}
		}
	case "find":
		return e.find(ctx, *db, rest)
	case "tag":
		return e.tag(ctx, *db, rest)
	case "untag":
		return e.untag(ctx, *db, rest)
	case "tags":
		return e.tags(ctx, *db, rest)
	case "indexes":
		return e.indexes(ctx, *db, rest)
	case "device":
		return e.device(ctx, *db, rest)
	case "journal":
		return e.journal(ctx, *db, rest)
	case "completion":
		return e.completion(rest)
	case "version":
		return e.version(ctx, *db, rest)
	case "__complete": // run by the completion script on Tab; not in the help
		return e.completeCmd(ctx, rest)
	default:
		return usageError{fmt.Sprintf("unknown command %q", cmd)}
	}
}

// flagSetMade, if set by a test, is told of every flag set a command makes, once its flags are defined (when it is
// parsed): TestHelpListsTheRealFlags compares them with the help.
var flagSetMade func(*flag.FlagSet)

// flags makes a FlagSet that reports problems as usage errors instead of printing.
func (e *env) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// fileSub finds filo file's subcommand, set or get, among args, and returns it with the other arguments; "" when
// neither is given. It looks for the words themselves, not for the first positional argument: a field of file get
// (--retention) takes no value, a flag of file set (--retention 7y) does, so a flag before the subcommand cannot be
// told apart otherwise.
func fileSub(args []string) (string, []string) {
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == "set" || a == "get" {
			return a, append(slices.Clone(args[:i]), args[i+1:]...)
		}
	}
	return "", args
}

// yesFlag is -y and its long form --yes: go ahead without asking (docs/design/commands.md: every
// short flag has a long form).
func yesFlag(fs *flag.FlagSet) *bool {
	yes := new(bool)
	fs.BoolVar(yes, "y", false, "")
	fs.BoolVar(yes, "yes", false, "")
	return yes
}

// dryRunFlag is --dry-run for a command that asks: once the flags are parsed, set e.dryRun from it.
func dryRunFlag(fs *flag.FlagSet) *bool { return fs.Bool("dry-run", false, "") }

// outputFlag is -o FILE and its long form --output FILE.
func outputFlag(fs *flag.FlagSet) *string {
	out := new(string)
	fs.StringVar(out, "o", "", "")
	fs.StringVar(out, "output", "", "")
	return out
}

// parseLeading parses flags that come before the command, leaving the command and everything after it.
func parseLeading(fs *flag.FlagSet, args []string) ([]string, error) {
	if flagSetMade != nil {
		flagSetMade(fs)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, usageError{errText(err)}
	}
	return fs.Args(), nil
}

// parseInterspersed parses flags anywhere among the positional arguments, so `filo scan PATH --include-hidden`
// works. Everything after "--" is positional.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	if flagSetMade != nil {
		flagSetMade(fs)
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usageError{errText(err)}
		}
		rest := fs.Args()
		// fs.Parse stops at the first non-flag, or consumes "--" and stops after it.
		if consumed := len(args) - len(rest); consumed > 0 && args[consumed-1] == "--" {
			return append(pos, rest...), nil
		}
		if len(rest) == 0 {
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// dbFlag adds --db to a command's flags, defaulting to the value given before the command.
func dbFlag(fs *flag.FlagSet, before string) *string {
	return fs.String("db", before, "")
}

// dbPath is the database the command names: --db, then $FILO_DB ("" for the default).
func (e *env) dbPath(db string) (string, error) {
	what := "--db"
	if db == "" {
		db, what = e.getenv("FILO_DB"), "FILO_DB"
	}
	if err := checkTilde(what, db); err != nil {
		return "", err
	}
	return db, nil
}

func (e *env) open(ctx context.Context, db string) (*store.Store, error) {
	db, err := e.dbPath(db)
	if err != nil {
		return nil, err
	}
	s, err := store.Open(ctx, store.Options{DBPath: db})
	if err != nil {
		return nil, err
	}
	// What the schema upgrade this run made dropped or changed, said once (docs/design/duplicates.md, Register).
	for _, note := range s.UpgradeNotes() {
		e.errorLine("warning: " + says(note))
	}
	// Every run reads the synced directories' journals before it changes anything, so what it decides is decided on
	// what the other devices decided (docs/design/sharing.md, Timing). What it finds is
	// reported by filo journal, filo report and the scans; a failure here never stops the command.
	if e.cmd != "device" {
		rep, err := e.importAll(ctx, s)
		if err != nil {
			e.errorLine("warning: reading the synced directories' journals: " + errText(err))
		} else if err := e.warnNotSeen(ctx, s, rep); err != nil {
			e.errorLine("warning: " + errText(err))
		} else if rep, err = e.takeOwnRestored(ctx, s, rep); err != nil {
			e.errorLine("warning: " + errText(err))
		} else if rep, err = e.askAhead(ctx, s, rep); err != nil {
			e.errorLine("warning: " + errText(err))
		}
		e.imported = rep
		for _, dr := range rep.Dirs {
			e.syncedDirs = append(e.syncedDirs, dr.Dir)
		}
	}
	return s, nil
}

// closeStore closes the register, first bringing the tag indexes up to date if the run changed it (before the
// snapshot, which then holds what was written). The run's work is already written, so a problem with the snapshot is
// a warning, one line on stderr; an index not brought up to date makes the run exit 1.
func (e *env) closeStore(s *store.Store) {
	if e.cmd != "device" {
		// The decisions this run made, and any an earlier run could not write, go to the journals of the synced
		// directories holding their files (a run that decided nothing finds nothing to write, and writes nothing).
		problems, err := share.Publish(context.Background(), s, now())
		if err != nil {
			problems = append(problems, next.Because("", err))
		}
		for _, p := range problems {
			e.errorLine("warning: sharing this run's decisions: " + says(p))
		}
	}
	e.refreshIndexes(context.Background(), s) // the run's change is committed: its pages follow, even after Ctrl-C
	if e.cmd != "device" {
		// What this device wrote of its synced tag indexes, for the other devices to replace (written whole, only
		// when it changed: also on the first run after an upgrade).
		problems, err := share.PublishWritten(context.Background(), s, now())
		if err != nil {
			problems = append(problems, next.Because("", err))
		}
		for _, p := range problems {
			e.errorLine("warning: " + says(p))
		}
	}
	if err := s.Close(); err != nil {
		for _, p := range joinedParts(err) {
			e.errorLine("warning: " + errText(p))
		}
	}
}

// joinedParts splits an error made by errors.Join, at any depth, into its parts: a warning line each.
func joinedParts(err error) []error {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return []error{err}
	}
	var out []error
	for _, p := range joined.Unwrap() {
		out = append(out, joinedParts(p)...)
	}
	return out
}

// parse runs parseInterspersed and prints the command's usage for -h.
func (e *env) parse(fs *flag.FlagSet, cmd string, args []string) ([]string, error) {
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		showCommandHelp(e.view, commandHelps[cmd])
	}
	return pos, err
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

func (e *env) report(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("report")
	db := dbFlag(fs, dbBefore)
	top := fs.Int("top", 10, "")
	pos, err := e.parse(fs, "report", args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usageError{"report takes no arguments"}
	}
	if *top < 1 {
		return usageError{"--top must be at least 1"}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	r, err := report.Build(ctx, s, *top, today())
	if err != nil {
		return err
	}
	renderReport(e.view, r)
	if err := e.inboxLines(ctx, s, 0, "", applyHint); err != nil {
		return err
	}
	return e.syncedReport(ctx, s)
}

// terminal is implemented by writers that know whether they are a terminal (tests use it).
type terminal interface{ IsTerminal() bool }

func isTerminal(w any) bool {
	if t, ok := w.(terminal); ok {
		return t.IsTerminal()
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// realTerminal reports whether f is a terminal, and, where the window size can be read, one whose size can (a
// character device such as /dev/null is not). Where it cannot be read (Windows), a terminal is trusted. A question is
// asked only on one, and the progress line drawn only on one.
func realTerminal(f any) bool {
	if !isTerminal(f) {
		return false
	}
	if file, ok := f.(*os.File); ok && view.CanCheck {
		_, terminal := view.Size(file)
		return terminal
	}
	return true
}

func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// joinAnd joins items as "a", "a and b", or "a, b and c".
func joinAnd(items []string) string {
	if len(items) <= 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
