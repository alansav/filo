package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/filetemplate"
)

// Where a filing rule files, against the synced directories joined here (docs/design/file-rules.md, Sharing): a
// rule whose inbox is inside one may only file inside it.

// ErrLeavesSynced means a filing rule whose inbox is inside a synced directory would move files out of it.
var ErrLeavesSynced = errors.New("its inbox is in a synced directory, and a rule may only file inside it: on the " +
	"other devices a move out is a delete")

// Reach is where a filing rule files, against the synced directories joined here.
type Reach int

const (
	ReachLocal      Reach = iota // inbox outside every synced directory, and its destination not known to be in one
	ReachShared                  // inbox inside a synced directory, destination inside it: shared through its journal
	ReachLeaves                  // inbox inside a synced directory, destination outside it: files nothing
	ReachThisDevice              // inbox outside, destination inside a synced directory: this device's alone
)

// Reach is where r files against dirs (only those joined count), and the synced directory of its inbox (for
// ReachShared and ReachLeaves) or of its destination (ReachThisDevice). The destination is the inbox when move to is
// not set or asked, else move to's fixed start; one whose fixed start is the root is inside only a synced directory
// that is the whole root.
func (r FilingRule) Reach(dirs []SyncedDir) (Reach, SyncedDir) {
	dest, known := r.Inbox, true
	if r.MoveTo != "" && r.MoveTo != Asked {
		dest, known = r.fixedStart()
	}
	return r.reach(dirs, dest, known)
}

// ReachTo is where r files against dirs when it moves a file to the directory dest (relative to its root): an answer
// to move to asked.
func (r FilingRule) ReachTo(dirs []SyncedDir, dest string) (Reach, SyncedDir) {
	return r.reach(dirs, dest, true)
}

func (r FilingRule) reach(dirs []SyncedDir, dest string, known bool) (Reach, SyncedDir) {
	for _, sd := range dirs {
		if sd.State != SyncedJoined || !sd.Contains(r.RootID, r.Inbox) {
			continue
		}
		if known && sd.Contains(r.RootID, dest) {
			return ReachShared, sd
		}
		return ReachLeaves, sd
	}
	for _, sd := range dirs {
		if known && sd.State == SyncedJoined && sd.Contains(r.RootID, dest) {
			return ReachThisDevice, sd
		}
	}
	return ReachLocal, SyncedDir{}
}

// fixedStart is move to's fixed start, and whether it reads (one that does not is never inside).
func (r FilingRule) fixedStart() (string, bool) {
	shape, err := filetemplate.ParseShape(r.Matches)
	if err != nil {
		return "", false
	}
	t, err := filetemplate.ParseDir(r.MoveTo, shape)
	if err != nil {
		return "", false
	}
	return t.FixedStart(), true
}

// joinedSynced reads the synced directories this device has joined in root rootID through q.
func joinedSynced(ctx context.Context, q querier, rootID int64) ([]SyncedDir, error) {
	dirs, err := queryAll(ctx, q, func(rows *sql.Rows) (SyncedDir, error) {
		d := SyncedDir{RootID: rootID, State: SyncedJoined}
		return d, rows.Scan(&d.ID, &d.Dir)
	}, `SELECT id, dir FROM synced_dirs WHERE root_id = ? AND state = ?`, rootID, SyncedJoined)
	if err != nil {
		return nil, fmt.Errorf("read synced directories: %w", err)
	}
	return dirs, nil
}

// checkStaysInside refuses r (checked) if its inbox is inside a synced directory joined here and it would file
// outside it.
func checkStaysInside(ctx context.Context, q querier, r FilingRule) error {
	dirs, err := joinedSynced(ctx, q, r.RootID)
	if err != nil {
		return err
	}
	if reach, sd := r.Reach(dirs); reach == ReachLeaves {
		return fmt.Errorf("move to %q leaves %s: %w", r.MoveTo, dirName(sd.Dir), ErrLeavesSynced)
	}
	return nil
}

// CheckFilingRuleHere checks r as CheckFilingRule does, and against the synced directories joined here, as adding
// or setting it would: a rule whose inbox is inside one may only file inside it (ErrLeavesSynced).
func (s *Store) CheckFilingRuleHere(ctx context.Context, r FilingRule) (FilingRule, error) {
	r, err := CheckFilingRule(r)
	if err != nil {
		return FilingRule{}, err
	}
	return r, checkStaysInside(ctx, s.db, r)
}
