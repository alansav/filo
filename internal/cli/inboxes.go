package cli

import (
	"context"

	"github.com/alansav/filo/internal/filing"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// inboxLines shows the waiting line of each inbox at dir or below it in a root (rootID 0: every root) that has a
// file waiting or a question (docs/design/file-rules.md, "The waiting line"), after a blank line; nothing when none
// has. hint is said after each line ("" for none).
func (e *env) inboxLines(ctx context.Context, s *store.Store, rootID int64, dir, hint string) error {
	p, err := filing.PlanFiling(ctx, s, rootID, dir)
	if err != nil {
		return err
	}
	lines := waitingLines(p, hint)
	if len(lines) == 0 {
		return nil
	}
	e.view.Blank()
	e.view.Inboxes(lines)
	return nil
}

// waitingLines is the plan's inboxes that have something waiting, as the view shows them.
func waitingLines(p filing.Plan, hint string) []view.InboxLine {
	var out []view.InboxLine
	for _, c := range p.Inboxes {
		if c.Empty() {
			continue
		}
		out = append(out, view.InboxLine{Root: c.RootPath, Dir: c.Inbox, ToFile: c.ToFile, Stuck: c.Stuck,
			NoRule: c.NoRule, OldestDays: c.OldestDays(now()), Questions: c.Questions, Hint: hint})
	}
	return out
}

// applyHint is the waiting line's hint after a scan or a report.
const applyHint = "filo rules apply"
