package opener

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeOpener writes a stand-in xdg-open into a new directory, recording its argument in the file it returns.
func fakeOpener(t *testing.T) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(dir, "opened")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > " + log + ".tmp && mv " + log + ".tmp " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, program), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, log
}

// TestAvailable: a file can be opened with a display and xdg-open on the PATH, found only in an absolute directory.
func TestAvailable(t *testing.T) {
	bin, _ := fakeOpener(t)
	empty := t.TempDir()
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"X display", map[string]string{"DISPLAY": ":0", "PATH": empty + ":" + bin}, true},
		{"Wayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "PATH": bin}, true},
		{"no display", map[string]string{"PATH": bin}, false},
		{"not on the PATH", map[string]string{"DISPLAY": ":0", "PATH": empty}, false},
		{"only in a relative directory", map[string]string{"DISPLAY": ":0", "PATH": "rel"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := New(func(k string) string { return tc.env[k] }).Available(); got != tc.want {
				t.Errorf("Available = %t, want %t", got, tc.want)
			}
		})
	}
}

// TestTarget: a file opens itself; an executable file, a directory, a link or a missing file opens its directory.
func TestTarget(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	doc, exe := write("a.pdf", 0o644), write("run.sh", 0o755)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(doc, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, want string }{
		{doc, doc}, {exe, dir}, {link, dir}, {filepath.Join(dir, "gone.pdf"), dir}, {dir, filepath.Dir(dir)},
	} {
		if got := Target(tc.path); got != tc.want {
			t.Errorf("Target(%s) = %s, want %s", tc.path, got, tc.want)
		}
	}
}

// TestOpen: xdg-open is started on the target and not waited on; with none on the PATH, Open fails.
func TestOpen(t *testing.T) {
	bin, log := fakeOpener(t)
	doc := filepath.Join(t.TempDir(), "a b.pdf")
	if err := os.WriteFile(doc, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := New(func(k string) string { return map[string]string{"PATH": bin}[k] }).Open(doc); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(log)
		if err == nil {
			if got := strings.TrimSpace(string(b)); got != doc {
				t.Errorf("opened %q, want %q", got, doc)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("xdg-open was not started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := New(func(string) string { return "" }).Open(doc); err == nil {
		t.Error("Open with no xdg-open: no error")
	}
}
