package filing

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/store"
)

// Plan is what filing finds: the files to file, those a rule matches that cannot be, the files filed before with
// questions waiting, and each inbox's count.
type Plan struct {
	Files    []*File                // in the order of their inboxes, then of their paths
	NotFiled []NotFiled             // likewise
	Waiting  []*File                // filed before, each with its questions left; present, its rule enabled
	Gone     []store.FilingQuestion // a question about a file no longer present (one per file)
	Inboxes  []InboxCount
}

// InboxCount is an inbox's waiting line: the files a rule matches (ToFile), those it matches that cannot be filed
// (Stuck), those no rule matches (NoRule), when the oldest of them was first seen, and the files with a question
// waiting.
type InboxCount struct {
	RootID          int64
	RootPath, Inbox string
	ToFile, Stuck   int
	NoRule          int
	OldestUTC       string // "" when no file waits
	Questions       int
}

// Empty reports whether the inbox has nothing waiting.
func (c InboxCount) Empty() bool { return c.ToFile+c.Stuck+c.NoRule+c.Questions == 0 }

// PlanFiling works out what filing would do in the inboxes at dir or below it in a root (rootID 0: every root): an
// inbox is a directory with an enabled filing rule, and a file in it is filed if exactly one enabled rule matches it,
// it was not filed before and no question waits about it.
func PlanFiling(ctx context.Context, s *store.Store, rootID int64, dir string) (Plan, error) {
	var p Plan
	rules, err := s.FilingRules(ctx, rootID, dir)
	if err != nil {
		return p, err
	}
	byID := map[int64]store.FilingRule{}
	var inboxes []Inbox
	byInbox := map[Inbox][]store.FilingRule{}
	for _, r := range rules {
		byID[r.ID] = r
		if r.Disabled {
			continue
		}
		in := Inbox{r.RootID, r.Inbox}
		if _, ok := byInbox[in]; !ok {
			inboxes = append(inboxes, in)
		}
		byInbox[in] = append(byInbox[in], r)
	}
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return p, err
	}
	conflicts, err := s.FilingConflicts(ctx)
	if err != nil {
		return p, err
	}
	counts := map[Inbox]*InboxCount{}
	for _, in := range inboxes {
		rs := byInbox[in]
		c := &InboxCount{RootID: in.RootID, RootPath: rs[0].RootPath, Inbox: in.Dir}
		counts[in] = c
		files, err := s.InboxFiles(ctx, in.RootID, in.Dir)
		if err != nil {
			return p, err
		}
		for _, x := range files {
			if x.Filed || x.Waiting {
				continue
			}
			var matching []store.FilingRule
			for _, r := range rs {
				if sh, err := filetemplate.ParseShape(r.Matches); err == nil && matched(sh, x.Name()) {
					matching = append(matching, r)
				}
			}
			if c.OldestUTC == "" || x.SinceUTC < c.OldestUTC {
				c.OldestUTC = x.SinceUTC
			}
			switch len(matching) {
			case 0:
				c.NoRule++
				continue
			case 1:
				if why := blocked(matching[0], dirs, conflicts); why != (next.Reason{}) {
					c.Stuck++
					p.NotFiled = append(p.NotFiled, NotFiled{In: x, Rules: matching, Reason: why})
					continue
				}
			default:
				c.Stuck++
				p.NotFiled = append(p.NotFiled, NotFiled{In: x, Rules: matching,
					Reason: next.Text("more than one rule matches it, so which files it would be a guess")})
				continue
			}
			f, why := fileFor(x, matching[0], x.Path)
			if f == nil {
				c.Stuck++
				p.NotFiled = append(p.NotFiled, NotFiled{In: x, Rules: matching, Reason: why})
				continue
			}
			c.ToFile++
			p.Files = append(p.Files, f)
		}
	}
	// An inbox whose rules are all disabled files nothing, but its questions still wait, and are counted.
	var order []Inbox
	for _, r := range rules {
		in := Inbox{r.RootID, r.Inbox}
		if !slices.Contains(order, in) {
			order = append(order, in)
		}
		if counts[in] == nil {
			counts[in] = &InboxCount{RootID: in.RootID, RootPath: r.RootPath, Inbox: in.Dir}
		}
	}
	if err := p.questions(ctx, s, byID, counts, dirs, conflicts); err != nil {
		return p, err
	}
	for _, in := range order {
		if c := counts[in]; len(byInbox[in]) > 0 || c.Questions > 0 {
			p.Inboxes = append(p.Inboxes, *c)
		}
	}
	return p, nil
}

// blocked is why rule r files nothing, or none: its inbox is in a synced directory and it would file outside it (a
// rule made before the directory was marked), or devices sharing it decided a field of it differently (conflicts,
// by shared ID: store.FilingConflicts).
func blocked(r store.FilingRule, dirs []store.SyncedDir, conflicts map[string][]string) next.Reason {
	if reach, sd := r.Reach(dirs); reach == store.ReachLeaves {
		return next.Text(fmt.Sprintf("its rule's move to %s is outside the synced directory %s, so the rule files "+
			"nothing until its move to is changed", r.MoveTo, sd.Abs()))
	}
	if fields := conflicts[r.RID]; len(fields) > 0 {
		return next.Text(fmt.Sprintf("devices sharing its rule disagree on its %s, so the rule files nothing until it "+
			"is set again on one of them", ConflictFields(fields)))
	}
	return next.Reason{}
}

// ConflictFields names the fields of a filing rule in conflict (as store.FilingConflicts gives them) as the person
// knows them: "move to", "tag type" ("tags" for a bare tag), "removal" (removed on one device, kept on another), and
// so on, joined with commas.
func ConflictFields(fields []string) string {
	var names []string
	for _, f := range fields {
		name := strings.ReplaceAll(f, "_", " ")
		switch {
		case f == "inbox":
			name = "removal" // a blank inbox against another value
		case strings.HasPrefix(f, "tag:"):
			k, _, ok := strings.Cut(strings.TrimPrefix(f, "tag:"), ":")
			name = "tag " + k
			if !ok {
				name = "tags"
			}
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// questions reads the questions waiting about files whose rule is one of byID's (those PlanFiling read), as one File
// per present file, and counts them in their rule's inbox. A file whose rule files nothing now (blocked: it would
// file outside its synced directory, or its devices disagree on it) is not filed, and its questions wait.
func (p *Plan) questions(ctx context.Context, s *store.Store, byID map[int64]store.FilingRule,
	counts map[Inbox]*InboxCount, dirs []store.SyncedDir, conflicts map[string][]string) error {
	qs, err := s.FilingQuestions(ctx)
	if err != nil {
		return err
	}
	for i := 0; i < len(qs); {
		j := i + 1
		for j < len(qs) && qs[j].FileID == qs[i].FileID {
			j++
		}
		group := qs[i:j]
		i = j
		q := group[0]
		rule, ok := byID[q.RuleID]
		if !ok {
			continue // its rule's inbox is not under dir
		}
		if c := counts[Inbox{rule.RootID, rule.Inbox}]; c != nil {
			c.Questions++
		}
		if q.Path == "" {
			p.Gone = append(p.Gone, q)
			continue
		}
		if rule.Disabled {
			continue // asked again once it is enabled
		}
		in, present, err := s.FilingFile(ctx, q.FileID)
		if err != nil {
			return err
		}
		if !present {
			p.Gone = append(p.Gone, q)
			continue
		}
		if why := blocked(rule, dirs, conflicts); why != (next.Reason{}) {
			p.NotFiled = append(p.NotFiled, NotFiled{In: in, Rules: []store.FilingRule{rule}, Reason: why})
			continue
		}
		arrived := q.Arrived
		if arrived == "" {
			arrived = in.Path
		}
		f, _ := fileFor(in, rule, arrived)
		if f == nil {
			// The name it arrived with no longer matches (its rule changed since): nothing is read from it, so only
			// what is asked can be settled.
			f = &File{In: in, Rule: rule, Arrived: arrived, moved: true}
		}
		for _, x := range group {
			f.waiting = append(f.waiting, x.Field)
		}
		sortFields(f.waiting)
		f.moved = f.moved || q.FiledAs != "" && q.FiledAs != in.Path || in.RootID != rule.RootID
		p.Waiting = append(p.Waiting, f)
	}
	return nil
}

// OldestDays is how many whole days the oldest file waiting has waited at now: 0 for none.
func (c InboxCount) OldestDays(now time.Time) int {
	t, err := time.Parse(time.RFC3339Nano, c.OldestUTC)
	if err != nil || !now.After(t) {
		return 0
	}
	return int(now.Sub(t).Hours() / 24)
}
