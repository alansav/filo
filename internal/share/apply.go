package share

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// fileDecisions reads the file decision lines among lines (of trusted devices, cut at any retirement) into ch:
// each kept with the lines it replaces. A line that does not check is refused (a problem), never applied.
func fileDecisions(lines []journal.Line, syncedID int64, name func(dev string) string,
	ch *store.SyncedChange) []next.Reason {
	var problems []next.Reason
	for _, l := range lines {
		if !IsFileKind(l.Kind) {
			continue
		}
		d, refs, err := readDecision(syncedID, l)
		if err != nil {
			problems = append(problems, next.Because(fmt.Sprintf("line %d of %s's journal is not applied: ", l.Seq,
				name(l.Dev)), err))
			continue
		}
		d.Decided = l.Time
		ch.Decisions = append(ch.Decisions, d)
		ch.Replaces = append(ch.Replaces, refs)
	}
	return problems
}

// applyDecisions applies the current decisions of synced directory sd not applied yet: for each file and thing
// decided, the file is found (by its shared ID, or the first time by content and path: store.MatchFile, never a
// guess) and given the value in effect, or the safe one in a conflict. A date, a retention or a trigger cell applies
// only to the content it was decided on: until that content is here, it waits (an expectation), and so does a
// decision whose file is not found yet. Applied changes are recorded with command "journal", so they are never written to this
// device's journal again. A decision about a file Filo deleted here is done with. It returns how many decisions wait
// (their file not found yet, missing, or its content not the one decided on), and the problems met.
func applyDecisions(ctx context.Context, s *store.Store, sd store.SyncedDir, now time.Time) (int, []next.Reason, error) {
	waiting, problems, again, err := applyOnce(ctx, s, sd, now)
	if err == nil && again {
		// A fact gave a shared ID another file here: its decisions apply to it now, not on the next run.
		var more []next.Reason
		waiting, more, _, err = applyOnce(ctx, s, sd, now)
		problems = append(problems, more...)
	}
	return waiting, problems, err
}

func applyOnce(ctx context.Context, s *store.Store, sd store.SyncedDir, now time.Time) (int, []next.Reason, bool, error) {
	again := false
	waiting, problems, err := applyGroups(ctx, s, sd, now, &again)
	return waiting, problems, again, err
}

func applyGroups(ctx context.Context, s *store.Store, sd store.SyncedDir, now time.Time, again *bool) (int, []next.Reason,
	error) {
	un, err := s.Unapplied(ctx, sd.ID)
	if err != nil {
		return 0, nil, err
	}
	type group struct {
		fid, key string
		refs     []store.LineRef
		last     store.Decision
	}
	var groups []*group
	byKey := map[[2]string]*group{}
	for _, d := range un {
		k := [2]string{d.FID, d.Key}
		g, ok := byKey[k]
		if !ok {
			g = &group{fid: d.FID, key: d.Key}
			byKey[k] = g
			groups = append(groups, g)
		}
		g.refs = append(g.refs, store.LineRef{Dev: d.Dev, Seq: d.Seq})
		g.last = d
	}
	// A question comes after the settings, so a rule that arrives with it is here to wait for (a device writes its
	// questions before its settings). A trigger's next review, its removal when blank, comes after the file
	// decisions: the files here forget the trigger through their own decisions first, so it is removed where no file
	// uses it (docs/design/triggers.md).
	slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Compare(applyRank(a.key), applyRank(b.key)) })
	waiting := 0
	var problems []next.Reason
	today := retention.Today(now)
	var me store.Device
	for _, g := range groups {
		if g.fid == store.SettingsFID {
			if me.ID == "" {
				if me, err = s.Device(ctx); err != nil {
					return waiting, problems, err
				}
			}
			cur, err := s.CurrentDecisions(ctx, sd.ID, g.fid, g.key)
			if err != nil {
				return waiting, problems, err
			}
			done, problem, err := applySetting(ctx, s, me, sd, g.key, cur, now, today)
			if err != nil {
				return waiting, problems, err
			}
			// A filing rule's fields each rebuild the whole rule, and so say the same once each: said once.
			if problem != (next.Reason{}) && !slices.ContainsFunc(problems, func(p next.Reason) bool {
				return p.Text == problem.Text
			}) {
				problems = append(problems, problem)
			}
			if !done {
				waiting += len(g.refs)
				continue
			}
			if err := s.MarkApplied(ctx, sd.ID, g.refs); err != nil {
				return waiting, problems, err
			}
			continue
		}
		if strings.HasPrefix(g.key, "fact:") {
			cur, err := s.CurrentDecisions(ctx, sd.ID, g.fid, g.key)
			if err != nil {
				return waiting, problems, err
			}
			done, err := applyFact(ctx, s, sd, g.fid, g.key, cur, now, again)
			if err != nil {
				return waiting, problems, err
			}
			if done {
				if err := s.MarkApplied(ctx, sd.ID, g.refs); err != nil {
					return waiting, problems, err
				}
			}
			continue // a fact waiting is not a decision waiting
		}
		fileID, other, err := matchShared(ctx, s, sd, g.fid, g.last)
		if err != nil {
			return waiting, problems, err
		}
		if other {
			// Found by content and path, but the file is another shared ID's here: never two, so never applied.
			problems = append(problems, next.Text(fmt.Sprintf("%s: a decision names it by another shared ID than this "+
				"device's: not applied (decide it again to settle it)", g.last.Path)))
			if err := s.MarkApplied(ctx, sd.ID, g.refs); err != nil {
				return waiting, problems, err
			}
			continue
		}
		if fileID == 0 {
			waiting += len(g.refs)
			continue
		}
		cur, err := s.CurrentDecisions(ctx, sd.ID, g.fid, g.key)
		if err != nil {
			return waiting, problems, err
		}
		v, ok, err := s.Values(ctx, fileID)
		if err != nil {
			return waiting, problems, err
		}
		if !ok || v.Deleted {
			// Deleted here by Filo: nothing to apply to, ever (a copy restored later is a new file).
			if err := s.MarkApplied(ctx, sd.ID, g.refs); err != nil {
				return waiting, problems, err
			}
			continue
		}
		if !v.Present {
			waiting += len(g.refs) // missing now: applied if it comes back
			continue
		}
		done, problem, err := applyOne(ctx, s, fileID, g.key, cur, v, now, today)
		if err != nil {
			return waiting, problems, err
		}
		if problem != (next.Reason{}) {
			problems = append(problems, problem)
		}
		if !done {
			waiting += len(g.refs)
			continue
		}
		if err := s.MarkApplied(ctx, sd.ID, g.refs); err != nil {
			return waiting, problems, err
		}
	}
	return waiting, problems, nil
}

// matchShared returns the file a shared ID is here, matching it the first time from decision d's content and path
// (0: not found, or not one); the bool is true when the file found has another shared ID here already.
func matchShared(ctx context.Context, s *store.Store, sd store.SyncedDir, fid string,
	d store.Decision) (int64, bool, error) {
	fileID, _, err := s.SharedFile(ctx, sd.ID, fid)
	if err != nil || fileID != 0 {
		return fileID, false, err
	}
	fileID, err = s.MatchFile(ctx, sd, d.Hash, d.Path)
	if err != nil || fileID == 0 {
		return 0, false, err
	}
	if other, err := s.SharedID(ctx, sd.ID, fileID); err != nil || other != "" {
		return 0, other != "", err // never two shared IDs for one file
	}
	_, err = s.ApplySynced(ctx, store.SyncedChange{SyncedID: sd.ID, Shared: map[string]int64{fid: fileID}})
	if err != nil {
		return 0, false, err
	}
	return fileID, false, nil
}

// applyOne gives file fileID (values v) the value in effect for key from its current decisions. It reports whether
// the decisions are applied (false: they wait for their content), and a problem for the person.
func applyOne(ctx context.Context, s *store.Store, fileID int64, key string, cur []store.Decision,
	v store.FileValues, now time.Time, today string) (bool, next.Reason, error) {
	// retKeep is the file's end with date, retention ret and cover c: a file with no end (a period, and a cover with none) has none yet, so it is the latest, as forever is.
	retKeep := func(date, ret string, c covers.Cover) string {
		if ret == "" {
			return ""
		}
		if store.IsPolicyRef(ret) {
			p, err := s.Policy(ctx, ret)
			if err != nil || p.Value == "" {
				return ""
			}
			ret = p.Value
		}
		if c.Open() && store.IsPeriod(ret) {
			return store.Forever
		}
		u, err := store.KeepUntilCovered(date, c.To, ret)
		if err != nil {
			return ""
		}
		return u
	}
	keepUntil := func(k, value string) string {
		switch k {
		case keyDate:
			return retKeep(value, v.Retention, v.Covers)
		case keyTrigger:
			// The file's end with this cell: a waiting trigger (or one not here yet) ends nothing, so latest.
			name, after, err := store.ParseTriggerCell(value)
			if err != nil {
				return ""
			}
			t, err := s.Trigger(ctx, name)
			if err != nil || t.Fired == "" {
				return store.Forever
			}
			return store.WithTrigger(retKeep(v.FileDate, v.Retention, v.Covers), t.Fired, after)
		}
		return retKeep(v.FileDate, value, v.Covers)
	}
	value, _ := effective(key, cur, keepUntil)
	if field, ok := strings.CutPrefix(key, keyQuestionPrefix); ok {
		// Whatever its content now: a question follows the file, as a tag does. Its rule not here yet: it waits.
		done, err := s.JournalFilingQuestion(ctx, fileID, field, value, now)
		return done, next.Reason{}, err
	}
	if strings.HasPrefix(key, keyTagPrefix) {
		var t tags.Tag
		for _, d := range cur {
			if tg, err := tagOf(d); err == nil {
				t = tg
				if d.Value != "" {
					break
				}
			}
		}
		if t.Value == "" && t.Key == "" {
			return true, next.Reason{}, nil
		}
		if value != "" {
			if tg, err := tags.Parse(value); err == nil {
				t = tg
			}
		}
		_, err := s.JournalTag(ctx, fileID, t, value != "", now)
		return err == nil, next.Reason{}, err
	}
	// A date, a retention, a trigger cell or a cover: only on the content it was decided on.
	matches := false
	for _, d := range cur {
		matches = matches || d.Hash == v.Hash
	}
	if !matches || v.Hash == "" {
		return false, next.Reason{}, nil
	}
	sv := store.SetValues{}
	switch key {
	case keyDate:
		if value == v.FileDate {
			return true, next.Reason{}, nil
		}
		sv.FileDate, sv.SetFileDate = value, true
	case keyRetention:
		if value == v.Retention {
			return true, next.Reason{}, nil
		}
		sv.Retention, sv.SetRetention = value, true
	case keyTrigger:
		if value == v.Trigger {
			return true, next.Reason{}, nil
		}
		name, after, err := store.ParseTriggerCell(value)
		if err != nil {
			return true, next.Reason{}, nil // checked when read: not one
		}
		sv.Trigger, sv.TriggerAfter, sv.SetTrigger = name, after, true
	case keyCovers:
		if value == v.Covers.String() {
			return true, next.Reason{}, nil
		}
		c, err := covers.Parse(value)
		if value != "" && err != nil {
			return true, next.Reason{}, nil // checked when read: not one
		}
		sv.Covers, sv.SetCovers = c, true
	default:
		return true, next.Reason{}, nil
	}
	res, err := s.SetFiles(ctx, []int64{fileID}, sv, now, today, store.SetOptions{Command: store.CommandJournal,
		Confirm: func(store.SetResult) bool { return true }})
	if err != nil {
		return false, next.Reason{}, err
	}
	if len(res.Refusals) > 0 {
		return false, res.Refusals[0].Reason.Prefix(fmt.Sprintf("%s: %s %s not applied yet: ", res.Refusals[0].Path,
			key, value)), nil
	}
	return true, next.Reason{}, nil
}

// tagOf is the tag a tag decision is about, from its key: "tag:" key ":" folded value. The spelling comes from the
// value when it is added.
func tagOf(d store.Decision) (tags.Tag, error) {
	if d.Value != "" {
		return tags.Parse(d.Value)
	}
	rest := strings.TrimPrefix(d.Key, keyTagPrefix)
	k, folded, ok := strings.Cut(rest, ":")
	if !ok {
		return tags.Tag{}, fmt.Errorf("not a tag's key: %s", d.Key)
	}
	return tags.Tag{Key: k, Value: folded}, nil
}

// applyRank orders the keys applyGroups applies: a question's after the others, a trigger's next review last.
func applyRank(key string) int {
	if _, field, ok := parseTriggerKey(key); ok && field == trigNext {
		return 2
	}
	if strings.HasPrefix(key, keyQuestionPrefix) {
		return 1
	}
	return 0
}
