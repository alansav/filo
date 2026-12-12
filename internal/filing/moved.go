package filing

import (
	"context"
	"path"
	"strings"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/store"
)

// A destination moved afterwards (docs/design/file-rules.md): when every file a rule filed that is still present has
// moved from where it was filed by one change of the start of its directory, the rule's move to is offered with
// that start, its parts kept.

// MovedTo is the move to offered for rule r because the files it filed moved, and whether there is one: r enabled,
// its move to a template with a fixed start, every present file it filed (on this device) still in its root and
// moved by one new start, and the rule with it filing inside its inbox's synced directory.
func MovedTo(ctx context.Context, s *store.Store, r store.FilingRule) (string, bool, error) {
	if r.Disabled || r.MoveTo == "" || r.MoveTo == store.Asked {
		return "", false, nil
	}
	shape, err := filetemplate.ParseShape(r.Matches)
	if err != nil {
		return "", false, nil
	}
	t, err := filetemplate.ParseDir(r.MoveTo, shape)
	if err != nil {
		return "", false, nil
	}
	places, err := s.FiledPlaces(ctx, r.RootID, r.RID)
	if err != nil {
		return "", false, err
	}
	start, ok := newStart(t.FixedStart(), places)
	if !ok {
		return "", false, nil
	}
	moveTo, ok := t.WithStart(start)
	if !ok {
		return "", false, nil
	}
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return "", false, err
	}
	moved := r
	moved.MoveTo = moveTo
	if reach, _ := moved.Reach(dirs); reach == store.ReachLeaves {
		return "", false, nil
	}
	return moveTo, true, nil
}

// newStart is the one start every place's directory now has in place of start, keeping what followed it, and
// whether there is one: a start that is not the root, other than start.
func newStart(start string, places []store.FiledPlace) (string, bool) {
	if start == "" || len(places) == 0 {
		return "", false
	}
	found := ""
	for _, p := range places {
		if !p.SameRoot {
			return "", false
		}
		filed, now := parentDir(p.Filed), parentDir(p.Now)
		tail, ok := strings.CutPrefix(filed, start)
		if !ok || (tail != "" && !strings.HasPrefix(tail, "/")) {
			return "", false // not where the rule files now: filed before move to changed
		}
		at, ok := strings.CutSuffix(now, tail)
		if !ok || at == "" || (found != "" && at != found) {
			return "", false
		}
		found = at
	}
	return found, found != start
}

// parentDir is the directory of rel ("" for the root).
func parentDir(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}
