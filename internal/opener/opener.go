// Package opener opens a file for the person to look at, at a question (docs/design/file-rules.md, "Editing"): with
// xdg-open, not waited on, and only where there is a display. A file that could run is never handed to xdg-open, since
// its type may be set to run it: one that is text opens in the desktop's text editor (or its directory where there is
// none), one that is binary opens its directory.
package opener

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The programs a file is opened with: xdg-open for a file or a directory, xdg-mime to find the text editor, and gio
// to start it.
const (
	program = "xdg-open"
	xdgMime = "xdg-mime"
	gio     = "gio"
)

// Opener opens files, reading the environment through getenv.
type Opener struct{ getenv func(string) string }

// New returns an Opener that reads the environment (DISPLAY, WAYLAND_DISPLAY, PATH, HOME, XDG_DATA_HOME and
// XDG_DATA_DIRS) through getenv.
func New(getenv func(string) string) Opener { return Opener{getenv: getenv} }

// Available reports whether a file can be opened: there is a display, and xdg-open is on the PATH.
func (o Opener) Available() bool {
	return (o.getenv("DISPLAY") != "" || o.getenv("WAYLAND_DISPLAY") != "") && o.find(program) != ""
}

// find returns a program's path on the PATH, or "".
func (o Opener) find(name string) string {
	for _, dir := range filepath.SplitList(o.getenv("PATH")) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue // never a program found relative to the working directory
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// Way is how a file is opened.
type Way int

const (
	AsIs        Way = iota // the file itself, with xdg-open
	AsText                 // the file, in the text editor: it could run, and is text
	InDirectory            // its directory, with xdg-open: it could run and is not text, or is not a regular file
)

// textExts are the extensions of the scripts and launchers that are text; binaryExts, of the programs that are not.
// Each could run when opened, whether it is executable or not.
var (
	textExts = []string{".sh", ".bash", ".zsh", ".ksh", ".csh", ".fish", ".command", ".py", ".pl", ".rb", ".php",
		".lua", ".tcl", ".js", ".mjs", ".ps1", ".vbs", ".bat", ".cmd", ".desktop"}
	binaryExts = []string{".exe", ".msi", ".com", ".scr", ".lnk", ".jar", ".appimage", ".run"}
)

// WayOf is how path is opened: by its extension (case folded) if it names a script, a launcher or a program; else an
// executable file by its start (text if it has no NUL and is UTF-8 there); else the file itself. A link, a
// directory or a file that cannot be read opens its directory.
func WayOf(path string) Way {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return InDirectory
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case slices.Contains(textExts, ext):
		return AsText
	case slices.Contains(binaryExts, ext):
		return InDirectory
	case fi.Mode().Perm()&0o111 == 0:
		return AsIs
	}
	if isText(path) {
		return AsText
	}
	return InDirectory
}

// sniff is how much of a file's start isText reads.
const sniff = 512

// isText reports whether the start of the file at path is text: no NUL, and UTF-8 (a character cut off at the end
// of what is read is allowed). One that cannot be read is not.
func isText(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, sniff))
	if err != nil || bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	if len(b) == sniff {
		for i := 1; i < utf8.UTFMax && !utf8.Valid(b); i++ {
			b = b[:len(b)-1] // a character cut off where the reading stopped
		}
	}
	return utf8.Valid(b)
}

// Open opens path (absolute) as WayOf says, and does not wait for what it starts; its output is discarded. A file
// to open as text opens its directory where there is no text editor (no application set for text/plain, or no gio
// on the PATH).
func (o Opener) Open(path string) error {
	p := o.find(program)
	if p == "" {
		return exec.ErrNotFound
	}
	switch WayOf(path) {
	case AsIs:
		return start(p, path)
	case AsText:
		if g, editor := o.find(gio), o.textEditor(); g != "" && editor != "" {
			return start(g, "launch", editor, path)
		}
	}
	return start(p, filepath.Dir(path))
}

// start starts a program and does not wait for it.
func start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // not waited on: only reaped
	return nil
}

// askFor is how long xdg-mime is given to say which application opens text.
const askFor = 2 * time.Second

// textEditor returns the path of the desktop file of the application set to open text/plain, as xdg-mime names it
// and the XDG data directories hold it; "" if there is none.
func (o Opener) textEditor() string {
	m := o.find(xdgMime)
	if m == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), askFor)
	defer cancel()
	out, err := exec.CommandContext(ctx, m, "query", "default", "text/plain").Output()
	if err != nil {
		return ""
	}
	id := strings.TrimSpace(string(out))
	if !strings.HasSuffix(id, ".desktop") || strings.ContainsAny(id, "/\\\n\x00") || strings.HasPrefix(id, ".") {
		return ""
	}
	for _, dir := range o.dataDirs() {
		p := filepath.Join(dir, "applications", id)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// dataDirs are the XDG data directories, the person's own first: XDG_DATA_HOME (or ~/.local/share), then
// XDG_DATA_DIRS (or /usr/local/share and /usr/share); only absolute ones.
func (o Opener) dataDirs() []string {
	home := o.getenv("XDG_DATA_HOME")
	if home == "" && o.getenv("HOME") != "" {
		home = filepath.Join(o.getenv("HOME"), ".local", "share")
	}
	others := o.getenv("XDG_DATA_DIRS")
	if others == "" {
		others = "/usr/local/share:/usr/share"
	}
	var out []string
	for _, d := range append([]string{home}, filepath.SplitList(others)...) {
		if d != "" && filepath.IsAbs(d) {
			out = append(out, d)
		}
	}
	return out
}
