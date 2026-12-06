package share

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/store"
)

// Triggers are shared as a policy is (docs/design/triggers.md, Sharing): each field is a global setting,
// trigger:NAME:FIELD, written to a synced directory's journal only once a file there uses the trigger (or it is in
// that journal already); a rename or a merge is a trigger-move fact. A blank fired is waiting, a blank description
// none; a trigger always has a next review, so a blank next is its removal, written alone.
const (
	KindTriggerMove  = "trigger-move"
	keyTriggerPrefix = "trigger:"
)

// The fields of a trigger shared as settings.
const (
	trigFired       = "fired"
	trigNext        = "next"
	trigReview      = "review"
	trigDescription = "description"
)

var triggerFields = []string{trigDescription, trigFired, trigNext, trigReview}

// TriggerMoveBody is a trigger-move line's: the trigger and the one it was moved to (a new name, or another trigger).
type TriggerMoveBody struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// triggerKey is the setting key of a trigger's field.
func triggerKey(name, field string) string { return keyTriggerPrefix + name + ":" + field }

// parseTriggerKey reads a trigger setting key: the trigger's name and the field (false: not one).
func parseTriggerKey(key string) (string, string, bool) {
	rest, ok := strings.CutPrefix(key, keyTriggerPrefix)
	if !ok {
		return "", "", false
	}
	name, field, ok := strings.Cut(rest, ":")
	if !ok || !slices.Contains(triggerFields, field) {
		return "", "", false
	}
	if n, err := store.TriggerName(name); err != nil || n != name {
		return "", "", false
	}
	return name, field, true
}

// triggerSettings adds to local the fields of each trigger here that a file in synced directory sd uses (files, by
// its trigger's name) or that sd's journal holds already (cur), and returns holds for the trigger keys not in local:
// only the removal (a blank next) is this device's to write, and not when a delete run removed the trigger after its
// last file went (that is each device's own).
func triggerSettings(ctx context.Context, s *store.Store, files []store.FileItem, cur map[string][]store.Decision,
	local map[string]string) (func(key string) bool, error) {
	ts, err := s.Triggers(ctx)
	if err != nil {
		return nil, err
	}
	written := map[string]bool{}
	for k := range cur {
		if name, _, ok := parseTriggerKey(k); ok {
			written[name] = true
		}
	}
	used := map[string]bool{}
	for _, f := range files {
		if f.Trigger != "" {
			used[f.Trigger] = true
		}
	}
	for _, t := range ts {
		if !used[t.Name] && !written[t.Name] {
			continue
		}
		local[triggerKey(t.Name, trigFired)] = t.Fired
		local[triggerKey(t.Name, trigNext)] = t.NextReview
		local[triggerKey(t.Name, trigReview)] = t.Review
		local[triggerKey(t.Name, trigDescription)] = t.Description
	}
	autoRemoved := map[string]bool{}
	for name := range written {
		if _, ok := local[triggerKey(name, trigNext)]; ok {
			continue
		}
		if autoRemoved[name], err = s.TriggerAutoRemoved(ctx, name); err != nil {
			return nil, err
		}
	}
	return func(key string) bool {
		name, field, _ := parseTriggerKey(key)
		return field == trigNext && !autoRemoved[name]
	}, nil
}

// triggerEffective is the value in effect for a trigger setting from its values (two or more, differing), and
// whether there is one: a conflict never makes a file's end sooner, nor a review later. Fired against waiting is
// waiting, two fired dates the later; two next reviews the earlier, and kept over removed. A description or a review
// period has no safe side (false): each device keeps its own.
func triggerEffective(field string, values []string) (string, bool) {
	switch field {
	case trigFired:
		best := ""
		for _, v := range values {
			if v == "" {
				return "", true
			}
			best = max(best, v)
		}
		return best, true
	case trigNext:
		best := ""
		for _, v := range values {
			if v != "" && (best == "" || v < best) {
				best = v
			}
		}
		return best, true
	}
	return "", false
}

// journalDate is a date from a journal as it is stored: checked and trimmed (retention.ParseDate). Spaces alone are no
// date, never a blank value (which, for a next review, would remove the trigger).
func journalDate(value string) (string, error) {
	d, err := retention.ParseDate(value)
	if err == nil && d == "" {
		err = fmt.Errorf("%q is not a date", value)
	}
	return d, err
}

// applyTrigger gives trigger name's field the value in effect (ds its current decisions): the trigger is made with
// the defaults if this device has none (unless the value is its removal), a blank next removes it where no file here
// uses it (else said, and kept), and a description or a review period in conflict is left as it is here. Changes
// are recorded as another device's, never written back.
func applyTrigger(ctx context.Context, s *store.Store, name, field string, ds []store.Decision, now time.Time,
	today string) (next.Reason, error) {
	value, conflict := settingEffective(triggerKey(name, field), ds)
	keep := conflict && (field == trigReview || field == trigDescription)
	switch {
	case field == trigFired && value != "":
		d, err := journalDate(value)
		if err != nil {
			return next.Because(fmt.Sprintf("trigger %s not fired here on %s: ", name, value), err), nil
		}
		value = d
	case field == trigNext && value != "":
		d, err := journalDate(value)
		if err != nil {
			return next.Because(fmt.Sprintf("trigger %s's next review not set here to %s: ", name, value), err), nil
		}
		value = d
	case field == trigReview && !keep:
		p, err := store.ReviewPeriod(value)
		if err != nil {
			return next.Because(fmt.Sprintf("trigger %s's review not set here to %s: ", name, value), err), nil
		}
		value = p
	}
	t, err := s.Trigger(ctx, name)
	exists := err == nil
	if err != nil && !errors.Is(err, store.ErrNoTrigger) {
		return next.Reason{}, err
	}
	before, err := s.Latest(ctx)
	if err != nil {
		return next.Reason{}, err
	}
	var problem next.Reason
	switch {
	case field == trigNext && value == "" && !exists:
	case field == trigNext && value == "":
		if t.Files > 0 {
			problem = next.Text(fmt.Sprintf("trigger %s was removed on another device, and is kept here: files here "+
				"use it", name))
		} else if _, err := s.RemoveTrigger(ctx, name, now); err != nil {
			return next.Reason{}, err
		}
	case !exists:
		nt := store.NewTrigger{Name: name}
		switch {
		case keep:
		case field == trigNext:
			nt.NextReview = value
		case field == trigReview:
			nt.Review = value
		case field == trigDescription:
			nt.Description = value
		}
		if _, err := s.AddTrigger(ctx, nt, today, now); err != nil {
			return next.Because(fmt.Sprintf("trigger %s not added here: ", name), err), nil
		}
		if field == trigFired && value != "" {
			if _, err := s.FireTrigger(ctx, name, value, now); err != nil {
				return next.Reason{}, err
			}
		}
	case keep:
	case field == trigFired && value == "" && t.Fired != "":
		if _, err := s.SetTriggerNext(ctx, name, t.NextReview, now); err != nil { // taken back: waits again
			return next.Reason{}, err
		}
	case field == trigFired && value != "":
		if _, err := s.FireTrigger(ctx, name, value, now); err != nil {
			return next.Reason{}, err
		}
	case field == trigNext:
		if _, err := s.JournalTriggerNext(ctx, name, value, now); err != nil {
			return next.Reason{}, err
		}
	case field == trigReview:
		if _, err := s.SetTriggerReview(ctx, name, value, now); err != nil {
			return next.Reason{}, err
		}
	case field == trigDescription:
		if _, err := s.SetTriggerDescription(ctx, name, value, now); err != nil {
			return next.Reason{}, err
		}
	}
	return problem, markJournal(ctx, s, before)
}

// markJournal records that what this device changed since before applied another device's decisions: the trigger,
// policy changes and reviews made, never written to this device's journal again.
func markJournal(ctx context.Context, s *store.Store, before store.PublishCursors) error {
	if err := s.MarkTriggerChangesJournal(ctx, before.TriggerChanges); err != nil {
		return err
	}
	if err := s.MarkPolicyChangesJournal(ctx, before.PolicyChanges); err != nil {
		return err
	}
	return s.MarkReviewsJournal(ctx, before.Reviews)
}

// triggerHeld is the value this device holds for trigger name's field once a setting is applied: what it last took
// in, so a value kept here (a removal refused, a description in conflict) is never written back as its own decision.
func triggerHeld(ctx context.Context, s *store.Store, name, field string) (string, error) {
	t, err := s.Trigger(ctx, name)
	if errors.Is(err, store.ErrNoTrigger) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	switch field {
	case trigFired:
		return t.Fired, nil
	case trigNext:
		return t.NextReview, nil
	case trigReview:
		return t.Review, nil
	}
	return t.Description, nil
}

// publishTriggerMoves adds a trigger-move line to pb for each trigger moved on this device that sd's journal holds
// (cur): a trigger is written only where it is used.
func (pb *pub) publishTriggerMoves(ctx context.Context, s *store.Store, moves []store.TriggerEvent,
	now time.Time) error {
	if len(moves) == 0 {
		return nil
	}
	cur, err := s.CurrentByKey(ctx, pb.sd.ID, store.SettingsFID)
	if err != nil {
		return err
	}
	for _, m := range moves {
		if _, ok := cur[triggerKey(m.Trigger, trigNext)]; !ok {
			continue
		}
		raw, err := pb.w.Add(KindTriggerMove, TriggerMoveBody{From: m.Trigger, To: m.New}, now)
		if err != nil {
			return err
		}
		pb.addLine(raw, pb.w.Last())
	}
	return nil
}

// applyTriggerMove applies a trigger-move line as it is read: the trigger, if this device has it, is moved (renamed,
// or merged into the other), recorded as another device's change. It returns a problem for the person.
func applyTriggerMove(ctx context.Context, s *store.Store, l journal.Line, name func(string) string,
	now time.Time) (next.Reason, error) {
	var b TriggerMoveBody
	if l.Body(&b) != nil {
		return next.Reason{}, nil
	}
	from, err1 := store.TriggerName(b.From)
	to, err2 := store.TriggerName(b.To)
	if err1 != nil || err2 != nil {
		return next.Reason{}, nil
	}
	if _, err := s.Trigger(ctx, from); errors.Is(err, store.ErrNoTrigger) {
		return next.Reason{}, nil // moved here already, or never here
	} else if err != nil {
		return next.Reason{}, err
	}
	before, err := s.Latest(ctx)
	if err != nil {
		return next.Reason{}, err
	}
	if _, err := s.MoveTrigger(ctx, from, to, now); err != nil {
		return next.Because(fmt.Sprintf("%s moved trigger %s to %s: not done here: ", name(l.Dev), from, to), err), nil
	}
	return next.Reason{}, markJournal(ctx, s, before)
}

// TriggerSide is one device's value of a trigger's field the devices disagree on (docs/design/triggers.md, Sharing).
type TriggerSide struct {
	Device string // the device's name, or its ID when not known
	Value  string
}

// TriggerDisagreement returns, for trigger name's description and review period, each device's value where the
// devices sharing it disagree (each keeps using its own), by field, by device name; none when they agree.
func TriggerDisagreement(ctx context.Context, s *store.Store, name string) (map[string][]TriggerSide, error) {
	sds, err := s.SyncedDirs(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]TriggerSide{}
	for _, field := range []string{trigDescription, trigReview} {
		var sides []TriggerSide
		values := map[string]bool{}
		for _, sd := range sds {
			ds, err := s.CurrentDecisions(ctx, sd.ID, store.SettingsFID, triggerKey(name, field))
			if err != nil {
				return nil, err
			}
			for _, d := range ds {
				side := TriggerSide{Device: deviceName(ctx, s, d.Dev), Value: d.Value}
				if !slices.Contains(sides, side) {
					sides = append(sides, side)
					values[d.Value] = true
				}
			}
		}
		if len(values) > 1 {
			slices.SortFunc(sides, func(a, b TriggerSide) int { return strings.Compare(a.Device, b.Device) })
			out[field] = sides
		}
	}
	return out, nil
}

// TriggerShared returns the joined synced directories trigger name is shared through: those whose journal holds it,
// or where a file uses it (written by this run's end); a change to it applies on the devices sharing them too.
func TriggerShared(ctx context.Context, s *store.Store, name string) ([]store.SyncedDir, error) {
	dirs, err := joinedDirs(ctx, s)
	if err != nil || len(dirs) == 0 {
		return nil, err
	}
	files, err := s.TriggerFiles(ctx, name, retention.Today(time.Now()))
	if err != nil {
		return nil, err
	}
	var out []store.SyncedDir
	for _, sd := range dirs {
		ds, err := s.CurrentDecisions(ctx, sd.ID, store.SettingsFID, triggerKey(name, trigNext))
		if err != nil {
			return nil, err
		}
		in := len(ds) > 0 || slices.ContainsFunc(files, func(f store.FileItem) bool {
			return f.RootPath == sd.RootPath && sd.Contains(sd.RootID, f.Path)
		})
		if in {
			out = append(out, sd)
		}
	}
	return out, nil
}
