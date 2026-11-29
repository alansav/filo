package cli

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alansav/filo/internal/store"
)

// TestCSVFromAnotherDevice: a CSV is read back only by the register that exported it (docs/design.md, Lifespan, "An
// export ID names its device"). Another register refuses it as a whole, naming the device when it met it in a
// journal, and so does this one for a CSV mixing devices or one whose rows name none; nothing is recorded or deleted.
func TestCSVFromAnotherDevice(t *testing.T) {
	ct := newCLITest(t)
	filo, contains := ct.filo, ct.contains
	ct.write("docs/a.txt", "a")
	ct.write("docs/b.txt", "b")
	ct.write("x/same.txt", "same")
	ct.write("y/same.txt", "same")
	filo(ExitOK, "", false, "roots", "add", ct.root)
	here := deviceOf(t, ct.db)

	other := filepath.Join(ct.work, "other.db")
	otherEnv := map[string]string{"FILO_DB": other}
	if r := run(t, ct.ctx, otherEnv, "report"); r.code != ExitOK {
		t.Fatalf("report on the other register: %d\n%s", r.code, r.stderr)
	}
	there := deviceOf(t, other)

	csv := filepath.Join(ct.work, "files.csv")
	filo(ExitOK, "", false, "export", "-o", csv)
	data := string(mustRead(t, csv))
	contains("CSV", data, ","+here+".1,")
	editCSV(t, csv, setRetention(map[string]string{"a.txt": "forever"}))
	edited := string(mustRead(t, csv))

	refused := func(what string, env map[string]string, want string, args ...string) {
		t.Helper()
		r := run(t, ct.ctx, env, args...)
		if r.code != ExitError || !strings.Contains(r.stderr, want) || r.stdout != "" {
			t.Errorf("%s: code %d, want %d with %q\nstdout: %s\nstderr: %s", what, r.code, ExitError, want,
				r.stdout, r.stderr)
		}
	}
	unknown := csv + " was exported on another device (" + here + "), not on this device: filo update it there"
	refused("update on another device", otherEnv, unknown, "update", csv)
	refused("a dry run on another device", otherEnv, unknown, "update", "--dry-run", "-y", csv)

	// A device met in a synced directory's journal is named.
	db, err := sql.Open("sqlite", other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO devices (dev, key, name) VALUES (?, 'x', 'laptop')`, here); err != nil {
		t.Fatal(err)
	}
	db.Close()
	refused("a known device", otherEnv, csv+" was exported on laptop ("+here+"), not on this device: filo update it there",
		"update", csv)
	// Told first, whatever else is wrong with the CSV: a broken quote here.
	if err := os.WriteFile(csv, []byte(edited+"9,"+here+".1,\"x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("a broken CSV from another device", otherEnv, "was exported on laptop ("+here+"), not on this device", "update", csv)

	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(csv, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Replace(edited, here+".", there+".", 1))
	refused("mixed devices", ct.env, csv+" mixes rows exported on different devices: export again", "update", csv)
	write(strings.ReplaceAll(edited, here+".1,", "1,"))
	refused("plain export numbers", ct.env, csv+" is not an export of this device: export again", "update", csv)
	write(strings.ReplaceAll(edited, here+".", there+"."))
	refused("this register, a CSV of the other's", ct.env, "was exported on another device ("+there+")",
		"update", csv)

	if items := retentions(t, ct.db); items["docs/a.txt"] != "" {
		t.Errorf("a.txt has retention %q after refused updates, want none", items["docs/a.txt"])
	}
	write(edited)
	contains("update on this device", filo(ExitOK, "", false, "update", csv).stdout, "1 file given a retention")

	// The duplicates CSV the same, with filo duplicates apply.
	dups := filepath.Join(ct.work, "dups.csv")
	filo(ExitOK, "", false, "duplicates", "export", "-o", dups)
	contains("duplicates CSV", string(mustRead(t, dups)), ","+here+".2,")
	editCSV(t, dups, setCells("action", map[string]string{"same.txt": "keep"}))
	refused("delete on another device", otherEnv,
		dups+" was exported on laptop ("+here+"), not on this device: filo duplicates apply it there", "duplicates", "apply", "-y", dups)
	refused("update of a duplicates CSV on another device", otherEnv,
		dups+" was exported on laptop ("+here+"), not on this device: filo duplicates apply it there", "update", dups)
	if err := os.WriteFile(dups, append(mustRead(t, dups), []byte("9,"+here+".2,\"x\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("a broken duplicates CSV from another device", otherEnv, "was exported on laptop ("+here+"), not on this device",
		"duplicates", "apply", "-y", dups)
	d := string(mustRead(t, dups))
	if err := os.WriteFile(dups, []byte(strings.ReplaceAll(d, here+".", there+".")), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("delete of the other's CSV", ct.env, "was exported on another device ("+there+")", "duplicates", "apply", "-y", dups)
	if !ct.exists("x/same.txt") || !ct.exists("y/same.txt") {
		t.Error("a copy was deleted by a refused CSV")
	}
}

// deviceOf is the device ID of the register at db.
func deviceOf(t *testing.T, db string) string {
	t.Helper()
	s, err := store.Open(t.Context(), store.Options{DBPath: db})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d, err := s.Device(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

// retentions is each present file's retention in the register at db, by path.
func retentions(t *testing.T, db string) map[string]string {
	t.Helper()
	s, err := store.Open(t.Context(), store.Options{DBPath: db})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, err := s.Files(t.Context(), today(), store.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, it := range items {
		out[it.Path] = it.Retention
	}
	return out
}
