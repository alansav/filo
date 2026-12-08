package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/next"
)

// Triggers (docs/design/triggers.md): a named event the person confirms has fired ("until the car is sold"). A file
// has at most one, beside its retention, with the cell's period (files.trigger_after, "" = it ends when the trigger
// fires). Its keep_until stays stored: the retention's date while the trigger waits, the earlier of that and the
// trigger's date once it has fired (withTrigger), so the statuses and filo dispose read it as before.

// triggerJoin and triggerFields are the one spelling, in SQL, of a file's trigger as read: its name, the cell's
// period and the date it fired ("" each for none, none and waiting). A query on alias f (files) adds triggerJoin to
// its FROM and reads the three into FileItem's Trigger, TriggerAfter and TriggerFired.
const (
	triggerJoin   = ` LEFT JOIN triggers trg ON trg.id = f.trigger_id `
	triggerFields = `coalesce(trg.name, ''), coalesce(f.trigger_after, ''), coalesce(trg.fired, '')`
	// triggerCellSQL is the file's trigger cell as TriggerCell writes it, NULL for none: what a review row records.
	triggerCellSQL = `CASE WHEN trg.name IS NULL THEN NULL WHEN f.trigger_after IS NULL THEN trg.name
		ELSE f.trigger_after || ' after ' || trg.name END`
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

// WithTrigger is withTrigger for a keep_until worked out elsewhere: a conflict between two trigger cells shared by
// devices compares the dates each would give (docs/design/triggers.md, Sharing).
func WithTrigger(keep, fired, after string) string { return withTrigger(keep, fired, after) }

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

// fileTriggerCell reads a file's trigger cell (TriggerCell), "" for none: what a review row records with the file's
// other values (docs/design/sharing.md: the cell is a file decision, published from the review history).
func fileTriggerCell(ctx context.Context, q querier, fileID int64) (string, error) {
	var cell sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT `+triggerCellSQL+` FROM files f`+triggerJoin+`WHERE f.id = ?`,
		fileID).Scan(&cell); err != nil {
		return "", fmt.Errorf("read the trigger of file %d: %w", fileID, err)
	}
	return cell.String, nil
}

// workOutKeepUntil works out again the keep_until of the files that cond (a condition on alias f, files, with its
// arguments) selects, not those filo deleted (their row is their history): from their retention (their own, or
// their policy's value, counted from their file_date and their cover's end) and their trigger. It returns how many keep_until values it
// changed.
func workOutKeepUntil(ctx context.Context, tx *sql.Tx, cond string, args ...any) (int64, error) {
	type row struct {
		id                     int64
		fileDate, value, keep  string
		fired, after, trigName string
		coversTo               string
	}
	rows, err := queryAll(ctx, tx, func(rows *sql.Rows) (row, error) {
		var r row
		err := rows.Scan(&r.id, &r.fileDate, &r.value, &r.keep, &r.trigName, &r.after, &r.fired, &r.coversTo)
		return r, err
	}, `SELECT f.id, coalesce(f.file_date, ''), coalesce(pol.value, f.retention, ''), coalesce(f.keep_until, ''),
		`+triggerFields+`, coalesce(f.covers_to, '') FROM files f`+policyJoin+triggerJoin+`WHERE f.deleted_utc IS NULL AND `+cond, args...)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, r := range rows {
		// A period with no file_date or cover has none: it needs a file_date.
		keep, _ := KeepUntilCovered(r.fileDate, r.coversTo, r.value)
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

// DefaultReview is how often a trigger is reviewed while it waits, unless given.
const DefaultReview = "3m"

var (
	// ErrTriggerName means a name that cannot be a trigger's.
	ErrTriggerName = errors.New("a trigger name is letters, digits, - and _, starting with a letter, and not forever")
	// ErrNoTrigger means there is no trigger of that name.
	ErrNoTrigger = next.New("no such trigger", next.ListTriggers, "")
	// ErrTriggerExists means a trigger of that name exists already.
	ErrTriggerExists = errors.New("a trigger of that name exists already")
)

// TriggerName checks a typed trigger name and returns it as stored, in lower case, by a policy name's rules
// (PolicyName): so a name is never mistaken for a period or a date.
func TriggerName(s string) (string, error) {
	n, err := PolicyName(s)
	if err != nil {
		return "", fmt.Errorf("%q: %w", s, ErrTriggerName)
	}
	return n, nil
}

// TriggerCell is a file's trigger cell as written: NAME, or PERIOD after NAME; "" for no trigger.
func TriggerCell(name, after string) string {
	if name == "" || after == "" {
		return name
	}
	return after + " after " + name
}

// ParseTriggerCell reads a trigger cell as typed (docs/design/triggers.md, "The trigger cell"): NAME, or PERIOD after
// NAME (after in any case), returned as stored: the trigger's name in lower case and the period without leading
// zeros ("" when there is none). A blank cell gives "", "". The name may be one that is not a trigger yet.
func ParseTriggerCell(s string) (name, after string, err error) {
	f := strings.Fields(s)
	switch {
	case len(f) == 0:
		return "", "", nil
	case len(f) == 1 && IsPeriod(f[0]):
		return "", "", fmt.Errorf("%q is a period, not a trigger: write PERIOD after NAME, such as %s after "+
			"car-sold", strings.TrimSpace(s), f[0])
	case len(f) == 1:
		if name, err = TriggerName(f[0]); err != nil {
			return "", "", err
		}
		return name, "", nil
	case len(f) == 3 && strings.EqualFold(f[1], "after"):
		p, ok := NormalPeriod(f[0])
		if !ok {
			return "", "", fmt.Errorf("%q is not a period: the cell is PERIOD after NAME, such as 1y after car-sold",
				f[0])
		}
		if name, err = TriggerName(f[2]); err != nil {
			return "", "", err
		}
		return name, p, nil
	}
	return "", "", fmt.Errorf("%q is not a trigger cell: write a trigger's name, or a period after it, such as "+
		"1y after car-sold", strings.TrimSpace(s))
}

// KeepUntilAfter is the keep_until cell of a file kept by a waiting trigger alone (status waiting): "after NAME",
// shown in the combined CSV for display only.
func KeepUntilAfter(name string) string { return "after " + name }

// KeepUntilInForce is the keep_until cell of a file in force (status in force: a period and a cover with no end),
// shown in the combined CSV for display only (docs/design/covers.md).
const KeepUntilInForce = "in force"

// KeepUntilCell is the file's keep_until as the combined CSV shows it: KeepUntilAfter its trigger while it is
// waiting (FileItem.Waiting), KeepUntilInForce while it is in force (FileItem.InForce), its keep_until otherwise.
func (f FileItem) KeepUntilCell() string {
	switch {
	case f.Waiting():
		return KeepUntilAfter(f.Trigger)
	case f.InForce():
		return KeepUntilInForce
	}
	return f.KeepUntil
}

// Until is a file's end as a trigger's lists show it: its keep_until cell (KeepUntilCell: a date, forever, "after
// NAME" while it waits for a trigger alone, or "in force" while its cover has no end), or, with none, what it needs: StatusUndated (a retention) or
// StatusNeedsFileDate (a file_date its policy counts from).
type Until struct {
	Cell  string
	Needs Status
}

// Until is the file's end as it stands.
func (f FileItem) Until() Until {
	switch k := f.KeepUntilCell(); {
	case k != "":
		return Until{Cell: k}
	case f.NeedsFileDate():
		return Until{Needs: StatusNeedsFileDate}
	}
	return Until{Needs: StatusUndated}
}

// triggerRef is a trigger as an update or filo file set reads it: its ID (0 for one that does not exist yet) and the
// date it fired ("" while it waits).
type triggerRef struct {
	id    int64
	fired string
}

// triggerCache reads each trigger once in a transaction.
type triggerCache map[string]triggerRef

func (tc triggerCache) get(ctx context.Context, tx *sql.Tx, name string) (triggerRef, error) {
	if t, ok := tc[name]; ok {
		return t, nil
	}
	var t triggerRef
	var fired sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT id, fired FROM triggers WHERE name = ?`, name).Scan(&t.id, &fired)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return t, fmt.Errorf("read trigger %s: %w", name, err)
	}
	t.fired = fired.String
	tc[name] = t
	return t, nil
}

// createTriggers creates the triggers named that do not exist yet, waiting, with the defaults (docs/design/
// triggers.md: a CSV or filo file set naming a new one), and returns each one's ID by name.
func createTriggers(ctx context.Context, tx *sql.Tx, names []string, today string, now time.Time) (map[string]int64,
	error) {
	created := map[string]int64{}
	for _, n := range names {
		t, err := addTrigger(ctx, tx, NewTrigger{Name: n}, today, now)
		if err != nil {
			return nil, err
		}
		created[n] = t.ID
	}
	return created, nil
}

// FiredDate reads the date a trigger fired as typed: today (any case) or a date YYYY-MM-DD, today or before (a
// trigger cannot have fired in the future). today is YYYY-MM-DD.
func FiredDate(s, today string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "today") {
		return today, nil
	}
	t, err := time.Parse(DateLayout, s)
	if err != nil || t.Format(DateLayout) != s {
		return "", fmt.Errorf("%q is not a date: a fired date is YYYY-MM-DD or today", s)
	}
	if s > today {
		return "", fmt.Errorf("%s is after today: a trigger fires on a day that has come", s)
	}
	return s, nil
}

// NextReview reads a next review as typed: a date YYYY-MM-DD, or a period counted from today (YYYY-MM-DD).
func NextReview(s, today string) (string, error) {
	s = strings.TrimSpace(s)
	if p, ok := NormalPeriod(s); ok {
		return KeepUntil(today, p)
	}
	t, err := time.Parse(DateLayout, s)
	if err != nil || t.Format(DateLayout) != s {
		return "", fmt.Errorf("%q is not a date or a period: a next review is YYYY-MM-DD, or a period such as 3m", s)
	}
	return s, nil
}

// ReviewPeriod reads how often to review a trigger as typed: a period, returned in its stored form.
func ReviewPeriod(s string) (string, error) {
	p, ok := NormalPeriod(strings.TrimSpace(s))
	if !ok {
		return "", fmt.Errorf("%q is not a period: a review period is such as 3m, 6w or 1y", s)
	}
	return p, nil
}

// Trigger is a trigger, with the present files using it.
type Trigger struct {
	ID          int64
	Name        string
	Description string
	Review      string // how often to review it while it waits: a period
	NextReview  string // YYYY-MM-DD
	Fired       string // YYYY-MM-DD it fired; "" = waiting
	Files       int64  // present files using it
	ChangedUTC  string
}

// Due reports whether a waiting trigger is due for review on today (YYYY-MM-DD): from its next review on, until the
// person answers. A fired trigger is never due.
func (t Trigger) Due(today string) bool { return t.Fired == "" && t.NextReview <= today }

// TriggerFilter narrows a list of triggers (filo triggers --waiting, --due, --fired): a trigger is listed if it
// matches any of the states given, and every trigger is listed when none is.
type TriggerFilter struct {
	Waiting bool // every waiting trigger, due or not
	Due     bool // the waiting triggers due for review
	Fired   bool // the fired triggers
}

// Matches reports whether the filter lists t on today (YYYY-MM-DD).
func (f TriggerFilter) Matches(t Trigger, today string) bool {
	if !f.Waiting && !f.Due && !f.Fired {
		return true
	}
	return f.Waiting && t.Fired == "" || f.Due && t.Due(today) || f.Fired && t.Fired != ""
}

const triggersQuery = `
	SELECT trg.id, trg.name, trg.description, trg.review, trg.next_review, coalesce(trg.fired, ''), trg.changed_utc,
	       (SELECT count(*) FROM files f WHERE f.trigger_id = trg.id AND f.deleted_utc IS NULL
	          AND EXISTS (SELECT 1 FROM paths p WHERE p.file_id = f.id AND p.valid_to_scan IS NULL))
	FROM triggers trg`

func scanTrigger(rows *sql.Rows) (Trigger, error) {
	var t Trigger
	err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Review, &t.NextReview, &t.Fired, &t.ChangedUTC, &t.Files)
	return t, err
}

// Triggers returns every trigger, by name.
func (s *Store) Triggers(ctx context.Context) ([]Trigger, error) {
	ts, err := queryAll(ctx, s.db, scanTrigger, triggersQuery+` ORDER BY trg.name`)
	if err != nil {
		return nil, fmt.Errorf("read triggers: %w", err)
	}
	return ts, nil
}

// DueTriggers returns the waiting triggers due for review on today (YYYY-MM-DD), by name: what filo report and the end
// of filo dispose flag (docs/design/triggers.md, "Reviewing a waiting trigger").
func (s *Store) DueTriggers(ctx context.Context, today string) ([]Trigger, error) {
	ts, err := s.Triggers(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ts, func(t Trigger) bool { return !t.Due(today) }), nil
}

// Trigger returns the trigger of that name (any case), or ErrNoTrigger.
func (s *Store) Trigger(ctx context.Context, name string) (Trigger, error) {
	return readTrigger(ctx, s.db, name)
}

// readTrigger reads a trigger through q: the store, or the transaction that acts on it.
func readTrigger(ctx context.Context, q querier, name string) (Trigger, error) {
	n, err := TriggerName(name)
	if err != nil {
		return Trigger{}, err
	}
	ts, err := queryAll(ctx, q, scanTrigger, triggersQuery+` WHERE trg.name = ?`, n)
	if err != nil {
		return Trigger{}, fmt.Errorf("read trigger %s: %w", n, err)
	}
	if len(ts) == 0 {
		return Trigger{}, fmt.Errorf("%s: %w", n, ErrNoTrigger)
	}
	return ts[0], nil
}

// TriggerFiles returns the present files using a trigger, with their status, ordered by root and path.
func (s *Store) TriggerFiles(ctx context.Context, name, today string) ([]FileItem, error) {
	t, err := s.Trigger(ctx, name)
	if err != nil {
		return nil, err
	}
	return s.Files(ctx, today, Filter{TriggerID: t.ID})
}

// NewTrigger is a trigger to add, as typed checked: its name, description, review period ("" = DefaultReview) and
// next review (a date; "" = today plus the review period).
type NewTrigger struct {
	Name, Description, Review, NextReview string
}

// AddTrigger creates a waiting trigger. today is YYYY-MM-DD.
func (s *Store) AddTrigger(ctx context.Context, nt NewTrigger, today string, now time.Time) (Trigger, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trigger{}, err
	}
	defer tx.Rollback()
	t, err := addTrigger(ctx, tx, nt, today, now)
	if err != nil {
		return Trigger{}, err
	}
	return t, s.commit(tx)
}

// addTrigger creates a waiting trigger in tx.
func addTrigger(ctx context.Context, tx *sql.Tx, nt NewTrigger, today string, now time.Time) (Trigger, error) {
	n, err := TriggerName(nt.Name)
	if err != nil {
		return Trigger{}, err
	}
	t := Trigger{Name: n, Description: strings.TrimSpace(nt.Description), Review: nt.Review,
		NextReview: nt.NextReview}
	if t.Review == "" {
		t.Review = DefaultReview
	}
	if t.Review, err = ReviewPeriod(t.Review); err != nil {
		return Trigger{}, err
	}
	if t.NextReview == "" {
		t.NextReview, _ = KeepUntil(today, t.Review) // a stored period counts from a date
	}
	if t.NextReview, err = NextReview(t.NextReview, today); err != nil {
		return Trigger{}, err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM triggers WHERE name = ?`, n).Scan(&exists); err != nil {
		return Trigger{}, fmt.Errorf("add trigger %s: %w", n, err)
	}
	if exists > 0 {
		return Trigger{}, fmt.Errorf("%s: %w", n, ErrTriggerExists)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO triggers (name, description, review, next_review, added_utc,
		changed_utc) VALUES (?, ?, ?, ?, ?, ?)`, n, t.Description, t.Review, t.NextReview, utc(now), utc(now))
	if err != nil {
		return Trigger{}, fmt.Errorf("add trigger %s: %w", n, err)
	}
	if t.ID, err = res.LastInsertId(); err != nil {
		return Trigger{}, err
	}
	t.ChangedUTC = utc(now)
	return t, recordTriggerChange(ctx, tx, "add", n, "", "", 0, now)
}

func recordTriggerChange(ctx context.Context, tx *sql.Tx, kind, trigger, old, new string, files int64,
	now time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO trigger_changes (kind, trigger, old_value, new_value, files,
		changed_utc) VALUES (?, ?, ?, ?, ?, ?)`, kind, trigger, nullString(old), nullString(new), files,
		utc(now)); err != nil {
		return fmt.Errorf("record the change of trigger %s: %w", trigger, err)
	}
	return nil
}

// TriggerFile is a present file a change of trigger would give a new keep_until: KeepUntil is the new one.
type TriggerFile struct {
	FileItem
	OldKeepUntil  string
	Before, After Until // its end before the change and after it (the trigger it is left, or none)
}

// TriggerPreview is what a change of trigger (firing it, changing or taking back its fired date, merging it into
// another, removing it) would do to its present files, for the question before it (docs/design/triggers.md).
type TriggerPreview struct {
	From, To Trigger       // the trigger now, and as it would be (for a merge, the trigger merged into)
	Files    int           // present files using it
	All      []TriggerFile // every one of them, ordered by root and path
	Sooner   []TriggerFile // files whose end the change brings forward: a date where they had none, or an earlier one
	Past     []TriggerFile // of those, files the change puts past their date that were not already
	Later    []TriggerFile // files whose end the change puts back or takes away
	// NeedRetention is how many files would be left with no end and no retention to give one (After.Needs
	// StatusUndated): a removal's files with a blank retention.
	NeedRetention int
}

// SoonerNotPast is the files the change brings forward without putting them past their date: Sooner less Past.
func (p TriggerPreview) SoonerNotPast() []TriggerFile {
	past := map[int64]bool{}
	for _, f := range p.Past {
		past[f.FileID] = true
	}
	var out []TriggerFile
	for _, f := range p.Sooner {
		if !past[f.FileID] {
			out = append(out, f)
		}
	}
	return out
}

// NeedsAsking reports whether the change moves any file's end.
func (p TriggerPreview) NeedsAsking() bool { return len(p.Sooner) > 0 || len(p.Later) > 0 }

// sooner reports whether keep_until b ends a file before a: a date where a is none or forever, or an earlier date.
func sooner(a, b string) bool {
	if b == "" || b == Forever {
		return false
	}
	return a == "" || a == Forever || b < a
}

// previewTrigger works out the keep_until of from's present files under the trigger state to (fired date and, for a
// removal, gone: no trigger at all). A TriggerFile's Status is left empty: only its date is worked out.
func (s *Store) previewTrigger(ctx context.Context, from, to Trigger, gone bool, today string) (TriggerPreview,
	error) {
	out := TriggerPreview{From: from, To: to}
	files, err := s.Files(ctx, today, Filter{TriggerID: from.ID})
	if err != nil {
		return out, err
	}
	past := func(k string) bool { return k != "" && k != Forever && k <= today }
	for _, it := range files {
		out.Files++
		value := it.Retention
		if it.Policy != "" {
			value = it.PolicyValue
		}
		keep, _ := KeepUntilCovered(it.FileDate, it.CoversTo, value) // a period with no file_date has none
		if !gone {
			keep = withTrigger(keep, to.Fired, it.TriggerAfter)
		}
		after := it
		after.KeepUntil = keep
		if gone {
			after.Trigger, after.TriggerAfter, after.TriggerFired = "", "", ""
		} else {
			after.Trigger, after.TriggerFired = to.Name, to.Fired
		}
		tf := TriggerFile{FileItem: it, OldKeepUntil: it.KeepUntil, Before: it.Until(), After: after.Until()}
		tf.KeepUntil, tf.Status = keep, ""
		out.All = append(out.All, tf)
		if tf.After.Needs == StatusUndated {
			out.NeedRetention++
		}
		switch {
		case sooner(it.KeepUntil, keep):
			out.Sooner = append(out.Sooner, tf)
			if past(keep) && !past(it.KeepUntil) {
				out.Past = append(out.Past, tf)
			}
		case keep != it.KeepUntil:
			out.Later = append(out.Later, tf)
		}
	}
	return out, nil
}

// PreviewFire works out what firing the trigger on date (YYYY-MM-DD, as FiredDate checks it), or changing the date
// it fired, would do to its files.
func (s *Store) PreviewFire(ctx context.Context, name, date, today string) (TriggerPreview, error) {
	t, err := s.Trigger(ctx, name)
	if err != nil {
		return TriggerPreview{}, err
	}
	to := t
	to.Fired = date
	return s.previewTrigger(ctx, t, to, false, today)
}

// PreviewNext works out what setting the next review would do: on a waiting trigger nothing to its files; on a fired
// one, which it takes back to waiting (a fire recorded in error), its files lose the date the fire gave them.
func (s *Store) PreviewNext(ctx context.Context, name, next, today string) (TriggerPreview, error) {
	t, err := s.Trigger(ctx, name)
	if err != nil {
		return TriggerPreview{}, err
	}
	to := t
	to.Fired, to.NextReview = "", next
	return s.previewTrigger(ctx, t, to, false, today)
}

// PreviewMoveTrigger works out what moving the files of trigger from to trigger to would do: into a new name nothing
// changes but the name; into an existing trigger the files take its state.
func (s *Store) PreviewMoveTrigger(ctx context.Context, from, to, today string) (TriggerPreview, error) {
	t, err := s.Trigger(ctx, from)
	if err != nil {
		return TriggerPreview{}, err
	}
	n, err := TriggerName(to)
	if err != nil {
		return TriggerPreview{}, err
	}
	target, err := s.Trigger(ctx, n)
	switch {
	case errors.Is(err, ErrNoTrigger):
		target = t
		target.ID, target.Name, target.Files = 0, n, 0
	case err != nil:
		return TriggerPreview{}, err
	}
	return s.previewTrigger(ctx, t, target, false, today)
}

// PreviewRemoveTrigger works out what removing the trigger would do: its files fall back to their retention.
func (s *Store) PreviewRemoveTrigger(ctx context.Context, name, today string) (TriggerPreview, error) {
	t, err := s.Trigger(ctx, name)
	if err != nil {
		return TriggerPreview{}, err
	}
	return s.previewTrigger(ctx, t, Trigger{}, true, today)
}

// workOutTrigger works out again the keep_until of every file using the trigger (present or missing; not those filo
// deleted) and returns how many changed.
func workOutTrigger(ctx context.Context, tx *sql.Tx, id int64) (int64, error) {
	return workOutKeepUntil(ctx, tx, `f.trigger_id = ?`, id)
}

// FireTrigger records that the trigger fired on date (YYYY-MM-DD, as FiredDate checks it), or changes the date it
// fired, and works its files out again. It returns how many present files use it, as PreviewFire counts them.
func (s *Store) FireTrigger(ctx context.Context, name, date string, now time.Time) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	t, err := readTrigger(ctx, tx, name)
	if err != nil {
		return 0, err
	}
	if t.Fired == date {
		return t.Files, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE triggers SET fired = ?, changed_utc = ? WHERE id = ?`, date, utc(now),
		t.ID); err != nil {
		return 0, fmt.Errorf("fire trigger %s: %w", t.Name, err)
	}
	changed, err := workOutTrigger(ctx, tx, t.ID)
	if err != nil {
		return 0, fmt.Errorf("fire trigger %s: %w", t.Name, err)
	}
	if err := recordTriggerChange(ctx, tx, "fired", t.Name, t.Fired, date, changed, now); err != nil {
		return 0, err
	}
	return t.Files, s.commit(tx)
}

// TriggerChange is what ChangeTrigger changes on a trigger: each field given (not nil), and only that one. A next
// review given on a fired trigger takes the fire back.
type TriggerChange struct {
	Description *string // as typed; spaces around it are trimmed
	Review      *string // a period, as ReviewPeriod reads it
	NextReview  *string // YYYY-MM-DD, as NextReview reads it
}

// ChangeTrigger changes the fields c gives, in one transaction, each recorded as its own change (description,
// review, then the fire taken back and next), and returns the trigger as it was. A field already at the value given
// records nothing; when none changes, nothing is written. A description or a review period changes no file's date,
// and a new review period does not move the next review; a next review on a fired trigger takes the fire back (a
// fire recorded in error), so the trigger waits again and its files are worked out again (docs/design/triggers.md).
func (s *Store) ChangeTrigger(ctx context.Context, name string, c TriggerChange, now time.Time) (Trigger, error) {
	var review string
	if c.Review != nil {
		p, err := ReviewPeriod(*c.Review)
		if err != nil {
			return Trigger{}, err
		}
		review = p
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trigger{}, err
	}
	defer tx.Rollback()
	t, err := readTrigger(ctx, tx, name)
	if err != nil {
		return Trigger{}, err
	}
	changed := false
	set := func(column, kind, old, value string) error {
		if old == value {
			return nil
		}
		changed = true
		if _, err := tx.ExecContext(ctx, `UPDATE triggers SET `+column+` = ?, changed_utc = ? WHERE id = ?`, value,
			utc(now), t.ID); err != nil {
			return fmt.Errorf("set trigger %s: %w", t.Name, err)
		}
		return recordTriggerChange(ctx, tx, kind, t.Name, old, value, 0, now)
	}
	if c.Description != nil {
		if err := set("description", "description", t.Description, strings.TrimSpace(*c.Description)); err != nil {
			return Trigger{}, err
		}
	}
	if c.Review != nil {
		if err := set("review", "review", t.Review, review); err != nil {
			return Trigger{}, err
		}
	}
	if c.NextReview != nil {
		if t.Fired != "" {
			changed = true
			if _, err := tx.ExecContext(ctx, `UPDATE triggers SET fired = NULL, changed_utc = ? WHERE id = ?`,
				utc(now), t.ID); err != nil {
				return Trigger{}, fmt.Errorf("set trigger %s: %w", t.Name, err)
			}
			files, err := workOutTrigger(ctx, tx, t.ID)
			if err != nil {
				return Trigger{}, fmt.Errorf("set trigger %s: %w", t.Name, err)
			}
			if err := recordTriggerChange(ctx, tx, "fired", t.Name, t.Fired, "", files, now); err != nil {
				return Trigger{}, err
			}
		}
		if err := set("next_review", "next", t.NextReview, *c.NextReview); err != nil {
			return Trigger{}, err
		}
	}
	if !changed {
		return t, nil
	}
	return t, s.commit(tx)
}

// SetTriggerNext sets the next review (YYYY-MM-DD, as NextReview reads it): "not yet, ask me then", taking back a
// fire as ChangeTrigger does. It returns the trigger as it was.
func (s *Store) SetTriggerNext(ctx context.Context, name, next string, now time.Time) (Trigger, error) {
	return s.ChangeTrigger(ctx, name, TriggerChange{NextReview: &next}, now)
}

// SetTriggerDescription changes the trigger's description, and returns the trigger as it was.
func (s *Store) SetTriggerDescription(ctx context.Context, name, description string, now time.Time) (Trigger,
	error) {
	return s.ChangeTrigger(ctx, name, TriggerChange{Description: &description}, now)
}

// SetTriggerReview changes how often the trigger is reviewed (a period, as ReviewPeriod reads it), and returns the
// trigger as it was. The next review stays as it is.
func (s *Store) SetTriggerReview(ctx context.Context, name, review string, now time.Time) (Trigger, error) {
	return s.ChangeTrigger(ctx, name, TriggerChange{Review: &review}, now)
}

// JournalTriggerNext sets the next review (YYYY-MM-DD) as another device decided it, and returns the trigger as it
// was. Unlike SetTriggerNext it never takes a fire back: the device that did so shares that as its own setting.
func (s *Store) JournalTriggerNext(ctx context.Context, name, next string, now time.Time) (Trigger, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trigger{}, err
	}
	defer tx.Rollback()
	t, err := readTrigger(ctx, tx, name)
	if err != nil {
		return Trigger{}, err
	}
	if t.NextReview == next {
		return t, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE triggers SET next_review = ?, changed_utc = ? WHERE id = ?`, next,
		utc(now), t.ID); err != nil {
		return Trigger{}, fmt.Errorf("set trigger %s: %w", t.Name, err)
	}
	if err := recordTriggerChange(ctx, tx, "next", t.Name, t.NextReview, next, 0, now); err != nil {
		return Trigger{}, err
	}
	return t, s.commit(tx)
}

// MoveTrigger moves every file of trigger from to trigger to: into a new name it is a rename (everything goes with
// it), into an existing trigger a merge, for a typo: the files take its state, worked out again, and from is removed
// (files filo deleted move too, keeping their keep_until, which is their history). Each file moved gets a review row with its new cell, so a CSV exported before is refused
// for it, never moving it back. It returns how many present files moved, as PreviewMoveTrigger counts them.
func (s *Store) MoveTrigger(ctx context.Context, from, to string, now time.Time) (int64, error) {
	n, err := TriggerName(to)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	t, err := readTrigger(ctx, tx, from)
	if err != nil {
		return 0, err
	}
	target, err := readTrigger(ctx, tx, n)
	if err != nil && !errors.Is(err, ErrNoTrigger) {
		return 0, err
	}
	if target.ID == t.ID {
		return 0, nil
	}
	moved, err := queryAll(ctx, tx, func(rows *sql.Rows) (int64, error) {
		var id int64
		err := rows.Scan(&id)
		return id, err
	}, `SELECT id FROM files WHERE trigger_id = ? AND deleted_utc IS NULL`, t.ID)
	if err != nil {
		return 0, fmt.Errorf("move trigger %s: %w", t.Name, err)
	}
	if target.ID == 0 { // a new name: a rename
		if _, err := tx.ExecContext(ctx, `UPDATE triggers SET name = ?, changed_utc = ? WHERE id = ?`, n, utc(now),
			t.ID); err != nil {
			return 0, fmt.Errorf("rename trigger %s: %w", t.Name, err)
		}
		if err := recordTriggerChange(ctx, tx, "rename", t.Name, "", n, t.Files, now); err != nil {
			return 0, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET trigger_id = ? WHERE trigger_id = ?`, target.ID,
			t.ID); err != nil {
			return 0, fmt.Errorf("move trigger %s: %w", t.Name, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM triggers WHERE id = ?`, t.ID); err != nil {
			return 0, fmt.Errorf("move trigger %s: %w", t.Name, err)
		}
		if _, err := workOutTrigger(ctx, tx, target.ID); err != nil {
			return 0, fmt.Errorf("move trigger %s: %w", t.Name, err)
		}
		if err := recordTriggerChange(ctx, tx, "move", t.Name, "", target.Name, t.Files, now); err != nil {
			return 0, err
		}
	}
	if len(moved) > 0 {
		batch, err := newBatch(ctx, tx, now, "triggers", "move "+t.Name+" to "+n)
		if err != nil {
			return 0, err
		}
		for _, id := range moved {
			if err := reviewAsIs(ctx, tx, batch, id); err != nil {
				return 0, fmt.Errorf("move trigger %s: %w", t.Name, err)
			}
		}
	}
	return t.Files, s.commit(tx)
}

// RemoveTrigger removes a trigger, waiting or fired: every file using it forgets it, and the files present or
// missing fall back to their retention (blank: undated again), worked out again. Files filo deleted forget it too,
// keeping their keep_until, which is their history. It returns how many present files used it.
func (s *Store) RemoveTrigger(ctx context.Context, name string, now time.Time) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	t, err := readTrigger(ctx, tx, name)
	if err != nil {
		return 0, err
	}
	ids, changed, err := removeTrigger(ctx, tx, t)
	if err != nil {
		return 0, err
	}
	if err := recordTriggerChange(ctx, tx, "remove", t.Name, t.Fired, "", changed, now); err != nil {
		return 0, err
	}
	// Each file that forgot it gets a review row with no trigger, so the files in a synced directory forget it on
	// the other devices too, through their own decisions (docs/design/triggers.md, Sharing).
	if len(ids) > 0 {
		batch, err := newBatch(ctx, tx, now, "triggers", "remove "+t.Name)
		if err != nil {
			return 0, err
		}
		for _, id := range ids {
			if err := reviewAsIs(ctx, tx, batch, id); err != nil {
				return 0, fmt.Errorf("remove trigger %s: %w", t.Name, err)
			}
		}
	}
	return t.Files, s.commit(tx)
}

// reviewAsIs records a review row in batch for file id with its values as they are now, its trigger cell and its
// cover included.
func reviewAsIs(ctx context.Context, tx *sql.Tx, batch, id int64) error {
	cover, err := fileCoversCell(ctx, tx, id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO reviews (batch_id, file_id, file_date, retention, keep_until, hash,
		trigger, covers) SELECT ?, f.id, f.file_date, coalesce(pol.name, f.retention), f.keep_until, f.hash,
		`+triggerCellSQL+`, ? FROM files f`+policyJoin+triggerJoin+`WHERE f.id = ?`, batch, nullString(cover), id)
	return err
}

// removeTrigger takes the trigger off every file and deletes it, in tx, and returns the files (not those filo
// deleted) that used it and how many keep_until values changed.
func removeTrigger(ctx context.Context, tx *sql.Tx, t Trigger) ([]int64, int64, error) {
	ids, err := queryAll(ctx, tx, func(rows *sql.Rows) (int64, error) {
		var id int64
		err := rows.Scan(&id)
		return id, err
	}, `SELECT id FROM files WHERE trigger_id = ? AND deleted_utc IS NULL`, t.ID)
	if err != nil {
		return nil, 0, fmt.Errorf("remove trigger %s: %w", t.Name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE files SET trigger_id = NULL, trigger_after = NULL WHERE trigger_id = ?`,
		t.ID); err != nil {
		return nil, 0, fmt.Errorf("remove trigger %s: %w", t.Name, err)
	}
	var changed int64
	err = inBatches(ids, func(placeholders string, args []any) error {
		n, err := workOutKeepUntil(ctx, tx, `f.id IN (`+placeholders+`)`, args...)
		changed += n
		return err
	})
	if err != nil {
		return nil, 0, fmt.Errorf("remove trigger %s: %w", t.Name, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM triggers WHERE id = ?`, t.ID); err != nil {
		return nil, 0, fmt.Errorf("remove trigger %s: %w", t.Name, err)
	}
	return ids, changed, nil
}

// RemoveSpentTriggers removes each fired trigger that one of the files a run deleted used, and that no present file
// uses any more: its last file is gone (docs/design/triggers.md, "A fired trigger is removed when its last file
// goes"). A waiting trigger stays, files or none. It returns the triggers removed, by name, as they were.
func (s *Store) RemoveSpentTriggers(ctx context.Context, deleted []int64, now time.Time) ([]Trigger, error) {
	if len(deleted) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var spent []Trigger
	seen := map[int64]bool{}
	err = inBatches(deleted, func(placeholders string, args []any) error {
		ts, err := queryAll(ctx, tx, scanTrigger, triggersQuery+` WHERE trg.fired IS NOT NULL AND trg.id IN
			(SELECT trigger_id FROM files WHERE id IN (`+placeholders+`))`, args...)
		for _, t := range ts {
			if t.Files == 0 && !seen[t.ID] {
				seen[t.ID] = true
				spent = append(spent, t)
			}
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the triggers of the files deleted: %w", err)
	}
	if len(spent) == 0 {
		return nil, nil
	}
	slices.SortFunc(spent, func(a, b Trigger) int { return strings.Compare(a.Name, b.Name) })
	for _, t := range spent {
		_, changed, err := removeTrigger(ctx, tx, t)
		if err != nil {
			return nil, err
		}
		if err := recordTriggerChange(ctx, tx, "auto-removed", t.Name, t.Fired, "", changed, now); err != nil {
			return nil, err
		}
	}
	return spent, s.commit(tx)
}
