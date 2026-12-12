package share

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tagindex"
	"github.com/alansav/filo/internal/tags"
)

// The decisions that are not about one file (docs/design/sharing.md, What is shared):
// policies and tag key definitions (global: in every synced directory's journal), triggers (global, written where a
// file uses one: triggers.go), the rules inside a synced directory, the directories
// excluded from duplicates, the contents always kept, the sets of records, and the tag indexes. Each
// is one key with a value; a line of kind "setting" decides one, naming what it replaces, like a file decision. What
// this device holds is compared with what is in effect, and a difference is written (the value "" for gone). A
// policy moved (renamed, or merged into another) is a fact, "policy-move", applied as it is read.
const (
	KindSetting    = "setting"
	KindPolicyMove = "policy-move"
)

// Key prefixes of the settings.
const (
	keyPolicy   = "policy:"   // policy:NAME, its value ("-" for none yet)
	keyRule     = "rule:"     // rule:DIR//PATTERN (lower case), "POLICY PATTERN"
	keyExcluded = "excluded:" // excluded:DIR ("" for the whole synced directory), "1"
	keyAlways   = "always:"   // always:HASH, "1"
	keyRecords  = "records:"  // records:HASH, its records' paths, one a line, sorted
	keyIndex    = "index:"    // index:DIR//NAME, "1" (kept; schema 17's writer's ID or "-" reads as kept)
	// A tag key's definition, each part its own setting: its type ("set " before it when the person set it), once
	// or several, and each allowed value of a list (tagkeyvalue:KEY//FOLDED, the value as spelled).
	keyTagKey     = "tagkey:"
	keyTagSeveral = "tagkeyseveral:"
	keyTagValue   = "tagkeyvalue:"
)

// Values of a tag key's settings.
const (
	setPrefix = "set "
	once      = "once"
	several   = "several"
)

// global reports whether setting key is the same in every synced directory, seen once for all of them: a policy and
// a tag key's definition (written in each one's journal), and a trigger (written where a file uses it).
func global(key string) bool {
	return strings.HasPrefix(key, keyPolicy) || strings.HasPrefix(key, keyTagKey) ||
		strings.HasPrefix(key, keyTagSeveral) || strings.HasPrefix(key, keyTagValue) ||
		strings.HasPrefix(key, keyTriggerPrefix)
}

// seenID is the ID setting key is seen under: 0 for a global one, else synced directory id's.
func seenID(key string, id int64) int64 {
	if global(key) {
		return 0
	}
	return id
}

// tagKeySettings is the settings of the tag key definitions here.
func tagKeySettings(ctx context.Context, s *store.Store, local map[string]string) error {
	keys, err := s.TagKeys(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		v := string(k.Type)
		if k.Set {
			v = setPrefix + v
		}
		local[keyTagKey+k.Key] = v
		local[keyTagSeveral+k.Key] = once
		if k.Several {
			local[keyTagSeveral+k.Key] = several
		}
		for _, a := range k.Allowed {
			local[keyTagValue+k.Key+"//"+tags.Fold(a)] = a
		}
	}
	return nil
}

// noValue is a policy's value when it has none yet: "" means the policy is gone.
const noValue = "-"

// SettingBody is a setting line's body.
type SettingBody struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Replaces []Ref  `json:"replaces"`
}

// PolicyMoveBody is a policy-move line's: the policy and the one it was moved to (a new name, or another policy).
type PolicyMoveBody struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// relIn is p (relative to sd's root) relative to sd's top, and whether it is inside sd.
func relIn(sd store.SyncedDir, rootID int64, p string) (string, bool) {
	if !sd.Contains(rootID, p) {
		return "", false
	}
	return strings.TrimPrefix(strings.TrimPrefix(p, sd.Dir), "/"), true
}

// localSettings is what this device holds for synced directory sd, by key. holds says, for a key not in local,
// whether that is a removal of this device's to write (a content always kept with no copy inside sd is not gone, nor
// an index another device writes that this one forgot).
func localSettings(ctx context.Context, s *store.Store, me store.Device, sd store.SyncedDir) (map[string]string,
	func(key, seen string, me store.Device) bool, error) {
	local := map[string]string{}
	pols, err := s.Policies(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range pols {
		v := p.Value
		if v == "" {
			v = noValue
		}
		local[keyPolicy+p.Name] = v
	}
	if err := tagKeySettings(ctx, s, local); err != nil {
		return nil, nil, err
	}
	rules, err := s.Rules(ctx, sd.RootID, sd.Dir)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rules {
		if rel, ok := relIn(sd, r.RootID, r.Dir); ok {
			local[keyRule+rel+"//"+strings.ToLower(r.Pattern)] = r.Policy + " " + r.Pattern
		}
	}
	ex, err := s.ExcludedDirs(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range ex {
		if d.RootID != sd.RootID {
			continue
		}
		if rel, ok := relIn(sd, d.RootID, d.Path); ok {
			local[keyExcluded+rel] = "1"
		} else if d.Path == "" || strings.HasPrefix(sd.Dir, d.Path+"/") {
			local[keyExcluded] = "1" // excluded above: the whole synced directory is
		}
	}
	always, err := s.AlwaysHashes(ctx)
	if err != nil {
		return nil, nil, err
	}
	alwaysAll := map[string]bool{}
	for _, h := range always {
		alwaysAll[h] = true
	}
	files, err := s.Files(ctx, retention.Today(time.Now()), store.Filter{RootID: sd.RootID, Scope: sd.Dir})
	if err != nil {
		return nil, nil, err
	}
	cur, err := s.CurrentByKey(ctx, sd.ID, store.SettingsFID)
	if err != nil {
		return nil, nil, err
	}
	var inSD []store.FileItem
	for _, f := range files {
		if _, ok := relIn(sd, sd.RootID, f.Path); ok {
			inSD = append(inSD, f)
		}
	}
	triggerHolds, err := triggerSettings(ctx, s, inSD, cur, local)
	if err != nil {
		return nil, nil, err
	}
	rel := map[int64]string{}
	for _, f := range files {
		if r, ok := relIn(sd, sd.RootID, f.Path); ok {
			rel[f.FileID] = r
			if alwaysAll[f.Hash] {
				local[keyAlways+f.Hash] = "1"
			}
		}
	}
	members, err := s.RecordMembers(ctx)
	if err != nil {
		return nil, nil, err
	}
	sets := map[string][]string{}
	recordHashes := map[string]bool{}
	for _, m := range members {
		recordHashes[m.Hash] = true
		if r, ok := rel[m.FileID]; ok {
			sets[m.Hash] = append(sets[m.Hash], r)
		}
	}
	for h, paths := range sets {
		if len(paths) > 1 {
			sort.Strings(paths)
			local[keyRecords+h] = strings.Join(paths, "\n")
		}
	}
	ixs, err := s.TagIndexes(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, ix := range ixs {
		if r, ok := relIn(sd, ix.RootID, ix.Dir); ok && ix.RemovedBy == "" { // one removed elsewhere is not held
			local[keyIndex+r+"//"+ix.Name] = indexKept
		}
	}
	ruleHolds, err := ruleSettings(ctx, s, sd, local)
	if err != nil {
		return nil, nil, err
	}
	holds := func(key, seen string, me store.Device) bool {
		switch {
		case isRuleSetting(key):
			return ruleHolds(key)
		case strings.HasPrefix(key, keyTriggerPrefix):
			return triggerHolds(key)
		case strings.HasPrefix(key, keyAlways):
			return !alwaysAll[strings.TrimPrefix(key, keyAlways)]
		case strings.HasPrefix(key, keyRecords):
			return !recordHashes[strings.TrimPrefix(key, keyRecords)]
		case strings.HasPrefix(key, keyIndex) && seen != "" && seen != indexKept:
			// Last seen before schema 21, as the ID of the one device that wrote it: then a device that did not
			// write an index only forgot it, for itself. That forget stays here, never a removal for all.
			return seen == me.ID
		}
		return true
	}
	return local, holds, nil
}

// publishSettings adds to pb a setting line for each key whose value here differs from what is in effect: a value
// this device holds, or "" for one it no longer holds. A key with a decision not applied here yet is left alone, so
// what another device decided is never answered with what this device held before it.
func (pb *pub) publishSettings(ctx context.Context, s *store.Store, me store.Device, now time.Time) error {
	local, holds, err := localSettings(ctx, s, me, pb.sd)
	if err != nil {
		return err
	}
	cur, err := s.CurrentByKey(ctx, pb.sd.ID, store.SettingsFID)
	if err != nil {
		return err
	}
	keys := map[string]bool{}
	for k := range local {
		keys[k] = true
	}
	for k := range cur {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	seenDir, err := s.Seen(ctx, pb.sd.ID)
	if err != nil {
		return err
	}
	seenGlobal, err := s.Seen(ctx, 0)
	if err != nil {
		return err
	}
	for _, k := range sorted {
		value, have := local[k]
		ds := cur[k]
		seenAll := seenDir
		if global(k) {
			seenAll = seenGlobal // what was seen in any synced directory
		}
		seen, wasSeen := seenAll[k]
		if !have && !holds(k, seen, me) {
			continue
		}
		waiting := false
		var refs []Ref
		var replaces []store.LineRef
		same := len(ds) > 0
		for _, d := range ds {
			same = same && sameSetting(k, d.Value, value)
			waiting = waiting || !d.Applied
			refs = append(refs, Ref{Dev: d.Dev, Seq: d.Seq})
			replaces = append(replaces, store.LineRef{Dev: d.Dev, Seq: d.Seq})
		}
		if strings.HasPrefix(k, keyIndex) && have && wasSeen && seen != value && sameSetting(k, seen, value) {
			// Kept here, last seen as schema 17's writer's ID: seen as kept from now on, so a removal here later is
			// this device's to share (holds).
			pb.seen = append(pb.seen, seenValue{pb.sd.ID, k, value})
		}
		// A trigger new to this journal (a file here uses it now) is written even if seen in another one.
		firstHere := strings.HasPrefix(k, keyTriggerPrefix) && have && len(ds) == 0 && value != ""
		switch {
		case waiting && !pb.seeding:
			continue // another device's decision, not applied here yet (seeding compares with it all the same)
		case wasSeen && sameSetting(k, seen, value) && !firstHere:
			continue // what this device last wrote or took in: no change of its own (a conflict's safe side too)
		case !wasSeen && (same || (len(ds) == 0 && value == "")):
			continue
		}
		if pb.seeding {
			if value == "" {
				continue // nothing held is not a decision
			}
			replaces = ownRefs(replaces, pb.ju.Dev) // held before sharing: against another device's, a conflict
			refs = refs[:0]
			for _, r := range replaces {
				refs = append(refs, Ref{Dev: r.Dev, Seq: r.Seq})
			}
		}
		raw, err := pb.w.Add(settingKind(k), SettingBody{Key: k, Value: value, Replaces: refs}, now)
		if err != nil {
			return err
		}
		l := pb.w.Last()
		pb.addLine(raw, l)
		pb.ch.Decisions = append(pb.ch.Decisions, store.Decision{Dev: l.Dev, Seq: l.Seq, FID: store.SettingsFID,
			Key: k, Value: value, Decided: l.Time, Current: true, Applied: true})
		pb.ch.Replaces = append(pb.ch.Replaces, replaces)
		pb.seen = append(pb.seen, seenValue{seenID(k, pb.sd.ID), k, value})
	}
	return nil
}

// seenValue is a setting value to record as seen once what pb writes is committed.
type seenValue struct {
	id         int64
	key, value string
}

// sameSetting reports whether two values of setting key are one: a rule's pattern in any case, any two values of a
// tag index that keep it, and an allowed value of a tag key spelled in any case.
func sameSetting(key, a, b string) bool {
	switch {
	case strings.HasPrefix(key, keyRule):
		return strings.EqualFold(a, b)
	case strings.HasPrefix(key, keyIndex):
		return (a == "") == (b == "")
	case strings.HasPrefix(key, keyTagValue):
		return tags.Fold(a) == tags.Fold(b) // spelled otherwise, one value
	}
	return a == b
}

// indexKept is a tag index's setting value while it is kept: every device writes it (docs/design/tag-index-pages.md, "A
// tag index in a synced directory"). Before, the value was the ID of the one device that wrote it ("-" in a conflict):
// any value but "" still reads as kept (sameSetting, settingEffective).
const indexKept = "1"

// publishMoves adds a policy-move line to pb for each policy moved on this device.
func (pb *pub) publishMoves(moves []store.PolicyEvent, now time.Time) error {
	for _, m := range moves {
		raw, err := pb.w.Add(KindPolicyMove, PolicyMoveBody{From: m.Policy, To: m.New}, now)
		if err != nil {
			return err
		}
		pb.addLine(raw, pb.w.Last())
	}
	return nil
}

// settingDecisions reads the setting lines among lines (of trusted devices) into ch, and applies the policy-move
// lines at once (a move is a fact, in the order it was made). It returns the problems met.
func settingDecisions(ctx context.Context, s *store.Store, lines []journal.Line, name func(string) string,
	ch *store.SyncedChange, now time.Time, applyMoves bool) ([]next.Reason, error) {
	var problems []next.Reason
	for _, l := range lines {
		switch l.Kind {
		case KindSetting, KindRuleSetting:
			var b SettingBody
			if err := l.Body(&b); err != nil || !validSettingKey(b.Key) || settingKind(b.Key) != l.Kind {
				problems = append(problems, next.Text(fmt.Sprintf("line %d of %s's journal is not applied: not a setting",
					l.Seq, name(l.Dev))))
				continue
			}
			var refs []store.LineRef
			for _, r := range b.Replaces {
				refs = append(refs, store.LineRef{Dev: r.Dev, Seq: r.Seq})
			}
			ch.Decisions = append(ch.Decisions, store.Decision{Dev: l.Dev, Seq: l.Seq, FID: store.SettingsFID,
				Key: b.Key, Value: b.Value, Decided: l.Time, Current: true})
			ch.Replaces = append(ch.Replaces, refs)
		case KindTriggerMove:
			if !applyMoves {
				continue // at a join, history, as a policy's moves
			}
			problem, err := applyTriggerMove(ctx, s, l, name, now)
			if err != nil {
				return problems, err
			}
			if problem != (next.Reason{}) {
				problems = append(problems, problem)
			}
		case KindPolicyMove:
			var b PolicyMoveBody
			if !applyMoves || l.Body(&b) != nil {
				continue // at a join, a journal's old moves are history: what is in effect comes as settings
			}
			from, err1 := store.PolicyName(b.From)
			to, err2 := store.PolicyName(b.To)
			if err1 != nil || err2 != nil {
				continue
			}
			if _, err := s.Policy(ctx, from); errors.Is(err, store.ErrNoPolicy) {
				continue // moved here already, or never here
			} else if err != nil {
				return problems, err
			}
			before, err := s.Latest(ctx)
			if err != nil {
				return problems, err
			}
			if _, err := s.MovePolicy(ctx, from, to, now); err != nil {
				problems = append(problems, next.Because(fmt.Sprintf("%s moved policy %s to %s: not done here: ", name(l.Dev),
					from, to), err))
				continue
			}
			if err := markJournal(ctx, s, before); err != nil {
				return problems, err
			}
		}
	}
	return problems, nil
}

func validSettingKey(k string) bool {
	if len(k) > journal.MaxPath {
		return false
	}
	// A directory in a key is relative to the synced directory's top: checked as a line's path ("" for the top).
	dirOK := func(rel string) bool { return rel == "" || journal.CheckPath(rel) == nil }
	switch {
	case isRuleSetting(k):
		return validRuleSettingKey(k)
	case strings.HasPrefix(k, keyTriggerPrefix):
		_, _, ok := parseTriggerKey(k)
		return ok
	case strings.HasPrefix(k, keyPolicy):
		_, err := store.PolicyName(strings.TrimPrefix(k, keyPolicy))
		return err == nil
	case strings.HasPrefix(k, keyRule):
		rel, pattern, ok := strings.Cut(strings.TrimPrefix(k, keyRule), "//")
		return ok && pattern != "" && dirOK(rel)
	case strings.HasPrefix(k, keyExcluded):
		return dirOK(strings.TrimPrefix(k, keyExcluded))
	case strings.HasPrefix(k, keyIndex):
		rel, name, ok := strings.Cut(strings.TrimPrefix(k, keyIndex), "//")
		return ok && store.ValidIndexName(name) && dirOK(rel)
	case strings.HasPrefix(k, keyAlways), strings.HasPrefix(k, keyRecords):
		return true
	case strings.HasPrefix(k, keyTagKey):
		return tags.ValidKey(strings.TrimPrefix(k, keyTagKey))
	case strings.HasPrefix(k, keyTagSeveral):
		return tags.ValidKey(strings.TrimPrefix(k, keyTagSeveral))
	case strings.HasPrefix(k, keyTagValue):
		key, folded, ok := strings.Cut(strings.TrimPrefix(k, keyTagValue), "//")
		t, err := tags.Parse(key + ":" + folded)
		return ok && err == nil && t.Key == key && t.Folded() == folded
	}
	return false
}

// settingEffective is the value in effect for a setting from its current decisions: the one they share, or in a
// conflict the safe one: a policy with no value (its files never deletable) over forever over the latest keep-until,
// and a policy kept over gone; no rule (new files stay undated); excluded, always, records and a tag index kept; a
// tag key's definition kept, unknown when the devices disagree on its type (set when either set it, if they agree),
// several over once, and an allowed value kept.
func settingEffective(key string, ds []store.Decision) (string, bool) {
	if len(ds) == 0 {
		return "", false
	}
	values := []string{}
	for _, d := range ds {
		v := d.Value
		if strings.HasPrefix(key, keyIndex) && v != "" {
			v = indexKept // the writer's ID schema 17 wrote, or "-", is kept
		}
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	if len(values) == 1 {
		return values[0], false
	}
	switch {
	case strings.HasPrefix(key, keyTriggerPrefix):
		_, field, _ := parseTriggerKey(key)
		v, _ := triggerEffective(field, values) // a description or a review period: none, each device keeps its own
		return v, true
	case strings.HasPrefix(key, keyPolicy):
		best, bestUntil := "", ""
		for _, v := range values {
			switch {
			case v == "":
			case v == noValue:
				return noValue, true
			default:
				u, err := store.KeepUntil("2000-01-01", v)
				if err != nil {
					return noValue, true
				}
				if best == "" || later(u, bestUntil) {
					best, bestUntil = v, u
				}
			}
		}
		return best, true
	case strings.HasPrefix(key, keyRule):
		return "", true
	case strings.HasPrefix(key, keyTagKey):
		typ, set := "", false
		for _, v := range values {
			if v == "" {
				continue
			}
			t := strings.TrimPrefix(v, setPrefix)
			set = set || t != v
			if typ != "" && typ != t {
				return string(tags.TypeUnknown), true
			}
			typ = t
		}
		if set {
			return setPrefix + typ, true
		}
		return typ, true
	case strings.HasPrefix(key, keyTagSeveral):
		if slices.Contains(values, several) {
			return several, true
		}
	}
	for _, v := range values { // excluded, always, records, a tag index: kept
		if v != "" {
			return v, true
		}
	}
	return "", true
}

// applySetting gives this device the value in effect for a setting of synced directory sd. It reports whether it is
// applied (false: it waits, as records whose files are not all here yet), and a problem for the person.
func applySetting(ctx context.Context, s *store.Store, me store.Device, sd store.SyncedDir, key string,
	ds []store.Decision, now time.Time, today string) (bool, next.Reason, error) {
	if _, _, ok := store.ParseFilingSettingKey(key); ok {
		problem, err := applyRuleSetting(ctx, s, sd, key, ds, now) // records what it holds as seen itself
		return err == nil, problem, err
	}
	done, problem, err := applySettingValue(ctx, s, me, sd, key, ds, now, today)
	if err != nil || !done {
		return done, problem, err
	}
	// What is applied is seen: the value this device holds now, unless it holds another for a reason of its own
	// (excluded above), which is then what it last took in.
	value, _ := settingEffective(key, ds)
	if name, field, ok := parseTriggerKey(key); ok {
		// A trigger's: what this device holds now (a removal refused, a field in conflict kept).
		if value, err = triggerHeld(ctx, s, name, field); err != nil {
			return true, problem, err
		}
	} else if local, _, err := localSettings(ctx, s, me, sd); err == nil {
		if v, ok := local[key]; ok && strings.HasPrefix(key, keyExcluded) {
			value = v
		}
	}
	return true, problem, s.SetSeen(ctx, seenID(key, sd.ID), key, value)
}

func applySettingValue(ctx context.Context, s *store.Store, me store.Device, sd store.SyncedDir, key string,
	ds []store.Decision, now time.Time, today string) (bool, next.Reason, error) {
	value, _ := settingEffective(key, ds)
	switch {
	case strings.HasPrefix(key, keyTriggerPrefix):
		name, field, ok := parseTriggerKey(key)
		if !ok {
			return true, next.Reason{}, nil
		}
		problem, err := applyTrigger(ctx, s, name, field, ds, now, today)
		return err == nil, problem, err
	case isRuleSetting(key):
		problem, err := applyRuleSetting(ctx, s, sd, key, ds, now)
		return err == nil, problem, err
	case strings.HasPrefix(key, keyPolicy):
		return applyPolicy(ctx, s, strings.TrimPrefix(key, keyPolicy), value, now)
	case strings.HasPrefix(key, keyRule):
		rel, pattern, _ := strings.Cut(strings.TrimPrefix(key, keyRule), "//")
		dir := joinDir(sd.Dir, rel)
		policy, spelled, _ := strings.Cut(value, " ")
		if spelled == "" {
			spelled = pattern
		}
		if value == "" {
			_, err := s.RemoveRule(ctx, sd.RootID, dir, spelled)
			if err != nil && !errors.Is(err, store.ErrNoRule) {
				return true, next.Because(fmt.Sprintf("rule %s in %s not removed here: ", spelled, dir), err), nil
			}
			return true, next.Reason{}, nil
		}
		if _, _, err := s.SetRule(ctx, sd.RootID, dir, spelled, policy, now); errors.Is(err, store.ErrNoRule) {
			if _, _, _, err := s.AddRule(ctx, sd.RootID, dir, spelled, policy, today, now); err != nil {
				return true, next.Because(fmt.Sprintf("rule %s in %s not added here: ", spelled, dir), err), nil
			}
			// Its disabled, decided with it, may have been applied before the rule was here.
			off, err := s.CurrentDecisions(ctx, sd.ID, store.SettingsFID, ruleDisabledKey(rel, pattern))
			if err != nil {
				return false, next.Reason{}, err
			}
			if v, _ := settingEffective(ruleDisabledKey(rel, pattern), off); v != "" {
				problem, err := applyRuleDisabled(ctx, s, sd, dir, spelled, true, now)
				return err == nil, problem, err
			}
		} else if err != nil {
			return true, next.Because(fmt.Sprintf("rule %s in %s not set here: ", spelled, dir), err), nil
		}
		return true, next.Reason{}, nil
	case strings.HasPrefix(key, keyExcluded):
		dir := joinDir(sd.Dir, strings.TrimPrefix(key, keyExcluded))
		if value == "" {
			if at, ok, err := s.Exclusion(ctx, sd.RootID, dir); err != nil {
				return false, next.Reason{}, err
			} else if ok && at != dir {
				return true, next.With(fmt.Sprintf("%s was included on another device, and stays excluded here: %s "+
					"is excluded", dir, at), next.IncludeToShare, ""), nil
			}
			_, err := s.Include(ctx, sd.RootID, dir)
			return err == nil, next.Reason{}, err
		}
		if _, ok, err := s.Exclusion(ctx, sd.RootID, dir); err != nil || ok {
			return true, next.Reason{}, err // excluded already, here or above
		}
		_, err := s.Exclude(ctx, sd.RootID, dir, now)
		return err == nil, next.Reason{}, err
	case strings.HasPrefix(key, keyAlways):
		h := strings.TrimPrefix(key, keyAlways)
		if value == "" {
			if outside, err := copyOutside(ctx, s, sd, h); err != nil || outside {
				if err != nil {
					return false, next.Reason{}, err
				}
				return true, next.Text(fmt.Sprintf("a content always kept was taken off on another device, and stays "+
					"always here: this device has copies of it outside %s", sd.Abs())), nil
			}
			return true, next.Reason{}, s.RemoveAlways(ctx, h)
		}
		return true, next.Reason{}, s.AddAlways(ctx, h, now)
	case strings.HasPrefix(key, keyRecords):
		return applyRecords(ctx, s, sd, strings.TrimPrefix(key, keyRecords), value, now, today)
	case strings.HasPrefix(key, keyTagKey):
		return applyTagKey(ctx, s, sd, strings.TrimPrefix(key, keyTagKey), value, now)
	case strings.HasPrefix(key, keyTagSeveral):
		if value == once || value == several {
			_, err := s.JournalKeySeveral(ctx, strings.TrimPrefix(key, keyTagSeveral), value == several, now)
			return err == nil, next.Reason{}, err
		}
		return true, next.Reason{}, nil // "": gone with the definition
	case strings.HasPrefix(key, keyTagValue):
		k, folded, _ := strings.Cut(strings.TrimPrefix(key, keyTagValue), "//")
		v := value
		if v == "" {
			v = folded
		} else if t, err := tags.Parse(k + ":" + v); err != nil || t.Folded() != folded {
			return true, next.Reason{}, nil // not this value: left alone
		}
		_, err := s.JournalKeyValue(ctx, k, v, value != "", now)
		return err == nil, next.Reason{}, err
	case strings.HasPrefix(key, keyIndex):
		rel, name, _ := strings.Cut(strings.TrimPrefix(key, keyIndex), "//")
		remover := ""
		for _, d := range ds {
			if d.Value == "" {
				remover = d.Dev
			}
		}
		return applyIndex(ctx, s, sd, joinDir(sd.Dir, rel), name, value != "", remover, now)
	}
	return true, next.Reason{}, nil
}

func joinDir(top, rel string) string {
	switch {
	case top == "":
		return rel
	case rel == "":
		return top
	}
	return top + "/" + rel
}

// applyPolicy gives policy name the value value ("" gone, noValue none yet): made if missing, set if different,
// removed if gone and no file or rule here uses it (else said, and kept).
func applyPolicy(ctx context.Context, s *store.Store, name, value string, now time.Time) (bool, next.Reason, error) {
	n, err := store.PolicyName(name)
	if err != nil {
		return true, next.Reason{}, nil
	}
	p, err := s.Policy(ctx, n)
	exists := err == nil
	if err != nil && !errors.Is(err, store.ErrNoPolicy) {
		return false, next.Reason{}, err
	}
	v := value
	if v == noValue {
		v = ""
	}
	before, err := s.Latest(ctx)
	if err != nil {
		return false, next.Reason{}, err
	}
	var problem next.Reason
	switch {
	case value == "" && exists:
		if err := s.RemovePolicy(ctx, n, now); errors.Is(err, store.ErrPolicyInUse) {
			problem = next.Text(fmt.Sprintf("policy %s was removed on another device, and is kept here: files or "+
				"rules here use it", n))
		} else if err != nil {
			return false, next.Reason{}, err
		}
	case value == "":
	case !exists:
		if err := s.AddPolicy(ctx, n, v, now); err != nil && !errors.Is(err, store.ErrPolicyExists) {
			return true, next.Because(fmt.Sprintf("policy %s not added here with %s: ", n, v), err), nil
		}
	case p.Value != v:
		if _, err := s.SetPolicy(ctx, n, v, now); err != nil {
			return true, next.Because(fmt.Sprintf("policy %s not set to %s here: ", n, v), err), nil
		}
	}
	return true, problem, markJournal(ctx, s, before)
}

// applyTagKey gives key the type value decided ("" removed, "set " before a type the person set). From the journal a
// definition never touches a tag (docs/design/sharing.md, tag key definitions): a removal deduces the key again from
// its values here, and values here that no longer fit are kept, reported by filo tags.
func applyTagKey(ctx context.Context, s *store.Store, sd store.SyncedDir, key, value string, now time.Time) (bool,
	next.Reason, error) {
	if value == "" {
		_, err := s.JournalRemoveKey(ctx, key, now)
		return err == nil, next.Reason{}, err
	}
	t := strings.TrimPrefix(value, setPrefix)
	switch tags.Type(t) {
	case tags.TypeDate, tags.TypeString, tags.TypeList, tags.TypeUnknown:
	default:
		return true, next.Reason{}, nil // a type this build does not know: left alone
	}
	had, err := hasKeyDefinition(ctx, s, key)
	if err != nil {
		return false, next.Reason{}, err
	}
	if _, err := s.JournalKeyType(ctx, key, tags.Type(t), t != value, now); err != nil {
		return false, next.Reason{}, err
	}
	if had {
		return true, next.Reason{}, nil
	}
	// A definition new here (none, or a stale one replaced) starts once with no allowed value: its several and allowed
	// values in effect are given again, since those settings may have been applied and seen before (to the stale one).
	cur, err := s.CurrentByKey(ctx, sd.ID, store.SettingsFID)
	if err != nil {
		return false, next.Reason{}, err
	}
	for k, ds := range cur {
		switch {
		case k == keyTagSeveral+key, strings.HasPrefix(k, keyTagValue+key+"//"):
			if _, _, err := applySettingValue(ctx, s, store.Device{}, sd, k, ds, now, ""); err != nil {
				return false, next.Reason{}, err
			}
		}
	}
	return true, next.Reason{}, nil
}

// hasKeyDefinition reports whether key has a definition in effect here.
func hasKeyDefinition(ctx context.Context, s *store.Store, key string) (bool, error) {
	keys, err := s.TagKeys(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(keys, func(k store.TagKey) bool { return k.Key == key }), nil
}

// applyRecords keeps the files at paths (relative to sd's top, one a line) with content hash as one set of records,
// or, for "", ends any set of hash inside sd. It waits until every file is here.
func applyRecords(ctx context.Context, s *store.Store, sd store.SyncedDir, hash, value string, now time.Time,
	today string) (bool, next.Reason, error) {
	if value == "" {
		members, err := s.RecordMembers(ctx)
		if err != nil {
			return false, next.Reason{}, err
		}
		// Only a set all inside sd ends: one with records elsewhere is this device's own, not the synced directory's.
		var ids []int64
		for _, m := range members {
			ids = append(ids, m.FileID)
		}
		places, err := s.FilePlaces(ctx, ids)
		if err != nil {
			return false, next.Reason{}, err
		}
		outside := map[int64]bool{}
		for _, m := range members {
			if p, ok := places[m.FileID]; !ok || !sd.Contains(p.RootID, p.Path) {
				outside[m.Set] = true
			}
		}
		done := map[int64]bool{}
		for _, m := range members {
			if m.Hash == hash && !done[m.Set] && !outside[m.Set] {
				done[m.Set] = true
				if err := s.RemoveRecordSet(ctx, m.Set); err != nil {
					return false, next.Reason{}, err
				}
			}
		}
		return true, next.Reason{}, nil
	}
	var ids []int64
	for _, p := range strings.Split(value, "\n") {
		id, err := s.MatchFile(ctx, sd, hash, p)
		if err != nil {
			return false, next.Reason{}, err
		}
		if id == 0 {
			return false, next.Reason{}, nil
		}
		ids = append(ids, id)
	}
	res, err := s.SetFiles(ctx, ids, store.SetValues{Duplicates: store.DupRecords}, now, today,
		store.SetOptions{Command: store.CommandJournal, Confirm: func(store.SetResult) bool { return true }})
	if err != nil {
		return false, next.Reason{}, err
	}
	if len(res.Refusals) > 0 {
		return true, res.Refusals[0].Reason.Prefix("records of " + res.Refusals[0].Path + " not kept here: "), nil
	}
	return true, next.Reason{}, nil
}

// applyIndex gives this device a tag index of synced directory sd as decided (docs/design/tag-index-pages.md, "A
// tag index in a synced directory"): kept, it is declared here if it is not, and written by this device as by every
// other; removed (by remover), it is forgotten, unless pages this device wrote are still there (rendered while out
// of contact, so not removed with the rest): a journal line never deletes a file, so the index is kept as removed
// by that device, not written any more, its paths still skipped by scans, and filo indexes remove removes them.
func applyIndex(ctx context.Context, s *store.Store, sd store.SyncedDir, dir, name string, kept bool,
	remover string, now time.Time) (bool, next.Reason, error) {
	ixs, err := s.TagIndexes(ctx)
	if err != nil {
		return false, next.Reason{}, err
	}
	var ix *store.TagIndex
	for i := range ixs {
		if ixs[i].RootID == sd.RootID && ixs[i].Dir == dir && strings.EqualFold(ixs[i].Name, name) {
			ix = &ixs[i]
		}
	}
	switch {
	case !kept && ix != nil && ix.RemovedBy != "":
		return true, next.Reason{}, nil
	case !kept && ix != nil:
		left, _ := tagindex.Plan(*ix, nil)
		if left == 0 {
			return true, next.Reason{}, s.RemoveTagIndex(ctx, ix.ID)
		}
		if err := s.SetIndexRemovedBy(ctx, ix.ID, remover); err != nil {
			return false, next.Reason{}, err
		}
		return true, next.With(fmt.Sprintf("the index %s was removed on %s; %s this device wrote %s left",
			ix.Abs(ix.Page()), deviceLabel(ctx, s, remover), plural(left, "page"), isAre(left)),
			next.RemoveIndexPages, ix.DirAbs()), nil
	case !kept:
		return true, next.Reason{}, nil
	case ix == nil:
		if !store.ValidIndexName(name) {
			return true, next.Reason{}, nil
		}
		if _, err := s.AddTagIndex(ctx, sd.RootID, dir, name, now); err != nil {
			return true, next.Because(fmt.Sprintf("index %s in %s not declared here: ", name, dir), err), nil
		}
	case ix.RemovedBy != "":
		return true, next.Reason{}, s.SetIndexRemovedBy(ctx, ix.ID, "") // added again
	}
	return true, next.Reason{}, nil
}

// forgetRemovedIndexes forgets each index of sd removed on another device once none of the pages this device wrote
// for it is left (the person removed them, or the sync service did): nothing is left for filo indexes remove.
func forgetRemovedIndexes(ctx context.Context, s *store.Store, sd store.SyncedDir) error {
	ixs, err := s.TagIndexes(ctx)
	if err != nil {
		return err
	}
	for _, ix := range ixs {
		if _, in := relIn(sd, ix.RootID, ix.Dir); !in || ix.RemovedBy == "" {
			continue
		}
		if left, _ := tagindex.Plan(ix, nil); left == 0 {
			if err := s.RemoveTagIndex(ctx, ix.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// deviceLabel names a device by its name and its ID ("desktop (k2xq…)"), or its ID alone when it is not known.
func deviceLabel(ctx context.Context, s *store.Store, dev string) string {
	if devs, err := s.KnownDevices(ctx); err == nil {
		for _, d := range devs {
			if d.Dev == dev {
				return d.Name + " (" + dev + ")"
			}
		}
	}
	return "another device (" + dev + ")"
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// copyOutside reports whether this device has a present copy of content hash outside synced directory sd.
func copyOutside(ctx context.Context, s *store.Store, sd store.SyncedDir, hash string) (bool, error) {
	files, err := s.Files(ctx, retention.Today(time.Now()), store.Filter{})
	if err != nil {
		return false, err
	}
	for _, f := range files {
		if f.Hash == hash && !(f.RootPath == sd.RootPath && sd.Contains(sd.RootID, f.Path)) {
			return true, nil
		}
	}
	return false, nil
}

// KeySide is one device's type for a tag key whose devices disagree (docs/design/sharing.md, tag key definitions).
type KeySide struct {
	Device string // the device's name, or its ID when not known
	Type   tags.Type
}

// KeyDisagreement returns, for a tag key whose devices disagree on its type (unknown here until a type is set), each
// device's type, in the synced directories this device shares; none when they agree.
func KeyDisagreement(ctx context.Context, s *store.Store, key string) ([]KeySide, error) {
	sds, err := s.SyncedDirs(ctx)
	if err != nil {
		return nil, err
	}
	var out []KeySide
	types := map[tags.Type]bool{}
	for _, sd := range sds {
		ds, err := s.CurrentDecisions(ctx, sd.ID, store.SettingsFID, keyTagKey+key)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			if d.Value == "" {
				continue
			}
			side := KeySide{Device: deviceName(ctx, s, d.Dev), Type: tags.Type(strings.TrimPrefix(d.Value, setPrefix))}
			if !slices.Contains(out, side) {
				out = append(out, side)
				types[side.Type] = true
			}
		}
	}
	if len(types) < 2 {
		return nil, nil
	}
	return out, nil
}

// deviceName is a device's name, or its ID when it is not known.
func deviceName(ctx context.Context, s *store.Store, dev string) string {
	if devs, err := s.KnownDevices(ctx); err == nil {
		for _, d := range devs {
			if d.Dev == dev && d.Name != "" {
				return d.Name
			}
		}
	}
	return dev
}
