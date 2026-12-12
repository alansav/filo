// Package opener opens a file for the person to look at, at a question (docs/design/file-rules.md, "Editing"): with
// xdg-open, not waited on, and only where there is a display. An executable file opens its directory instead, so
// opening never runs it.
package opener

import (
	"os"
	"os/exec"
	"path/filepath"
)

// program is what opens a file.
const program = "xdg-open"

// Opener opens files, reading the environment through getenv.
type Opener struct{ getenv func(string) string }

// New returns an Opener that reads the environment (DISPLAY, WAYLAND_DISPLAY and PATH) through getenv.
func New(getenv func(string) string) Opener { return Opener{getenv: getenv} }

// Available reports whether a file can be opened: there is a display, and xdg-open is on the PATH.
func (o Opener) Available() bool {
	return (o.getenv("DISPLAY") != "" || o.getenv("WAYLAND_DISPLAY") != "") && o.find() != ""
}

// find returns xdg-open's path on the PATH, or "".
func (o Opener) find() string {
	for _, dir := range filepath.SplitList(o.getenv("PATH")) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue // never a program found relative to the working directory
		}
		p := filepath.Join(dir, program)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// Target is what opening path opens: the file, or its directory if it is executable or not a regular file.
func Target(path string) string {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 != 0 {
		return filepath.Dir(path)
	}
	return path
}

// Open starts xdg-open on Target(path), path being absolute, and does not wait for it; its output is discarded.
func (o Opener) Open(path string) error {
	p := o.find()
	if p == "" {
		return exec.ErrNotFound
	}
	cmd := exec.Command(p, Target(path))
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // not waited on: only reaped
	return nil
}
