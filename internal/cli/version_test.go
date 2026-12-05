package cli

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/version"
)

// setSchemaVersion writes v as the register's schema version, behind filo's back.
func setSchemaVersion(t *testing.T, dbPath, v string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE meta SET value = ? WHERE key = 'schema_version'`, v); err != nil {
		t.Fatal(err)
	}
}

// TestVersionSchema: filo version says what the next command would find in the register, and changes nothing:
// no register is created, an older one is not upgraded, and no snapshot is taken (docs/design/releases.md).
func TestVersionSchema(t *testing.T) {
	reads := strconv.Itoa(store.SchemaVersion)
	tests := []struct {
		name    string
		version string // the register's schema version; "" = no register
		wants   []string
	}{
		{"no register", "", []string{"no register yet; the next command creates it"}},
		{"current", reads, []string{"schema    " + reads + "   created "}},
		{"older with an upgrade", strconv.Itoa(store.SchemaVersion - 1), []string{"schema    " +
			strconv.Itoa(store.SchemaVersion-1) + "   [!] the next command will upgrade it to " + reads +
			" (a copy is kept first)"}},
		{"older with no upgrade", "0", []string{"schema    0   [!] this filo cannot open it (it reads " + reads +
			")"}},
		{"newer", strconv.Itoa(store.SchemaVersion + 1), []string{"[!] made by a newer filo (this one reads " +
			reads + "); upgrade filo"}},
		{"not a register", "x", []string{"schema    [!] not a filo register"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ct := newCLITest(t)
			if tc.version != "" {
				ct.filo(ExitOK, "", false, "roots")
				setSchemaVersion(t, ct.db, tc.version)
			}
			before := dirState(t, ct.work)
			out := ct.filo(ExitOK, "", false, "version").stdout
			ct.contains("filo version", out, append(tc.wants, "filo   dev\n", "database  "+ct.db+"\n")...)
			ct.lacks("filo version", out, "commit")
			if tc.version == reads { // the date the register records, which may be yesterday's by now
				p, err := store.Peek(context.Background(), ct.db)
				if err != nil {
					t.Fatal(err)
				}
				ct.contains("filo version", out, "created "+p.Created.Local().Format("2006-01-02")+"\n")
			}
			if after := dirState(t, ct.work); after != before {
				t.Errorf("filo version changed %s:\n%s\nto\n%s", ct.work, before, after)
			}
		})
	}
}

// dirState lists dir's entries with their sizes and modification times, so a test can see nothing changed in it.
func dirState(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(e.Name() + " " + strconv.FormatInt(fi.Size(), 10) + " " + fi.ModTime().String() + "\n")
	}
	return b.String()
}

// TestVersionBuild: the build's version and commit, and the commit's note when the tree was modified.
func TestVersionBuild(t *testing.T) {
	when := time.Date(2026, 12, 1, 22, 21, 0, 0, time.Local)
	tests := []struct {
		name  string
		info  version.Info
		wants []string
		lacks []string
	}{
		{"tagged", version.Info{Version: "v0.1.0", Revision: "821e34402b387ca1deb6681bcd97998cb16981b4", Time: when},
			[]string{"filo   v0.1.0\n", "commit    821e34402b38   2026-12-01 22:21\n"}, []string{"uncommitted"}},
		{"modified", version.Info{Version: "v0.0.0-20261201222100-821e34402b38+dirty", Revision: "821e3440",
			Modified: true}, []string{"filo   v0.0.0-20261201222100-821e34402b38+dirty\n",
			"commit    821e3440   [!] built with uncommitted changes\n"}, nil},
		{"go install", version.Info{Version: "v0.2.0"}, []string{"filo   v0.2.0\n"}, []string{"commit"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ct := newCLITest(t)
			old := buildVersion
			buildVersion = func() version.Info { return tc.info }
			t.Cleanup(func() { buildVersion = old })
			out := ct.filo(ExitOK, "", false, "version").stdout
			ct.contains("filo version", out, tc.wants...)
			ct.lacks("filo version", out, tc.lacks...)
		})
	}
}

// TestVersionFlag: filo --version prints the version line alone, takes no command, and reads no register.
func TestVersionFlag(t *testing.T) {
	ct := newCLITest(t)
	if out := ct.filo(ExitOK, "", false, "--version").stdout; out != "filo   dev\n" {
		t.Errorf("filo --version = %q, want the version line alone", out)
	}
	ct.filo(ExitUsage, "", false, "--version", "scan")
	if _, err := os.Stat(ct.db); !os.IsNotExist(err) {
		t.Errorf("filo --version made the register (%v)", err)
	}
}

// TestVersionArguments: filo version takes no arguments; --db names the register, before or after the command; a
// register it cannot read at all is an error after the version line.
func TestVersionArguments(t *testing.T) {
	ct := newCLITest(t)
	ct.filo(ExitUsage, "", false, "version", "x")
	other := filepath.Join(ct.work, "other.db")
	for _, args := range [][]string{{"version", "--db", other}, {"--db", other, "version"}} {
		ct.contains("filo "+strings.Join(args, " "), ct.filo(ExitOK, "", false, args...).stdout,
			"database  "+other+"\n")
	}
	shared := filepath.Join(ct.work, "shared")
	if err := os.Mkdir(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "filo.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := ct.filo(ExitError, "", false, "version", "--db", filepath.Join(shared, "filo.db"))
	ct.contains("stdout", r.stdout, "filo   dev\n")
	ct.contains("stderr", r.stderr, "can be written to by other users")
	r = ct.filo(ExitError, "", false, "version", "--db", "~/filo.db")
	ct.contains("stdout", r.stdout, "filo   dev\n")
	ct.contains("stderr", r.stderr, "~")
}

// TestVersionGolden: filo version of a tagged build (docs/design/releases.md).
func TestVersionGolden(t *testing.T) {
	ct := newCLITest(t)
	ct.env["HOME"] = ct.work // the register shows as ~/filo.db
	old := buildVersion
	buildVersion = func() version.Info {
		return version.Info{Version: "v0.1.0", Revision: "821e34402b387ca1deb6681bcd97998cb16981b4",
			Time: time.Date(2026, 12, 1, 22, 21, 0, 0, time.Local)}
	}
	t.Cleanup(func() { buildVersion = old })
	before := time.Now().Format(time.DateOnly) // the register is created today, or tomorrow if the test runs over midnight
	ct.filo(ExitOK, "", false, "roots")
	out := "$ filo version\n" + ct.filo(ExitOK, "", true, "version").stdout
	out = strings.NewReplacer(before, "<today>", time.Now().Format(time.DateOnly), "<today>").Replace(out)
	golden(t, "version.txt", ct.root, out)
}
