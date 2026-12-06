package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/tags"
	"github.com/alansav/filo/internal/walk"
)

// TestAddIgnore: adding an entry forgets the registered files it newly covers with everything about them, the rules
// and excluded directories under it, the marks found there and the synced directories there, and keeps everything
// else; the preview counts exactly that and writes nothing (docs/design/roots.md, "The ignore list").
func TestAddIgnore(t *testing.T) {
	e := newReviewEnv(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	e.apply(Changes{New: []NewFile{f("Projects/old-vm/a.img", "ha"), f("Projects/old-vm/sub/b.img", "hb"),
		f("Projects/old-vm/c.txt", "hc"), f("Projects/old-vm2/d.txt", "hd"), f("Projects/keep.txt", "hk"),
		f("old-vm/top.txt", "ht")}})
	k := e.known()
	a, b, c := k["Projects/old-vm/a.img"].FileID, k["Projects/old-vm/sub/b.img"].FileID, k["Projects/old-vm/c.txt"].FileID
	keep := k["Projects/keep.txt"].FileID
	if _, err := e.s.TagFiles(e.ctx, []int64{a, b, keep}, []tags.Tag{{Key: "type", Value: "vm"}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.TagFiles(e.ctx, []int64{a}, []tags.Tag{{Value: "car"}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetFiles(e.ctx, []int64{a}, SetValues{FileDate: "2024-01-31", SetFileDate: true,
		Retention: "7y", SetRetention: true, Covers: covers.Cover{From: "2024-01-01", To: "2024-01-31"},
		SetCovers: true}, now, "2026-11-30", SetOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"Projects/old-vm/sub", "Projects"} {
		if _, _, _, err := e.s.AddRule(e.ctx, e.root.ID, dir, "*.img", "bills", "2026-11-30", now); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"Projects/old-vm/sub", "Projects/old-vm2"} {
		if _, err := e.s.Exclude(e.ctx, e.root.ID, dir, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO duplicate_records (file_id, hash, set_id, added_utc) VALUES (` + itoa(c) + `, 'hc', 1, 'x'),
			(` + itoa(keep) + `, 'hc', 1, 'x')`,
		`INSERT INTO synced_dirs (id, sync_id, root_id, dir, state, added_utc) VALUES
			(1, 's1', ` + itoa(e.root.ID) + `, 'Projects/old-vm/shared', 'joined', 'x'),
			(2, 's2', ` + itoa(e.root.ID) + `, 'Projects/shared', 'joined', 'x')`,
		`INSERT INTO found_marks (root_id, dir, found_utc) VALUES (` + itoa(e.root.ID) + `, 'Projects/old-vm/m', 'x'),
			(` + itoa(e.root.ID) + `, 'Projects/m', 'x')`,
	} {
		if _, err := e.s.exec(e.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	count := func(q string) int {
		t.Helper()
		var n int
		if err := e.s.db.QueryRowContext(e.ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	p, err := e.s.PreviewIgnore(e.ctx, e.root.ID, "Projects/old-vm")
	if err != nil {
		t.Fatal(err)
	}
	if p.Files != 3 || p.Retentions != 1 || p.FileDates != 1 || p.Covers != 1 || p.Tagged != 2 || p.Rules != 1 ||
		p.Duplicates != 2 || len(p.Synced) != 1 || p.Synced[0].ID != 1 || len(p.Indexes) != 0 || !p.WorkLost() || p.Already {
		t.Errorf("preview = %+v, want 3 files, 1 retention, 1 file date, 1 cover, 2 tagged, 1 rule, 2 duplicates decisions "+
			"(a record, an excluded directory), synced s1", p)
	}
	if len(p.Tags) != 2 || p.Tags[0].Tag.Key != "type" || p.Tags[0].Files != 2 || p.Tags[1].Tag.Value != "car" ||
		p.Tags[1].Files != 1 {
		t.Errorf("tags = %+v, want type=vm 2, car 1 (the most files first)", p.Tags)
	}
	if got := count(`SELECT count(*) FROM files`); got != 6 {
		t.Errorf("files after the preview: %d, want 6 (nothing written)", got)
	}

	// Shown less work than it would now forget (changed since, by another run): refused, nothing written.
	if _, err := e.s.AddIgnore(e.ctx, e.root.ID, "Projects/old-vm", IgnoreRemoval{Files: p.Files}); !errors.Is(err,
		ErrIgnoreChanged) {
		t.Errorf("AddIgnore shown no work = %v, want ErrIgnoreChanged", err)
	}
	if got := count(`SELECT count(*) FROM files`); got != 6 {
		t.Errorf("files after the refused ignore: %d, want 6 (nothing written)", got)
	}

	res, err := addIgnore(e, "Projects/old-vm")
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != p.Files || res.Rules != p.Rules || res.Tagged != p.Tagged {
		t.Errorf("AddIgnore = %+v, want what the preview counted", res)
	}
	if want := []string{"Projects/old-vm"}; len(res.Root.Ignore) != 1 || res.Root.Ignore[0] != want[0] {
		t.Errorf("ignore list = %q, want %q", res.Root.Ignore, want)
	}
	for _, ch := range []struct {
		what string
		q    string
		want int
	}{
		{"files left", `SELECT count(*) FROM files`, 3},
		{"paths of the files forgotten", `SELECT count(*) FROM paths WHERE file_id IN (` + itoa(a) + `, ` + itoa(b) +
			`, ` + itoa(c) + `)`, 0},
		{"tags left (keep.txt's)", `SELECT count(*) FROM tags`, 1},
		{"rules left (Projects)", `SELECT count(*) FROM rules WHERE dir = 'Projects'`, 1},
		{"rules left", `SELECT count(*) FROM rules`, 1},
		{"excluded left (old-vm2)", `SELECT count(*) FROM excluded_dirs WHERE path = 'Projects/old-vm2'`, 1},
		{"duplicate records left", `SELECT count(*) FROM duplicate_records`, 1},
		{"synced left (s2)", `SELECT count(*) FROM synced_dirs WHERE id = 2`, 1},
		{"synced left", `SELECT count(*) FROM synced_dirs`, 1},
		{"marks left", `SELECT count(*) FROM found_marks WHERE dir = 'Projects/m'`, 1},
		{"marks", `SELECT count(*) FROM found_marks`, 1},
		{"events of the files forgotten", `SELECT count(*) FROM events WHERE file_id = ` + itoa(a), 0},
		{"dangling keys", `SELECT count(*) FROM pragma_foreign_key_check`, 0},
		{"temporary tables left", `SELECT count(*) FROM sqlite_temp_master`, 0},
	} {
		if got := count(ch.q); got != ch.want {
			t.Errorf("%s: %d, want %d", ch.what, got, ch.want)
		}
	}
	roots, err := e.s.Roots(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots[0].Ignore) != 1 || roots[0].Ignore[0] != "Projects/old-vm" {
		t.Errorf("stored ignore list = %q", roots[0].Ignore)
	}
}

// TestAddIgnoreCounts: only what an entry newly covers counts; an entry already in the list writes nothing; a file
// with no work on it asks nothing; an entry covering a tag index's directory is refused, and an invalid one too.
func TestAddIgnoreCounts(t *testing.T) {
	e := newReviewEnv(t)
	e.apply(Changes{New: []NewFile{f("Projects/old-vm/a", "ha"), f("Projects/old-vm/sub/b", "hb"),
		f("Projects/x/bin/c", "hc"), f("ix/d", "hd"), f("ix/below/e", "he")}})
	if _, err := e.s.AddTagIndex(e.ctx, e.root.ID, "ix", "tags", time.Now()); err != nil {
		t.Fatal(err)
	}
	add := func(entry string) IgnoreRemoval {
		t.Helper()
		res, err := addIgnore(e, entry)
		if err != nil {
			t.Fatalf("AddIgnore(%q): %v", entry, err)
		}
		return res
	}
	if res := add("Projects/old-vm/sub"); res.Files != 1 || res.WorkLost() {
		t.Errorf("sub: %+v, want 1 file, no work lost", res)
	}
	if res := add("Projects/old-vm"); res.Files != 1 {
		t.Errorf("old-vm after sub: %d files, want 1 (sub's were forgotten already)", res.Files)
	}
	if res := add("bin"); res.Files != 1 {
		t.Errorf("bin: %d files, want 1", res.Files)
	}
	if res := add("Projects/x/bin"); res.Files != 0 || res.Already {
		t.Errorf("Projects/x/bin after bin: %+v, want added, 0 files", res)
	}
	if res := add("bin"); !res.Already || res.Files != 0 {
		t.Errorf("bin again: %+v, want Already", res)
	}
	if res := add("ix/below"); res.Files != 1 {
		t.Errorf("below the index: %d files, want 1 (allowed)", res.Files)
	}
	for _, entry := range []string{"ix", "i?", "ix/"} {
		p, err := e.s.PreviewIgnore(e.ctx, e.root.ID, entry)
		if err != nil || len(p.Indexes) != 1 {
			t.Errorf("preview %q: %+v, %v: want the index named", entry, p, err)
		}
		if _, err := addIgnore(e, entry); !errors.Is(err, ErrIgnoreCoversIndex) {
			t.Errorf("AddIgnore(%q) = %v, want ErrIgnoreCoversIndex", entry, err)
		}
	}
	if _, err := addIgnore(e, "/abs"); err == nil {
		t.Error("AddIgnore(/abs): want refused")
	}
	roots, err := e.s.Roots(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Projects/old-vm/sub", "Projects/old-vm", "bin", "Projects/x/bin", "ix/below"}
	if !(Settings{Ignore: roots[0].Ignore}).Equal(Settings{Ignore: want}) {
		t.Errorf("ignore list = %q, want %q", roots[0].Ignore, want)
	}
	var files int
	if err := e.s.db.QueryRow(`SELECT count(*) FROM files`).Scan(&files); err != nil || files != 1 {
		t.Errorf("files left: %d, %v: want only ix/d", files, err)
	}
}

// TestRemoveIgnore: an entry comes off the list character for character; one not in it writes nothing.
func TestRemoveIgnore(t *testing.T) {
	e := newReviewEnv(t)
	for _, entry := range []string{"bin", "Projects/old-vm", "*.bak"} {
		if _, err := addIgnore(e, entry); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		entry string
		found bool
		want  []string
	}{
		{"Projects/old-vm/", false, []string{"bin", "Projects/old-vm", "*.bak"}},
		{"Projects/old-vm", true, []string{"bin", "*.bak"}},
		{"bin", true, []string{"*.bak"}},
		{"*.bak", true, nil},
		{"*.bak", false, nil},
	}
	for _, tt := range tests {
		r, found, err := e.s.RemoveIgnore(e.ctx, e.root.ID, tt.entry)
		if err != nil {
			t.Fatal(err)
		}
		roots, err := e.s.Roots(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if found != tt.found || !(Settings{Ignore: r.Ignore}).Equal(Settings{Ignore: tt.want}) ||
			!(Settings{Ignore: roots[0].Ignore}).Equal(Settings{Ignore: tt.want}) {
			t.Errorf("RemoveIgnore(%q) = %q, %v (stored %q), want %q, %v", tt.entry, r.Ignore, found,
				roots[0].Ignore, tt.want, tt.found)
		}
	}
	if _, _, err := e.s.RemoveIgnore(e.ctx, 999, "bin"); !errors.Is(err, ErrNoRoot) {
		t.Errorf("RemoveIgnore of no root = %v, want ErrNoRoot", err)
	}
}

// TestUnderPrefix: an absorbed root's path entry gets its directory in front, with the directory's wildcard
// characters escaped so it matches only itself.
func TestUnderPrefix(t *testing.T) {
	tests := []struct{ prefix, entry, want string }{
		{"Documents", "old-vm/", "Documents/old-vm/"},
		{"Documents", "a/*.bak", "Documents/a/*.bak"},
		{"Photos [2020]", "raw/", `Photos \[2020]/raw/`},
		{"a*b/c?", "x/y", `a\*b/c\?/x/y`},
		{`back\slash`, "x/", `back\\slash/x/`},
	}
	for _, tt := range tests {
		got := underPrefix(tt.prefix, tt.entry)
		if got != tt.want {
			t.Errorf("underPrefix(%q, %q) = %q, want %q", tt.prefix, tt.entry, got, tt.want)
		}
		// It still skips the same path, under the directory, and nothing beside it.
		in := tt.prefix + "/" + strings.TrimSuffix(strings.ReplaceAll(tt.entry, "*", "z"), "/")
		if !walk.Ignores(in, []string{got}) || walk.Ignores("other/"+in, []string{got}) {
			t.Errorf("%q: skips %q %v, want only it", got, in, walk.Ignores(in, []string{got}))
		}
	}
}

// TestMigrateFromV22EscapesOldNames: a name saved before the entries took wildcards keeps matching only itself.
func TestMigrateFromV22EscapesOldNames(t *testing.T) {
	db := tempDB(t)
	mustClose(t, mustOpen(t, Options{DBPath: db}))
	rawExec(t, db,
		`INSERT INTO roots (path, added_utc, include_hidden, ignores) VALUES ('/r1', '2026-01-01T00:00:00Z', 0, `+
			`'["bin","old[1","a*","why?","tab\tname"]')`, // a JSON \t: names could hold a tab
		`INSERT INTO roots (path, added_utc, include_hidden, ignores) VALUES ('/r2', '2026-01-01T00:00:00Z', 0, '[]')`,
		`UPDATE meta SET value = '22' WHERE key = 'schema_version'`)
	s := mustOpen(t, Options{DBPath: db})
	defer mustClose(t, s)
	roots, err := s.Roots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"/r1": `bin|old\[1|a\*|why\?|tab` + "\t" + `name`, "/r2": ""}
	for _, r := range roots {
		if got := strings.Join(r.Ignore, "|"); got != want[r.Path] {
			t.Errorf("%s ignores %q, want %q", r.Path, got, want[r.Path])
		}
		for _, n := range r.Ignore {
			name := strings.ReplaceAll(n, `\`, "")
			if !walk.Ignores("x/"+name, r.Ignore) || walk.Ignores("x/"+name+"z", r.Ignore) {
				t.Errorf("%q after the upgrade does not match only %q", n, name)
			}
		}
	}
}

// addIgnore adds entry as the CLI does: what PreviewIgnore counts is what was shown.
func addIgnore(e *reviewEnv, entry string) (IgnoreRemoval, error) {
	shown, err := e.s.PreviewIgnore(e.ctx, e.root.ID, entry)
	if err != nil {
		return shown, err
	}
	return e.s.AddIgnore(e.ctx, e.root.ID, entry, shown)
}
