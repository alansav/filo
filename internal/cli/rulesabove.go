package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// Rules on a directory above a synced directory (docs/design/sharing.md, What is shared):
// such a rule is not shared (what it dates inside is, file by file), so the person is shown each one and asked to
// copy it to the synced directory's top, move it there, or leave it: when the directory is marked or joined, and
// when such a rule is added. No terminal, or -y, leaves it.

// askRulesAbove shows each rule in rs (on a directory above synced directory sd) and asks what to do with it:
// copy it to sd's top, move it there, or leave it. With no terminal, or yes (-y), each is left, and listed.
func (e *env) askRulesAbove(ctx context.Context, s *store.Store, sd store.SyncedDir, rs []store.Rule, yes bool) error {
	if len(rs) == 0 {
		return nil
	}
	r := e.view
	r.Blank()
	r.Section("Rules above "+r.Tilde(sd.Abs()), report.Count(int64(len(rs))))
	r.Paragraph(0, "These rules cover the synced directory but are not shared: the other devices get what they "+
		"set file by file, not the rules. Copied or moved to its top, a rule is shared; there it is nearer than "+
		"the rules on the directories between, so it may set other policies than today.")
	ask := !yes && !e.dryRun && e.canPrompt()
	for _, rule := range rs {
		where := e.ruleWhere(rule.RootPath, rule.Dir)
		p, err := share.PreviewRuleTo(ctx, s, sd, rule, today(), now())
		preview := "would set a policy on " + report.Plural(int64(p.Dated), "file", "files") + " there now"
		if err != nil {
			preview = "cannot be copied there: " + err.Error()
		} else if p.Outside > 0 {
			preview += "; it also covers " + report.Plural(p.Outside, "file", "files") + " outside it, " +
				"which a move takes it from"
		}
		r.Count(view.Neutral, fmt.Sprintf("%s on %s: %s", ruleTo(rule.Pattern, rule.Policy, rule.PolicyValue),
			where, preview))
		if !ask || err != nil {
			continue
		}
		if err := e.outputErr(); err != nil {
			return err
		}
		pr := newPrompter(e.stdin)
		pr.end, pr.check = r.Blank, e.outputErr
		choice, err := e.askChoice(ctx, pr, "Copy it to the synced directory, move it there, or leave it?",
			[]view.Choice{{Key: "c", Word: "copy"}, {Key: "m", Word: "move"}, {Key: "l", Word: "leave"}}, "l")
		pr.close()
		if err != nil {
			return err
		}
		switch choice {
		case "c", "m":
			if err := share.CopyRuleTo(ctx, s, sd, rule, choice == "m", today(), now()); err != nil {
				if !errors.Is(err, share.ErrRuleNotCopied) {
					return err
				}
				r.Count(view.Refused, err.Error())
				continue
			}
			if choice == "m" {
				r.Count(view.Done, "moved to "+r.Tilde(sd.Abs()))
			} else {
				r.Count(view.Done, "copied to "+r.Tilde(sd.Abs()))
			}
		default:
			r.Count(view.Neutral, "left as it is")
		}
	}
	if !ask {
		r.Next("Left as they are: copy one with filo rules add --directory " + shellQuote(sd.Abs()) +
			" --name PATTERN --retention POLICY")
	}
	return nil
}
