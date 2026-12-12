package opener

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeProgram writes a stand-in program into dir, recording its arguments, one per line, in dir/NAME.log; out is
// what it prints.
func fakeProgram(t *testing.T, dir, name, out string) {
	t.Helper()
	log := filepath.Join(dir, name+".log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + log + ".tmp && mv " + log + ".tmp " + log + "\nprintf '%s' '" +
		out + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// fakeOpener writes a stand-in xdg-open into a new directory, recording its arguments in the file it returns.
func fakeOpener(t *testing.T) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	fakeProgram(t, dir, program, "")
	return dir, filepath.Join(dir, program+".log")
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

// TestWayOf: a file opens itself; a script or launcher, by its extension or as an executable text file, opens as
// text; a program, by its extension or as an executable that is not text, and a directory, a link or a missing
// file open their directory.
func TestWayOf(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(write("a.pdf", "", 0o644), link); err != nil {
		t.Fatal(err)
	}
	// A text file whose read start cuts a character (é, two bytes) in two is still text.
	cut := strings.Repeat("a", sniff-1) + "é"
	for _, tc := range []struct {
		name string
		path string
		want Way
	}{
		{"a document", filepath.Join(dir, "a.pdf"), AsIs},
		{"a script, not executable", write("run.sh", "echo hi\n", 0o644), AsText},
		{"a script, executable", write("go.SH", "echo hi\n", 0o755), AsText},
		{"a launcher", write("invoice.desktop", "[Desktop Entry]\n", 0o644), AsText},
		{"a Windows program", write("setup.EXE", "MZ\x00", 0o644), InDirectory},
		{"a jar", write("app.jar", "PK", 0o644), InDirectory},
		{"an executable text file", write("tool", "#!/bin/sh\n", 0o755), AsText},
		{"an executable binary", write("bin", "\x7fELF\x00\x01", 0o755), InDirectory},
		{"an executable that is not UTF-8", write("latin1", "caf\xe9", 0o755), InDirectory},
		{"an executable cut in a character", write("long", cut, 0o755), AsText},
		{"an executable PDF", write("odd.pdf", "%PDF\x00", 0o755), InDirectory},
		{"a link", link, InDirectory},
		{"a missing file", filepath.Join(dir, "gone.pdf"), InDirectory},
		{"a directory", dir, InDirectory},
	} {
		if got := WayOf(tc.path); got != tc.want {
			t.Errorf("%s: WayOf = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// waitFor returns the lines of the log a fake program writes, waiting for it; "" if it was not started in time.
func waitFor(log string) string {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(log); err == nil {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(10 * time.Millisecond)
	}
	return ""
}

// TestOpen: xdg-open is started on a file and not waited on; a script starts the text editor xdg-mime names, found
// in the data directories, with gio launch; with no editor, or no gio, it opens its directory; a program opens its
// directory; with no xdg-open on the PATH, Open fails.
func TestOpen(t *testing.T) {
	files := t.TempDir()
	doc, script, exe := filepath.Join(files, "a b.pdf"), filepath.Join(files, "run.sh"), filepath.Join(files, "a.exe")
	for _, p := range []string{doc, script, exe} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data := t.TempDir()
	editor := filepath.Join(data, "applications", "org.example.Editor.desktop")
	if err := os.MkdirAll(filepath.Dir(editor), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(editor, []byte("[Desktop Entry]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		path     string
		gio      bool
		mime     string // what xdg-mime says opens text; none if "-"
		program  string // the program started
		wantArgs []string
	}{
		{"a document", doc, true, "org.example.Editor.desktop", program, []string{doc}},
		{"a script", script, true, "org.example.Editor.desktop", gio, []string{"launch", editor, script}},
		{"a script, no gio", script, false, "org.example.Editor.desktop", program, []string{files}},
		{"a script, no editor set", script, true, "", program, []string{files}},
		{"a script, no xdg-mime", script, true, "-", program, []string{files}},
		{"a script, an editor not found", script, true, "org.example.Gone.desktop", program, []string{files}},
		{"a script, a path for an editor", script, true, "../applications/org.example.Editor.desktop", program,
			[]string{files}},
		{"a program", exe, true, "org.example.Editor.desktop", program, []string{files}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, _ := fakeOpener(t)
			if tc.gio {
				fakeProgram(t, bin, gio, "")
			}
			if tc.mime != "-" {
				fakeProgram(t, bin, xdgMime, tc.mime+"\n")
			}
			env := map[string]string{"PATH": bin, "XDG_DATA_HOME": data, "XDG_DATA_DIRS": "/nonexistent"}
			if err := New(func(k string) string { return env[k] }).Open(tc.path); err != nil {
				t.Fatal(err)
			}
			if got, want := waitFor(filepath.Join(bin, tc.program+".log")), strings.Join(tc.wantArgs, "\n"); got != want {
				t.Errorf("%s started with %q, want %q", tc.program, got, want)
			}
		})
	}
	if err := New(func(string) string { return "" }).Open(doc); err == nil {
		t.Error("Open with no xdg-open: no error")
	}
}
