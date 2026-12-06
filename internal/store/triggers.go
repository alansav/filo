package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Triggers (docs/design/triggers.md): a named event the person confirms has fired ("until the Prius is sold"). A file
// has at most one, beside its retention, with the cell's period (files.trigger_after, "" = it ends when the trigger
// fires). Its keep_until stays stored: the retention's date while the trigger waits, the earlier of that and the
// trigger's date once it has fired (withTrigger), so the statuses and filo dispose read it as before.

// triggerJoin and triggerFields are the one spelling, in SQL, of a file's trigger as read: its name, the cell's
// period and the date it fired ("" each for none, none and waiting). A query on alias f (files) adds triggerJoin to
// its FROM and reads the three into FileItem's Trigger, TriggerAfter and TriggerFired.
const (
	triggerJoin   = ` LEFT JOIN triggers trg ON trg.id = f.trigger_id `
	triggerFields = `coalesce(trg.name, ''), coalesce(f.trigger_after, ''), coalesce(trg.fired, '')`
)

// withTrigger is a file's keep_until from its retention's (keep: a date, Forever or "" for none) and its trigger:
// while the trigger waits, or with none (fired ""), the retention's; once it has fired, the trigger's date (fired plus
// after, the cell's period, if any), or the retention's date if that is earlier. A trigger's date is never worked out
// as sooner than it can be: a period that cannot be counted leaves the retention's date.
func withTrigger(keep, fired, after string) string {
	if fired == "" {
		return keep
	}
	end := fired
	if after != "" {
		var err error
		if end, err = KeepUntil(fired, after); err != nil || !IsPeriod(after) { // a date or forever is no period
			return keep
		}
	}
	if keep == "" || keep == Forever || end < keep {
		return end
	}
	return keep
}

// Waiting reports whether the file is kept by a waiting trigger alone (status waiting): its trigger has not fired and
// its retention, its own or its policy's value, is blank or forever. A policy with no value yet is no decision, so
// such a file is not waiting.
func (f FileItem) Waiting() bool {
	if f.Trigger == "" || f.TriggerFired != "" {
		return false
	}
	if f.Policy != "" {
		return f.PolicyValue == Forever
	}
	return f.Retention == "" || f.Retention == Forever
}

// fileTrigger reads a file's trigger as working out its keep_until needs it: the date it fired ("" for none or
// waiting) and the cell's period.
func fileTrigger(ctx context.Context, q querier, fileID int64) (fired, after string, err error) {
	err = q.QueryRowContext(ctx, `SELECT `+triggerFields+` FROM files f`+triggerJoin+`WHERE f.id = ?`, fileID).
		Scan(new(string), &after, &fired)
	if err != nil {
		return "", "", fmt.Errorf("read the trigger of file %d: %w", fileID, err)
	}
	return fired, after, nil
}

// workOutKeepUntil works out again the keep_until of the files that cond (a condition on alias f, files, with its
// arguments) selects, not those filo deleted (their row is their history): from their retention (their own, or
// their policy's value, counted from their file_date) and their trigger. It returns how many keep_until values it
// changed.
func workOutKeepUntil(ctx context.Context, tx *sql.Tx, cond string, args ...any) (int64, error) {
	type row struct {
		id                     int64
		fileDate, value, keep  string
		fired, after, trigName string
	}
	rows, err := queryAll(ctx, tx, func(rows *sql.Rows) (row, error) {
		var r row
		err := rows.Scan(&r.id, &r.fileDate, &r.value, &r.keep, &r.trigName, &r.after, &r.fired)
		return r, err
	}, `SELECT f.id, coalesce(f.file_date, ''), coalesce(pol.value, f.retention, ''), coalesce(f.keep_until, ''),
		`+triggerFields+` FROM files f`+policyJoin+triggerJoin+`WHERE f.deleted_utc IS NULL AND `+cond, args...)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, r := range rows {
		keep, _ := KeepUntil(r.fileDate, r.value) // a period with no file_date has none: it needs a file_date
		keep = withTrigger(keep, r.fired, r.after)
		if keep == r.keep {
			continue
		}
		n++
		if _, err := tx.ExecContext(ctx, `UPDATE files SET keep_until = ? WHERE id = ?`, nullString(keep),
			r.id); err != nil {
			return 0, err
		}
	}
	return n, nil
}
