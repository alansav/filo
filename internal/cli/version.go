package cli

import (
	"context"
	"strconv"

	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/version"
	"github.com/alansav/filo/internal/view"
)

// filo version (docs/design/releases.md, "filo version"): the build, then the register any other command would open,
// with its schema version and what that command would do to it. It reads the register through store.Peek, which
// never creates, upgrades or locks it.

// buildVersion is this build's version; tests replace it.
var buildVersion = version.Get

func (e *env) version(ctx context.Context, dbBefore string, args []string) error {
	fs := e.flags("version")
	db := dbFlag(fs, dbBefore)
	pos, err := e.parse(fs, "version", args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usageError{"version takes no arguments"}
	}
	info := buildVersion()
	r := e.view
	e.versionLine(info)
	var fields []view.Field
	if info.Revision != "" {
		f := view.Field{Label: "commit", Value: short(info.Revision)}
		if !info.Time.IsZero() {
			f.Note = info.Time.Local().Format("2006-01-02 15:04")
		}
		if info.Modified {
			f.Attention = "built with uncommitted changes"
		}
		fields = append(fields, f)
	}
	// The build lines come first, whatever happens to the database.
	path, err := e.dbPath(*db)
	if err != nil {
		r.Fields(0, fields)
		return err
	}
	p, err := store.Peek(ctx, path)
	if err != nil {
		r.Fields(0, fields)
		return err
	}
	fields = append(fields, view.Field{Label: "database", Value: p.Path, Path: true}, schemaField(p))
	r.Fields(0, fields)
	return nil
}

// versionLine writes the version line: "filo   v0.1.0", all filo --version prints.
func (e *env) versionLine(info version.Info) { e.view.Heading("filo", view.Where{}, info.Version) }

// short is a commit's first 12 characters, as a Go pseudo-version shows it.
func short(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	return rev
}

// schemaField says what the next command would find in the register p.
func schemaField(p store.Peeked) view.Field {
	f := view.Field{Label: "schema", Value: strconv.Itoa(p.Version)}
	reads := strconv.Itoa(store.SchemaVersion)
	switch p.State {
	case store.PeekCurrent:
		if !p.Created.IsZero() {
			f.Note = "created " + p.Created.Local().Format("2006-01-02")
		}
	case store.PeekUpgrade:
		f.Attention = "the next command will upgrade it to " + reads + " (a copy is kept first)"
	case store.PeekNoMigration:
		f.Attention = "this filo cannot open it (it reads " + reads + ")"
	case store.PeekNewer:
		f.Attention = "made by a newer filo (this one reads " + reads + "); upgrade filo"
	case store.PeekMissing:
		f.Value, f.Note = "", "no register yet; the next command creates it"
	case store.PeekNotFilo:
		f.Value, f.Attention = "", "not a filo register"
	}
	return f
}
