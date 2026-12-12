package share

import (
	"context"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/store"
)

// Seed writes to this device's journal in synced directory sd the decisions it holds about what is there that are
// not in effect there yet (docs/design/sharing.md, Identity cases, seeding): every file's date, retention, cover and
// tags, and the settings. On marking, that is everything decided so far; on joining, after the other devices'
// decisions were taken in, only what differs, which becomes a conflict. It returns the problems met.
func Seed(ctx context.Context, s *store.Store, sd store.SyncedDir, now time.Time) ([]next.Reason, error) {
	me, err := s.Device(ctx)
	if err != nil {
		return nil, err
	}
	pb, problem, err := startPub(ctx, s, me, sd)
	if err != nil || pb == nil {
		if problem != (next.Reason{}) {
			return []next.Reason{problem.Prefix(sd.Abs() + ": ")}, err
		}
		return nil, err
	}
	pb.seeding = true // what was decided before: it replaces nothing, so a difference is a conflict
	files, err := s.Files(ctx, retention.Today(now), store.Filter{RootID: sd.RootID, Scope: sd.Dir})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(files))
	for i, f := range files {
		ids[i] = f.FileID
	}
	tagsOf, err := s.FileTags(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if _, ok := relIn(sd, sd.RootID, f.Path); !ok || f.Kind != "file" {
			continue
		}
		p := store.FilePlace{FileID: f.FileID, RootID: sd.RootID, Path: f.Path, Hash: f.Hash}
		if f.Hash != "" {
			for _, kv := range []struct{ kind, key, value string }{
				{KindDate, keyDate, f.FileDate}, {KindRetention, keyRetention, f.Retention},
				{KindTrigger, keyTrigger, store.TriggerCell(f.Trigger, f.TriggerAfter)},
				{KindCovers, keyCovers, f.Cover().String()},
			} {
				if err := pb.decide(ctx, s, f.FileID, p, kv.kind, kv.key, kv.value, "", f.Hash, now); err != nil {
					return nil, err
				}
			}
		}
		for _, t := range tagsOf[f.FileID] {
			if err := pb.decide(ctx, s, f.FileID, p, KindTag, tagKey(t), t.String(), t.String(), f.Hash,
				now); err != nil {
				return nil, err
			}
		}
	}
	if err := seedQuestions(ctx, s, pb, now); err != nil {
		return nil, err
	}
	if err := pb.publishSettings(ctx, s, me, now); err != nil {
		return nil, err
	}
	cur, err := s.Cursors(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Publish(ctx, []store.SyncedChange{pb.ch}, cur); err != nil {
		return nil, err
	}
	for _, sv := range pb.seen {
		if err := s.SetSeen(ctx, sv.id, sv.key, sv.value); err != nil {
			return nil, err
		}
	}
	if err := pb.write(); err != nil {
		return []next.Reason{next.Text(sd.Abs() + ": " + err.Error() + " (written back on the next run)")}, nil
	}
	return nil, nil
}

// seedQuestions writes the questions waiting about the files in pb's synced directory, of the rules shared there.
func seedQuestions(ctx context.Context, s *store.Store, pb *pub, now time.Time) error {
	qs, err := s.FilingQuestions(ctx)
	if err != nil || len(qs) == 0 {
		return err
	}
	shared, err := sharedRules(ctx, s)
	if err != nil {
		return err
	}
	ids := make([]int64, len(qs))
	for i, q := range qs {
		ids[i] = q.FileID
	}
	places, err := s.FilePlaces(ctx, ids)
	if err != nil {
		return err
	}
	for _, q := range qs {
		p, ok := places[q.FileID]
		if !ok || shared[q.RuleRID] != pb.sd.ID || !pb.sd.Contains(p.RootID, p.Path) {
			continue
		}
		if err := pb.decide(ctx, s, q.FileID, p, KindQuestion, keyQuestionPrefix+q.Field, q.RuleRID, "", p.Hash,
			now); err != nil {
			return err
		}
	}
	return nil
}
