package share

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alansav/filo/internal/store"
)

// Rules on a directory above a synced directory (docs/design/sharing.md, What is shared): such a rule is not shared
// (what it dates inside is, file by file), so the person is offered to copy it to the synced directory's top, move it
// there, or leave it: when the directory is marked or joined, and when such a rule is added.

// RulesAbove returns the rules on directories above synced directory sd, in its root.
func RulesAbove(ctx context.Context, s *store.Store, sd store.SyncedDir) ([]store.Rule, error) {
	if sd.Dir == "" {
		return nil, nil
	}
	rs, err := s.Rules(ctx, sd.RootID, "")
	if err != nil {
		return nil, err
	}
	var out []store.Rule
	for _, r := range rs {
		if r.RootID == sd.RootID && (r.Dir == "" || strings.HasPrefix(sd.Dir, r.Dir+"/")) {
			out = append(out, r)
		}
	}
	return out, nil
}

// SyncedUnder returns the joined synced directories under dir of root rootID (not dir itself): those a rule there
// covers from above.
func SyncedUnder(ctx context.Context, s *store.Store, rootID int64, dir string) ([]store.SyncedDir, error) {
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.SyncedDir
	for _, sd := range dirs {
		if sd.State == store.SyncedJoined && sd.RootID == rootID && sd.Dir != dir &&
			(dir == "" || strings.HasPrefix(sd.Dir, dir+"/")) {
			out = append(out, sd)
		}
	}
	return out, nil
}

// RulePreview is what copying a rule above a synced directory to its top would do.
type RulePreview struct {
	Dated   int   // the files it would set a policy on there now
	Outside int64 // the files it covers outside the synced directory, which a move takes it from; 0 if not known
}

// PreviewRuleTo previews copying rule to the top of synced directory sd. An error is why it cannot be copied there.
func PreviewRuleTo(ctx context.Context, s *store.Store, sd store.SyncedDir, rule store.Rule, today string,
	now time.Time) (RulePreview, error) {
	_, _, run, err := s.PreviewAddRule(ctx, sd.RootID, sd.Dir, rule.Pattern, rule.Policy, today, now)
	if err != nil {
		return RulePreview{}, err
	}
	p := RulePreview{Dated: len(run.Dated)}
	if all, _, err := s.FilesUnder(ctx, rule.RootID, rule.Dir); err == nil {
		if inside, _, err := s.FilesUnder(ctx, sd.RootID, sd.Dir); err == nil && all > inside {
			p.Outside = all - inside
		}
	}
	return p, nil
}

// ErrRuleNotCopied wraps why a rule could not be added at the synced directory's top; nothing was changed.
var ErrRuleNotCopied = errors.New("not copied")

// CopyRuleTo adds rule at the top of synced directory sd and, with move, removes it from where it was (gone
// already is fine). A rule that cannot be added there is ErrRuleNotCopied, with why.
func CopyRuleTo(ctx context.Context, s *store.Store, sd store.SyncedDir, rule store.Rule, move bool, today string,
	now time.Time) error {
	if _, _, _, err := s.AddRule(ctx, sd.RootID, sd.Dir, rule.Pattern, rule.Policy, today, now); err != nil {
		return fmt.Errorf("%w: %w", ErrRuleNotCopied, err)
	}
	if !move {
		return nil
	}
	if _, err := s.RemoveRule(ctx, rule.RootID, rule.Dir, rule.Pattern); err != nil && !errors.Is(err, store.ErrNoRule) {
		return err
	}
	return nil
}
