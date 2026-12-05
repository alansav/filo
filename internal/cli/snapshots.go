package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// filo snapshots and filo snapshots restore (docs/design/register-snapshots.md, "Restoring"). Neither opens the
// register the way every other command does: the list reads each snapshot with store.Peek, and a restore prepares
// and checks its copy under Filo's lock before it asks, so both work when the register cannot be opened.

// snapshotTime is the layout of a snapshot's time as listed and as typed to restore it (local time).
const snapshotTime = "2006-01-02T15:04:05"

const snapshotsUsage = "filo snapshots, or filo snapshots restore [SNAPSHOT]"

// snapshots is filo snapshots [restore [SNAPSHOT]].
func (e *env) snapshots(ctx context.Context, dbBefore string, args []string) error {
	sub, rest := rootsSub(args)
	switch sub {
	case "":
		return e.snapshotList(ctx, dbBefore, rest)
	case "restore":
		return e.snapshotRestore(ctx, dbBefore, rest)
	}
	return usageError{fmt.Sprintf("unknown snapshots command %q", sub)}
}

// snapshotList is filo snapshots: the snapshots, newest first.
func (e *env) snapshotList(ctx context.Context, dbBefore string, args []string) error {
	fl := e.flags("snapshots")
	db := dbFlag(fl, dbBefore)
	pos, err := e.parse(fl, "snapshots", args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usageError{"wrong number of arguments: " + snapshotsUsage}
	}
	files, dir, err := e.listSnapshots(ctx, *db)
	if err != nil {
		return err
	}
	e.view.Snapshots(dir, snapshotRows(files, false))
	return nil
}

// listSnapshots lists the snapshots of the register --db names, with their directory.
func (e *env) listSnapshots(ctx context.Context, db string) ([]store.SnapshotFile, string, error) {
	path, err := e.dbPath(db)
	if err != nil {
		return nil, "", err
	}
	if path == "" {
		if path, err = store.DefaultDBPath(); err != nil {
			return nil, "", err
		}
	}
	files, err := store.ListSnapshots(ctx, path)
	if err != nil {
		return nil, "", err
	}
	return files, store.SnapshotDir(path), nil
}

// snapshotRows are the snapshots as listed; numbered, the restorable ones are numbered from 1, in order.
func snapshotRows(files []store.SnapshotFile, numbered bool) []view.Snapshot {
	rows := make([]view.Snapshot, len(files))
	n := 0
	for i, f := range files {
		rows[i] = snapshotRow(f)
		if numbered && f.Restorable() {
			n++
			rows[i].Number = n
		}
	}
	return rows
}

// snapshotRow is one snapshot as the view lists it.
func snapshotRow(f store.SnapshotFile) view.Snapshot {
	s := view.Snapshot{When: f.Time.Local().Format(snapshotTime), Age: ago(now().Sub(f.Time)), Version: f.Version,
		Problem: f.Problem}
	switch f.Kind {
	case store.KindBeforeUpgrade:
		s.Kind = view.KindBeforeUpgrade
	case store.KindBeforeRestore:
		s.Kind = view.KindBeforeRestore
	}
	switch {
	case f.Problem != "":
		s.State = view.SnapUnreadable
	case f.State == store.PeekCurrent:
		s.State = view.SnapCurrent
	case f.State == store.PeekUpgrade:
		s.State = view.SnapUpgrade
	case f.State == store.PeekNoMigration:
		s.State = view.SnapTooOld
	case f.State == store.PeekNewer:
		s.State = view.SnapNewer
	default: // PeekNotFilo, or PeekMissing: an empty file
		s.State = view.SnapNotFilo
	}
	return s
}

// snapshotRestore is filo snapshots restore [SNAPSHOT] [-y] [--dry-run].
func (e *env) snapshotRestore(ctx context.Context, dbBefore string, args []string) (err error) {
	fl := e.flags("snapshots")
	db := dbFlag(fl, dbBefore)
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "snapshots", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) > 1 {
		return usageError{"wrong number of arguments: " + snapshotsUsage}
	}
	if len(pos) == 0 && *yes {
		return usageError{"-y needs the SNAPSHOT to restore: its time or file name, as filo snapshots lists it"}
	}
	files, dir, err := e.listSnapshots(ctx, *db)
	if err != nil {
		return err
	}
	var pr *prompter // the picking question's, so the yes/no question reads on from the same input
	var f store.SnapshotFile
	if len(pos) == 1 {
		if f, err = findSnapshot(files, pos[0]); err != nil {
			return err
		}
	} else {
		if !e.canPrompt() {
			return errors.New("there is no terminal to pick a snapshot in: name one, as filo snapshots lists it")
		}
		pr = newPrompter(e.stdin)
		pr.end, pr.check = e.view.Blank, e.outputErr
		defer pr.close()
		var ok bool
		if f, ok, err = e.pickSnapshot(ctx, pr, dir, files); err != nil || !ok {
			return err
		}
	}
	path, err := e.dbPath(*db)
	if err != nil {
		return err
	}
	rs, err := store.PrepareRestore(ctx, path, f.Name, now())
	if err != nil {
		return err
	}
	defer func() {
		if cerr := rs.Close(); err == nil {
			err = cerr
		}
	}()
	plan := restorePlan(rs.Plan())
	r := e.view
	r.RestorePlan(plan)
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChangeOn(ctx, pr, view.RestoreQuestion, *yes, nil)
	if err != nil || !ok {
		return err
	}
	if err := rs.Commit(ctx); err != nil {
		return err
	}
	if !*yes {
		r.Blank()
	}
	r.Restored(plan)
	return nil
}

// findSnapshot is the snapshot arg names: its file name, or its time as listed. One that cannot be restored is
// refused, saying why.
func findSnapshot(files []store.SnapshotFile, arg string) (store.SnapshotFile, error) {
	var found []store.SnapshotFile
	for _, f := range files {
		if f.Name == arg || f.Time.Local().Format(snapshotTime) == arg {
			found = append(found, f)
		}
	}
	switch {
	case len(found) == 0:
		return store.SnapshotFile{}, fmt.Errorf("no snapshot %s: give its time or file name, as filo snapshots "+
			"lists it", arg)
	case len(found) > 1:
		names := make([]string, len(found))
		for i, f := range found {
			names[i] = f.Name
		}
		return store.SnapshotFile{}, fmt.Errorf("%d snapshots have the time %s: give its file name (%s)",
			len(found), arg, strings.Join(names, ", "))
	}
	f := found[0]
	if !f.Restorable() {
		return store.SnapshotFile{}, fmt.Errorf("snapshot %s cannot be restored: %s", arg, f.WhyNotRestorable())
	}
	return f, nil
}

// pickSnapshot lists the snapshots, the restorable ones numbered, and asks which to restore; ok is false when the
// answer is none (Enter, or the end of input), after one line saying nothing changed.
func (e *env) pickSnapshot(ctx context.Context, pr *prompter, dir string,
	files []store.SnapshotFile) (store.SnapshotFile, bool, error) {
	rows := snapshotRows(files, true)
	var offered []store.SnapshotFile
	for i, f := range files {
		if rows[i].Number > 0 {
			offered = append(offered, f)
		}
	}
	r := e.view
	r.Snapshots(dir, rows)
	if len(offered) == 0 {
		if len(files) == 0 {
			return store.SnapshotFile{}, false, errors.New("there is no snapshot to restore")
		}
		return store.SnapshotFile{}, false, errors.New("none of the snapshots can be restored by this filo")
	}
	r.Blank()
	for {
		ans, ok, err := pr.ask(ctx, func() { r.AskNumber("Restore which snapshot?", len(offered)) })
		if err != nil {
			return store.SnapshotFile{}, false, interruptedUpdate(err)
		}
		n, known := 0, true
		if ok {
			n, known = view.PickNumber(ans, len(offered))
		}
		if !known {
			r.AgainNumber(len(offered))
			continue
		}
		if n == 0 {
			r.Blank()
			r.Next("Nothing changed.")
			return store.SnapshotFile{}, false, nil
		}
		r.Blank()
		return offered[n-1], true, nil
	}
}

// restorePlan is the store's plan as the view shows it.
func restorePlan(p store.RestorePlan) view.RestorePlan {
	v := view.RestorePlan{
		Snapshot:     snapshotRow(p.Snapshot),
		UpgradedFrom: p.UpgradedFrom,
		NewDevice:    p.NewDevice,
		Then:         view.RestoreCounts(p.Then),
		CurrentRead:  p.CurrentRead,
		Now:          view.RestoreCounts(p.Now),
		Deleted:      p.Deleted,
		Moved:        p.Moved,
		Synced:       share.FileDecisions(p.Synced),
		KeptAs:       p.KeptAs,
	}
	if !p.CurrentRead {
		v.CurrentProblem = p.CurrentText()
	}
	for _, n := range p.UpgradeNotes {
		v.UpgradeNotes = append(v.UpgradeNotes, says(n))
	}
	return v
}
