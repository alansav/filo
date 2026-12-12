package share

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// The rules' settings that came with filing rules (docs/design/file-rules.md, Sharing, "In the journal"): each
// field of a filing rule shared through the synced directory of its inbox, a directory rule's disabled, and the
// offers declined in an inbox. They are lines of their own kind, with a setting's body, so a build before them
// skips them instead of reporting an unknown setting on every run.
const KindRuleSetting = "rule-setting"

// Key prefixes of the rules' settings; a filing rule's is store.FilingSettingKey(RID, FIELD).
const (
	keyRuleDisabled = "ruledisabled:" // ruledisabled:DIR//PATTERN (lower case), "1"
	keyDecline      = "decline:"      // decline:INBOX//MATCHES, "1"
)

// The fields of a filing rule shared as settings, and the prefix of one per tag (tag:KEY:FOLDED, or tag:FOLDED for
// a bare tag), whose value is the tag as typed.
const (
	filInbox    = "inbox" // relative to the synced directory's top, topDir for the top; "" the rule's removal
	filMatches  = "matches"
	filRenameTo = "rename_to"
	filMoveTo   = "move_to" // relative to the synced directory's top, as the inbox
	filFileDate = "file_date"
	filCovers   = "covers"
	filRetain   = "retention" // a policy's name, or store.Asked
	filDisabled = "disabled"  // "1"
	filTag      = "tag:"
)

var filingFields = []string{filInbox, filMatches, filRenameTo, filMoveTo, filFileDate, filCovers, filRetain,
	filDisabled}

// topDir is the inbox or move to at the synced directory's top: "" is the rule's removal, and not set.
const topDir = "."

// isRuleSetting reports whether setting key is one of the rules' settings, written as a line of KindRuleSetting.
func isRuleSetting(key string) bool {
	return strings.HasPrefix(key, store.FilingSettingPrefix) || strings.HasPrefix(key, keyRuleDisabled) ||
		strings.HasPrefix(key, keyDecline)
}

// settingKind is the kind of line setting key is written as.
func settingKind(key string) string {
	if isRuleSetting(key) {
		return KindRuleSetting
	}
	return KindSetting
}

// validRuleSettingKey reports whether k is one of the rules' setting keys, every part of it checked.
func validRuleSettingKey(k string) bool {
	dirOK := func(rel string) bool { return rel == "" || journal.CheckPath(rel) == nil }
	switch {
	case strings.HasPrefix(k, store.FilingSettingPrefix):
		_, field, ok := store.ParseFilingSettingKey(k)
		if !ok {
			return false
		}
		if t, isTag := strings.CutPrefix(field, filTag); isTag {
			if tagKeyFolded(t) {
				return true
			}
			p, err := tags.Parse(t) // a bare tag
			return err == nil && p.Key == "" && p.Folded() == t
		}
		return slices.Contains(filingFields, field)
	case strings.HasPrefix(k, keyRuleDisabled):
		rel, pattern, ok := strings.Cut(strings.TrimPrefix(k, keyRuleDisabled), "//")
		return ok && pattern != "" && dirOK(rel)
	case strings.HasPrefix(k, keyDecline):
		rel, matches, ok := strings.Cut(strings.TrimPrefix(k, keyDecline), "//")
		if !ok || !dirOK(rel) {
			return false
		}
		shape, err := filetemplate.ParseShape(matches)
		return err == nil && shape.String() == matches
	}
	return false
}

// tagKeyFolded reports whether t (a filing tag's key part, tag: taken off) is KEY:FOLDED with its value folded.
func tagKeyFolded(t string) bool {
	k, v, ok := strings.Cut(t, ":")
	return ok && tags.ValidKey(k) && v != "" && tags.Fold(v) == v
}

// filingTagField is the field of a filing rule's tag: tag:KEY:FOLDED, or tag:FOLDED for a bare tag.
func filingTagField(t store.FilingTag) string {
	if t.Key == "" {
		return filTag + tags.Fold(t.Value)
	}
	return filTag + t.Key + ":" + tags.Fold(t.Value)
}

// parseFilingTag reads a filing rule's tag as typed (KEY:VALUE, KEY:?, or a bare tag).
func parseFilingTag(v string) (store.FilingTag, bool) {
	if k, ok := strings.CutSuffix(v, ":"+store.Asked); ok && tags.ValidKey(k) {
		return store.FilingTag{Key: k, Value: store.Asked}, true
	}
	t, err := tags.Parse(v)
	if err != nil {
		return store.FilingTag{}, false
	}
	return store.FilingTag{Key: t.Key, Value: t.Value}, true
}

// toTop is dir (relative to sd's root) relative to sd's top, topDir for the top itself; false if it is outside sd.
func toTop(sd store.SyncedDir, dir string) (string, bool) {
	rel, ok := relIn(sd, sd.RootID, dir)
	if rel == "" {
		rel = topDir
	}
	return rel, ok
}

// fromTop is rel (relative to sd's top, topDir for the top) relative to sd's root.
func fromTop(sd store.SyncedDir, rel string) string {
	if rel == topDir {
		return sd.Dir
	}
	return joinDir(sd.Dir, rel)
}

// moveToTop is a move to (relative to sd's root, as stored) relative to sd's top: its fixed start, which is inside
// sd, loses sd's directory; false if it does not start there. Not set and asked stay as they are.
func moveToTop(sd store.SyncedDir, moveTo string) (string, bool) {
	if moveTo == "" || moveTo == store.Asked || sd.Dir == "" {
		return moveTo, true
	}
	q := filetemplate.Quote(sd.Dir)
	if moveTo == q {
		return topDir, true
	}
	rest, ok := strings.CutPrefix(moveTo, q+"/")
	return rest, ok && rest != ""
}

// moveFromTop is a move to relative to sd's top (topDir for the top) relative to sd's root, as stored.
func moveFromTop(sd store.SyncedDir, moveTo string) string {
	switch {
	case moveTo == "" || moveTo == store.Asked || sd.Dir == "":
		return moveTo // a synced root's top cannot be a move to: topDir is refused as a template's literal
	case moveTo == topDir:
		return filetemplate.Quote(sd.Dir)
	}
	return filetemplate.Quote(sd.Dir) + "/" + moveTo
}

// filingRuleKeys is the settings of filing rule r, shared through sd: each field set, by key.
func filingRuleKeys(sd store.SyncedDir, r store.FilingRule) (map[string]string, bool) {
	inbox, ok1 := toTop(sd, r.Inbox)
	moveTo, ok2 := moveToTop(sd, r.MoveTo)
	if !ok1 || !ok2 {
		return nil, false
	}
	out := map[string]string{}
	set := func(field, v string) {
		if v != "" {
			out[store.FilingSettingKey(r.RID, field)] = v
		}
	}
	set(filInbox, inbox)
	set(filMatches, r.Matches)
	set(filRenameTo, r.RenameTo)
	set(filMoveTo, moveTo)
	set(filFileDate, r.FileDate)
	set(filCovers, r.Covers)
	set(filRetain, r.Policy)
	if r.Disabled {
		set(filDisabled, "1")
	}
	for _, t := range r.Tags {
		set(filingTagField(t), t.String())
	}
	return out, true
}

// ruleSettings adds to local the rules' settings this device holds for sd: the filing rules shared through it (their
// inbox and destination inside it), the directory rules disabled there, and the offers declined in its inboxes. It
// returns holds for the keys not in local: a field of a filing rule shared here that is not set, and every field of
// one removed (a removal is every field blank), are this device's to write; a filing rule not shared here, and a
// decline, never (a decline is not taken back).
func ruleSettings(ctx context.Context, s *store.Store, sd store.SyncedDir, local map[string]string) (func(string) bool,
	error) {
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return nil, err
	}
	frs, err := s.FilingRules(ctx, 0, "")
	if err != nil {
		return nil, err
	}
	notShared := map[string]bool{}
	for _, r := range frs {
		reach, rsd := r.Reach(dirs)
		keys, ok := filingRuleKeys(sd, r)
		if reach != store.ReachShared || rsd.ID != sd.ID || !ok {
			notShared[r.RID] = true
			continue
		}
		for k, v := range keys {
			local[k] = v
		}
	}
	rules, err := s.Rules(ctx, sd.RootID, sd.Dir)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		if rel, ok := relIn(sd, r.RootID, r.Dir); ok && r.Disabled {
			local[keyRuleDisabled+rel+"//"+strings.ToLower(r.Pattern)] = "1"
		}
	}
	declines, err := s.AllFilingDeclines(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range declines {
		if rel, ok := relIn(sd, d.RootID, d.Inbox); ok && d.RootID == sd.RootID {
			local[keyDecline+rel+"//"+d.Matches] = "1"
		}
	}
	return func(key string) bool {
		if rid, _, ok := store.ParseFilingSettingKey(key); ok {
			return !notShared[rid]
		}
		return !strings.HasPrefix(key, keyDecline)
	}, nil
}

// applyRuleSetting gives this device the value in effect for one of the rules' settings of sd (ds its current
// decisions). A filing rule's field rebuilds the whole rule from all its fields, and records each as seen as this
// device holds it then, so a value kept here (a field in conflict, a rule refused) is never written back as its own.
func applyRuleSetting(ctx context.Context, s *store.Store, sd store.SyncedDir, key string, ds []store.Decision,
	now time.Time) (next.Reason, error) {
	value, _ := settingEffective(key, ds)
	switch {
	case strings.HasPrefix(key, store.FilingSettingPrefix):
		rid, _, _ := store.ParseFilingSettingKey(key)
		return applyFilingRule(ctx, s, sd, rid, now)
	case strings.HasPrefix(key, keyRuleDisabled):
		rel, pattern, _ := strings.Cut(strings.TrimPrefix(key, keyRuleDisabled), "//")
		return applyRuleDisabled(ctx, s, sd, joinDir(sd.Dir, rel), pattern, value != "", now)
	case strings.HasPrefix(key, keyDecline):
		rel, matches, _ := strings.Cut(strings.TrimPrefix(key, keyDecline), "//")
		if value == "" {
			return next.Reason{}, nil // a decline is never taken back
		}
		if err := s.DeclineOffer(ctx, sd.RootID, joinDir(sd.Dir, rel), matches, now); err != nil {
			return next.Because(fmt.Sprintf("an offer declined in %s not recorded here: ", joinDir(sd.Dir, rel)), err), nil
		}
	}
	return next.Reason{}, nil
}

// applyRuleDisabled disables (or enables) the directory rule with pattern at dir, if this device has it.
func applyRuleDisabled(ctx context.Context, s *store.Store, sd store.SyncedDir, dir, pattern string, disabled bool,
	now time.Time) (next.Reason, error) {
	rules, err := s.Rules(ctx, sd.RootID, dir)
	if err != nil {
		return next.Reason{}, err
	}
	for _, r := range rules {
		if r.Dir == dir && strings.EqualFold(r.Pattern, pattern) {
			_, err := s.SetRuleDisabled(ctx, store.RuleRef{Kind: store.DirectoryRule, ID: r.ID, RID: r.RID}, disabled, now)
			return next.Reason{}, err
		}
	}
	return next.Reason{}, nil // not here (yet): applied with the rule
}

// ruleDisabledKey is the setting key of the disabled of the directory rule with pattern at rel in a synced directory.
func ruleDisabledKey(rel, pattern string) string {
	return keyRuleDisabled + rel + "//" + strings.ToLower(pattern)
}

// applyFilingRule gives this device the filing rule with shared ID rid as sd's current decisions have it, every field
// at once (docs/design/file-rules.md, Sharing): a blank inbox removes it; a field in conflict keeps this device's
// value (a rule new here takes the first value given), and a removal against a field in conflict keeps the rule as
// it is here. Each field is then seen as this device holds it.
func applyFilingRule(ctx context.Context, s *store.Store, sd store.SyncedDir, rid string, now time.Time) (next.Reason,
	error) {
	all, err := s.CurrentByKey(ctx, sd.ID, store.SettingsFID)
	if err != nil {
		return next.Reason{}, err
	}
	prefix := store.FilingSettingKey(rid, "")
	values := map[string][]string{} // each field's values, distinct, in the order of the decisions
	conflict := false
	for k, ds := range all {
		field, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		for _, d := range ds {
			if !slices.Contains(values[field], d.Value) {
				values[field] = append(values[field], d.Value)
			}
		}
		conflict = conflict || len(values[field]) > 1
	}
	here, found, err := s.FilingRuleByRID(ctx, rid)
	if err != nil {
		return next.Reason{}, err
	}
	var heldHere map[string]string
	if found {
		if heldHere, found = filingRuleKeys(sd, here); !found {
			return next.Reason{}, nil // this device's rule, not shared here: left alone
		}
	}
	// pick is a field's value: the one decided, or in a conflict this device's, else the first one given.
	pick := func(field string) string {
		vs := values[field]
		switch {
		case len(vs) == 1:
			return vs[0]
		case len(vs) == 0:
			return ""
		case found:
			return heldHere[prefix+field]
		}
		for _, v := range vs {
			if v != "" {
				return v
			}
		}
		return ""
	}
	var problem next.Reason
	inbox := pick(filInbox)
	switch {
	case inbox == "" && conflict:
		// A removal against an edit: kept as it is here, files nothing, reported.
	case inbox == "" && found:
		if _, _, err := s.RemoveFilingRule(ctx, here.ID, now); err != nil {
			return next.Reason{}, err
		}
	case inbox == "":
	default:
		r := store.FilingRule{RID: rid, RootID: sd.RootID, Inbox: fromTop(sd, inbox), Matches: pick(filMatches),
			RenameTo: pick(filRenameTo), MoveTo: moveFromTop(sd, pick(filMoveTo)), FileDate: pick(filFileDate),
			Covers: pick(filCovers), Policy: pick(filRetain), Disabled: pick(filDisabled) != ""}
		var fields []string
		for f := range values {
			if strings.HasPrefix(f, filTag) {
				fields = append(fields, f)
			}
		}
		slices.Sort(fields)
		for _, f := range fields {
			if t, ok := parseFilingTag(pick(f)); ok && filingTagField(t) == f {
				r.Tags = append(r.Tags, t)
			}
		}
		if _, _, err := s.JournalFilingRule(ctx, r, now); err != nil {
			what := "set"
			if !found {
				what = "added"
			}
			problem = next.Because(fmt.Sprintf("filing rule %s in %s not %s here: ", r.Matches, dirShown(r.Inbox), what),
				err)
		}
	}
	held := map[string]string{}
	if after, ok, err := s.FilingRuleByRID(ctx, rid); err != nil {
		return problem, err
	} else if ok {
		held, _ = filingRuleKeys(sd, after)
	}
	for field := range values {
		if err := s.SetSeen(ctx, sd.ID, prefix+field, held[prefix+field]); err != nil {
			return problem, err
		}
	}
	return problem, nil
}

// dirShown is a directory relative to its root as said in a problem: "the root" for the root itself.
func dirShown(dir string) string {
	if dir == "" {
		return "the root"
	}
	return dir
}

// SettleFilingRule settles the conflicts of the filing rule with shared ID rid, when it has any, as this device holds
// it (docs/design/file-rules.md, Conflicts): its next publish writes each field where this device holds another
// value than the one in effect, replacing every device's. It returns the fields that were in conflict (none: nothing
// changes).
func SettleFilingRule(ctx context.Context, s *store.Store, rid string) ([]string, error) {
	conflicts, err := s.FilingConflicts(ctx)
	if err != nil || len(conflicts[rid]) == 0 {
		return nil, err
	}
	return conflicts[rid], s.ForgetSeenFilingRule(ctx, rid)
}
