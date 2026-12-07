package duplicates

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alansav/filo/internal/dispose"
	"github.com/alansav/filo/internal/fsid"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/sheet"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// JobState is what filo duplicates apply FILE does with a group of the CSV.
type JobState int

const (
	JobDelete  JobState = iota // delete copies (and maybe store the copies kept as records)
	JobRecord                  // nothing to delete: store a content always or a set of records
	JobDone                    // nothing left to do: done by an earlier run, or removed outside filo
	JobSkipped                 // the files are not as exported, or cannot be checked: left alone
	JobRefused                 // the CSV's rows or the retention rule refuse it: left alone (exit 1)
	JobBlank                   // not decided
)

// Job is one group of the CSV, checked against the disk (docs/design/duplicates.md, filo duplicates apply FILE.csv,
// step 2).
type Job struct {
	Key          GroupKey
	Line         int    // its first CSV line
	Name         string // the content's file name, from its first copy
	Size         int64
	Hash         string // the content exported
	State        JobState
	Reason       next.Reason
	Root, Rel    string // the copy the reason is about, if any
	Always       bool
	Keep, Delete []store.ExportedCopy // present on disk as exported
	Gone         []GoneCopy           // copies gone since the export: reported and ignored
	Records      bool                 // the copies kept are to be stored as a set of records
	Roots        []string             // the roots of its copies
	// Takes: for each copy kept (by file id), the tags the copies to delete have that it lacks, which it takes as
	// they are deleted (docs/design/duplicates.md, "Tags of a deleted copy"); a copy that takes none is left out.
	Takes map[int64][]tags.Tag
}

// GoneCopy is a copy gone since the export.
type GoneCopy struct {
	store.ExportedCopy
	Why string // "deleted by filo" or "removed outside filo"
}

// Checked is a duplicates CSV checked against the register and the disk: what filo duplicates apply will and will
// not do (steps 1 and 2).
type Checked struct {
	Exports  []int64             // the exports the CSV's rows name, in order
	Jobs     []*Job              // each group of the CSV, in the order of the plan
	Problems []sheet.Problem     // rows that cannot be tied to a group
	Links    map[string][]string // the symlinks in the register that point at a copy to delete, by its absolute path
}

// Check plans the parsed CSV against the exports it names (see Plan), then checks every decided group against the disk:
// a group any of whose copies changed, moved or cannot be checked is skipped whole; copies gone are reported and
// ignored; then the group rules on what is left, and the retention rule. A group of two overlapping exports is carried
// out once. It reads no content: that is done at the moment of deleting (CarryOut).
func Check(ctx context.Context, s *store.Store, parsed Parsed) (Checked, error) {
	var c Checked
	for _, r := range parsed.Rows {
		if !slices.Contains(c.Exports, r.Key.Export) {
			c.Exports = append(c.Exports, r.Key.Export)
		}
	}
	slices.Sort(c.Exports)
	exported, err := s.ExportedGroups(ctx, c.Exports)
	if err != nil {
		return c, err
	}
	plans, problems := Plan(parsed, exported)
	c.Problems = problems
	copies, err := s.ExportedCopies(ctx, c.Exports)
	if err != nil {
		return c, err
	}
	roots, err := s.Roots(ctx)
	if err != nil {
		return c, err
	}
	c.Jobs = checkGroups(plans, copies, rootChecker(roots))
	if err := addTakes(ctx, s, c.Jobs); err != nil {
		return c, err
	}
	var targets []string
	for _, j := range c.Jobs {
		if j.State == JobDelete {
			for _, cp := range j.Delete {
				targets = append(targets, cp.AbsPath())
			}
		}
	}
	c.Links, err = s.SymlinksTo(ctx, targets)
	return c, err
}

// addTakes works out, for each group to delete from, the tags each copy kept will take from the copies deleted.
func addTakes(ctx context.Context, s *store.Store, jobs []*Job) error {
	var ids []int64
	for _, j := range jobs {
		if j.State == JobDelete {
			for _, c := range slices.Concat(j.Keep, j.Delete) {
				ids = append(ids, c.FileID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tagsOf, err := s.FileTags(ctx, ids)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if j.State == JobDelete {
			j.Takes = takes(j.Keep, j.Delete, tagsOf)
		}
	}
	return nil
}

// takes is, for each copy in keep, the tags of the copies in del that it lacks (in any case): their union, each once,
// in the order filo tags lists them. A copy that takes none is left out; nil if none takes any.
func takes(keep, del []store.ExportedCopy, tagsOf map[int64][]tags.Tag) map[int64][]tags.Tag {
	var out map[int64][]tags.Tag
	for _, k := range keep {
		var add []tags.Tag
		for _, d := range del {
			for _, t := range tagsOf[d.FileID] {
				if d.FileID == k.FileID || slices.ContainsFunc(tagsOf[k.FileID], t.Same) ||
					slices.ContainsFunc(add, t.Same) {
					continue
				}
				add = append(add, t)
			}
		}
		if len(add) == 0 {
			continue
		}
		slices.SortFunc(add, func(a, b tags.Tag) int {
			return cmp.Or(strings.Compare(a.Key, b.Key), strings.Compare(a.Folded(), b.Folded()))
		})
		if out == nil {
			out = map[int64][]tags.Tag{}
		}
		out[k.FileID] = add
	}
	return out
}

// heirs is the copies kept of a group, which each copy deleted gives its tags to.
func heirs(keep []store.ExportedCopy) []store.Heir {
	out := make([]store.Heir, len(keep))
	for i, k := range keep {
		out[i] = store.Heir{FileID: k.FileID, RootID: k.RootID, Path: k.Path}
	}
	return out
}

// Count counts the groups in state st.
func (c Checked) Count(st JobState) int {
	n := 0
	for _, j := range c.Jobs {
		if j.State == st {
			n++
		}
	}
	return n
}

// ToDo counts the copies to delete and the decisions to record.
func (c Checked) ToDo() (del, rec int) {
	for _, j := range c.Jobs {
		switch {
		case j.State == JobDelete:
			del += len(j.Delete)
			if j.Records {
				rec++
			}
		case j.State == JobRecord:
			rec++
		}
	}
	return del, rec
}

// rootChecker returns a function that says why a root cannot be checked now ("" if it can), looking each root up
// once: a disk not mounted must never make its files look gone.
func rootChecker(roots []store.Root) func(id int64) string {
	byID := map[int64]store.Root{}
	for _, r := range roots {
		byID[r.ID] = r
	}
	seen := map[int64]string{}
	return func(id int64) string {
		if why, ok := seen[id]; ok {
			return why
		}
		why := ""
		if r, ok := byID[id]; !ok {
			why = "its root is no longer in the register"
		} else if err := store.CheckRoot(r); err != nil {
			why = store.ErrDetail(err) + "; is the drive mounted?"
		}
		seen[id] = why
		return why
	}
}

// copyState is what the check against the disk found for one copy.
type copyState int

const (
	copyThere copyState = iota // at its path, as exported
	copyGone                   // not there: filo deleted it, or it was removed outside filo
	copyNot                    // changed, moved, or cannot be checked: its group is skipped
)

// checkCopy checks a copy against the disk and the register, without reading its content (that is done at the moment
// of deleting): it must be at its exported path, the same file, with the size and modification time the register
// has for the content exported. A file whose directory can be read and that is not in it is gone; one that cannot be
// checked never is.
func checkCopy(c store.ExportedCopy, rootWhy func(int64) string) (copyState, next.Reason) {
	if c.Deleted != "" {
		return copyGone, next.Text("deleted by filo")
	}
	if why := rootWhy(c.RootID); why != "" {
		return copyNot, next.Text("can't check it: " + why)
	}
	fi, err := os.Lstat(c.AbsPath())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if c.Other.Root != "" {
			return copyNot, next.WithPaths("moved since the export (now %p)", next.ExportAgain, "", c.Other)
		}
		return copyGone, next.Text("removed outside filo")
	case err != nil:
		return copyNot, next.Text("can't check it: " + store.ErrDetail(err))
	case c.Other.Root != "" && !c.PathOpen:
		return copyNot, next.WithPaths("moved since the export (now %p)", next.ExportAgain, "", c.Other)
	case !c.PathOpen:
		return copyNot, next.With("back at its path since the last scan", next.ScanThenExport, "")
	case !fi.Mode().IsRegular():
		return copyNot, next.With("no longer a regular file", next.ExportAgain, "")
	case c.Unreadable:
		return copyNot, next.With("the last scan could not read it", next.ScanThenExport, "")
	case c.Hash != c.ReviewedHash:
		return copyNot, next.With("changed since the export", next.ExportAgain, "")
	}
	if id, ok := fsid.FromFileInfo(fi); ok && c.Ino != 0 && id.Ino != c.Ino {
		return copyNot, next.With("replaced by another file since the export", next.ScanThenExport, "")
	}
	if fi.Size() != c.Size || fi.ModTime().UnixNano() != c.MtimeNS {
		return copyNot, next.With("changed since the export", next.ExportAgain, "")
	}
	return copyThere, next.Reason{}
}

// checkGroups turns each group's plan into what will be done with it, checking every decided group against the disk
// (see Check).
func checkGroups(plans []GroupPlan, copies map[int64][]store.ExportedCopy, rootWhy func(int64) string) []*Job {
	byGroup := map[GroupKey][]store.ExportedCopy{}
	for ex, cs := range copies {
		for _, c := range cs {
			k := GroupKey{Export: ex, Group: c.Group}
			byGroup[k] = append(byGroup[k], c)
		}
	}
	var jobs []*Job
	for _, p := range plans {
		j := &Job{Key: p.Key}
		if len(p.Lines) > 0 {
			j.Line = p.Lines[0]
		}
		group := byGroup[p.Key]
		for _, c := range group {
			j.Roots = append(j.Roots, c.RootPath)
		}
		if len(group) > 0 {
			j.Name, j.Size, j.Hash = path.Base(group[0].Path), group[0].Size, group[0].ReviewedHash
		}
		jobs = append(jobs, j)
		switch p.Status {
		case NotDecided:
			j.State = JobBlank
			continue
		case Refused:
			j.State, j.Reason = JobRefused, p.Reason
			continue
		}
		if len(group) == 0 {
			j.State, j.Reason = JobRefused, next.With("not in its export", next.ExportAgain, "")
			continue
		}
		checkGroup(j, p, group, rootWhy)
	}
	once(jobs)
	return jobs
}

// once makes each copy deleted, each set of records stored and each content made always by one group only. Two
// overlapping exports in one CSV hold the same group twice; the plan refuses them if their actions differ, and with
// the same actions the later group does only what the earlier one does not already do.
func once(jobs []*Job) {
	deleting := map[int64]GroupKey{}  // file -> the group deleting it
	recording := map[int64]GroupKey{} // file -> the group storing it as a record
	always := map[string]GroupKey{}   // content -> the group making it always
	where := func(k GroupKey) string {
		return "group " + strconv.FormatInt(k.Group, 10) + " of export #" + strconv.FormatInt(k.Export, 10)
	}
	for _, j := range jobs {
		if j.State != JobDelete && j.State != JobRecord {
			continue
		}
		if j.Always {
			if k, ok := always[j.Hash]; ok {
				j.State, j.Reason = JobDone, next.Text("the same content as "+where(k)+", which makes it always")
				continue
			}
			always[j.Hash] = j.Key
			continue
		}
		var del []store.ExportedCopy
		var earlier GroupKey
		for _, c := range j.Delete {
			if k, ok := deleting[c.FileID]; ok {
				earlier = k
				continue
			}
			deleting[c.FileID] = j.Key
			del = append(del, c)
		}
		if j.Records {
			k, ok := recording[j.Keep[0].FileID]
			same := ok
			for _, c := range j.Keep {
				same = same && recording[c.FileID] == k
			}
			if same {
				j.Records, earlier = false, k
			} else {
				for _, c := range j.Keep {
					recording[c.FileID] = j.Key
				}
			}
		}
		j.Delete = del
		switch {
		case len(del) > 0:
		case j.Records:
			j.State = JobRecord
		default:
			j.State, j.Reason = JobDone, next.Text("the same as "+where(earlier)+", which does it")
		}
	}
}

// checkGroup checks a decided group's copies against the disk and works out what is left to do.
func checkGroup(j *Job, p GroupPlan, group []store.ExportedCopy, rootWhy func(int64) string) {
	skip := func(c store.ExportedCopy, why next.Reason) {
		j.State, j.Reason, j.Root, j.Rel = JobSkipped, why, c.RootPath, c.Path
	}
	set := func(ids []int64) map[int64]bool {
		m := make(map[int64]bool, len(ids))
		for _, id := range ids {
			m[id] = true
		}
		return m
	}
	toKeep, toDelete, missing := set(p.Keep), set(p.Delete), set(p.Missing)
	var keep, del []store.ExportedCopy
	for _, c := range group {
		st, why := checkCopy(c, rootWhy)
		switch {
		case st == copyNot:
			skip(c, why)
			return
		case st == copyGone:
			j.Gone = append(j.Gone, GoneCopy{c, why.Text})
		case missing[c.FileID]:
			skip(c, next.With("its row was deleted from the CSV, but the file is still there", next.PutRowBack, ""))
			return
		case p.Always, toKeep[c.FileID]:
			keep = append(keep, c)
		case toDelete[c.FileID]:
			del = append(del, c)
		}
	}
	j.Keep, j.Delete = keep, del
	goneWhy := func(only map[int64]bool) string {
		var whys []string
		for _, g := range j.Gone {
			if (only == nil || only[g.FileID]) && !slices.Contains(whys, g.Why) {
				whys = append(whys, g.Why)
			}
		}
		return strings.Join(whys, ", ")
	}
	switch {
	case p.Always:
		j.Always = true
		switch {
		case len(keep) == 0:
			j.State, j.Reason = JobDone, next.Text("every copy is gone ("+goneWhy(nil)+")")
		case keep[0].Always:
			j.State, j.Reason = JobDone, next.Text("already done: the content is marked always")
		default:
			j.State = JobRecord
		}
		return
	case len(keep) == 0 && len(del) == 0:
		j.State, j.Reason = JobDone, next.Text("every copy is gone ("+goneWhy(nil)+")")
		return
	case len(keep) == 0:
		g := j.Gone[0]
		for _, c := range j.Gone {
			if toKeep[c.FileID] {
				g = c
				break
			}
		}
		skip(g.ExportedCopy, next.Text("no copy would be left: the copy to keep is gone ("+g.Why+")"))
		return
	}
	// A copy on a period policy with no file_date has a retention whose end is not known yet, which no copy kept can
	// be shown to outlast: it is not deleted until it has one (docs/design/named-retention-policies.md). Likewise a
	// copy on a policy with no value yet: its retention's length is not decided.
	for _, c := range del {
		switch {
		case c.NeedsFileDate():
			j.State, j.Reason, j.Root, j.Rel = JobRefused, next.Text("needs a file_date first: its policy "+c.Policy+" ("+
				c.PolicyValue+") counts from it"), c.RootPath, c.Path
			return
		case c.Policy != "" && c.PolicyValue == "":
			j.State, j.Reason, j.Root, j.Rel = JobRefused, next.With("its policy "+c.Policy+" has no value yet: give it "+
				"one first", next.SetPolicyValue, c.Policy), c.RootPath, c.Path
			return
		}
	}
	// The retention rule: a copy can be deleted only if a kept copy lasts at least as long, triggers included
	// (store.CopyLastsAtLeast).
	for _, c := range del {
		if !slices.ContainsFunc(keep, func(k store.ExportedCopy) bool {
			return store.CopyLastsAtLeast(k.FileItem, c.FileItem)
		}) {
			j.State, j.Reason, j.Root, j.Rel = JobRefused, next.Text("lasts longer ("+KeepNote(c.Candidate)+") than every "+
				"copy kept: keep it instead, or keep both"), c.RootPath, c.Path
			return
		}
	}
	j.Records = len(keep) >= 2 && !oneSet(keep)
	switch {
	case len(del) > 0:
		j.State = JobDelete
	case j.Records:
		j.State = JobRecord
	case len(keep) < len(p.Keep):
		// Records asked for, but one copy to keep is left: a set of one keeps nothing out.
		j.State, j.Reason = JobDone, next.Text("one copy to keep is left, the others gone ("+goneWhy(toKeep)+
			"): nothing to record")
	case len(j.Gone) == 0:
		j.State, j.Reason = JobDone, next.Text("already done: the "+strconv.Itoa(len(keep))+" copies are kept as separate files")
	default:
		j.State, j.Reason = JobDone, next.Text("already done: the copies to delete are gone ("+goneWhy(toDelete)+")")
	}
	if j.State != JobDelete {
		return
	}
	// Only when there is something to delete: a copy to keep must be readable, or it cannot be the copy kept (D4);
	// a copy to delete must be the only link to its file, or deleting it frees nothing.
	readable := false
	var unreadable store.ExportedCopy
	var why string
	for _, c := range keep {
		f, err := os.Open(c.AbsPath())
		if err == nil {
			f.Close()
			readable = true
			break
		}
		unreadable, why = c, store.ErrDetail(err)
	}
	if !readable {
		skip(unreadable, next.Text("cannot be read, so it cannot be the copy kept: "+why))
		return
	}
	for _, c := range del {
		if why, ok := dispose.OnlyLink(c.AbsPath()); !ok {
			skip(c, why)
			return
		}
	}
}

// oneSet reports whether the copies are already records of one set.
func oneSet(cs []store.ExportedCopy) bool {
	for _, c := range cs {
		if c.RecordSet == 0 || c.RecordSet != cs[0].RecordSet {
			return false
		}
	}
	return true
}

// KeepNote is a copy's retention as shown after its path: "until 2027-12-31", "forever", "after car-sold" (kept by
// a waiting trigger alone), "in force" (a period and a cover with no end), or nothing.
func KeepNote(c store.Candidate) string {
	switch k := c.KeepUntilCell(); {
	case k == "":
		return ""
	case k == store.Forever:
		return "forever"
	case c.Waiting(), c.InForce():
		return k
	}
	return "until " + c.KeepUntil
}

// Result is what carrying out one group did.
type Result struct {
	Deleted  int
	Freed    int64
	Recorded bool
	Skips    []Skip
	Whole    next.Reason // the group was skipped before anything was done, with this reason
}

// Skip is a copy not deleted at the last moment, or a group skipped whole (no Root or Rel).
type Skip struct {
	Root, Rel string
	Reason    next.Reason
	Failed    bool
}

// CarryOut does one group of state JobDelete or JobRecord (step 4): a content always or a set of records is stored;
// copies are deleted only after a kept copy is found on disk (never the last copy), each through d's check at the
// moment of deleting; each copy deleted gives its tags to the copies kept (store.Heir) as its deletion is recorded.
// now is the clock the decisions stored are dated with.
func CarryOut(ctx context.Context, s *store.Store, d *dispose.Disposer, j *Job, now func() time.Time) (Result, error) {
	var res Result
	if j.Always {
		if err := s.AddAlways(ctx, j.Hash, now()); err != nil {
			return res, err
		}
		res.Recorded = true
		return res, nil
	}
	if j.State == JobRecord {
		return res, recordSet(ctx, s, j, &res, now)
	}
	kept, why, err := findKept(ctx, j)
	if err != nil {
		return res, err
	}
	if kept == nil {
		res.Whole = why
		res.Skips = append(res.Skips, Skip{Reason: why.Prefix(j.Name + ": ")})
		return res, nil
	}
	// The retention rule, against the copy actually kept.
	for _, c := range j.Delete {
		if !store.CopyLastsAtLeast(kept.Candidate().FileItem, c.FileItem) {
			res.Whole = next.WithPaths("the copy kept, %p, does not last as long (%s)", next.None, "",
				at(kept.Candidate()), KeepNote(c.Candidate))
			res.Skips = append(res.Skips, Skip{Root: c.RootPath, Rel: c.Path, Reason: res.Whole})
			return res, nil
		}
	}
	for _, c := range j.Delete {
		c.Heirs = heirs(j.Keep)
		o, err := d.DeleteDuplicate(ctx, c.Candidate, kept)
		if o.Deleted {
			res.Deleted++
			res.Freed += c.Size
		} else if err == nil {
			res.Skips = append(res.Skips, Skip{c.RootPath, c.Path, o.Reason, o.Failed})
		}
		if err != nil {
			return res, err
		}
	}
	if j.Records {
		return res, recordSet(ctx, s, j, &res, now)
	}
	return res, nil
}

func recordSet(ctx context.Context, s *store.Store, j *Job, res *Result, now func() time.Time) error {
	var rc []store.RecordCopy
	for _, c := range j.Keep {
		rc = append(rc, store.RecordCopy{FileID: c.FileID, Hash: c.ReviewedHash})
	}
	if err := s.RecordSet(ctx, rc, now()); err != nil {
		return err
	}
	res.Recorded = true
	return nil
}

// findKept checks the copies to keep on disk, those that last at least as long as every copy to delete first, then
// longest retention first, and returns the first that is still the content exported, or why none is. A copy that is,
// on disk, the same file as a copy to delete never counts.
func findKept(ctx context.Context, j *Job) (*dispose.Kept, next.Reason, error) {
	keep := slices.Clone(j.Keep)
	outlasts := func(k store.ExportedCopy) bool {
		for _, c := range j.Delete {
			if !store.CopyLastsAtLeast(k.FileItem, c.FileItem) {
				return false
			}
		}
		return true
	}
	slices.SortStableFunc(keep, func(a, b store.ExportedCopy) int {
		oa, ob := outlasts(a), outlasts(b)
		switch {
		case oa && !ob:
			return -1
		case ob && !oa:
			return 1
		case store.LastsAtLeast(a.KeepUntil, b.KeepUntil) && !store.LastsAtLeast(b.KeepUntil, a.KeepUntil):
			return -1
		case store.LastsAtLeast(b.KeepUntil, a.KeepUntil) && !store.LastsAtLeast(a.KeepUntil, b.KeepUntil):
			return 1
		}
		return 0
	})
	var whys []next.Reason
copies:
	for _, k := range keep {
		kept, why, err := dispose.CheckKept(ctx, k.Candidate)
		if err != nil {
			return nil, next.Reason{}, err
		}
		if kept == nil {
			whys = append(whys, next.Cat(next.WithPaths("%p: ", next.None, "", at(k.Candidate)), why))
			continue
		}
		for _, c := range j.Delete {
			if same, err := dispose.SameFile(kept.Path(), c.AbsPath()); err == nil && same {
				whys = append(whys, next.WithPaths("%p: the same file as %p (a hard link or a bind mount)", next.None, "",
					at(k.Candidate), at(c.Candidate)))
				continue copies
			}
		}
		return kept, next.Reason{}, nil
	}
	// Each copy's reason in the parentheses; the first next step, if any, after them (they are alike: scan again).
	parts := []next.Reason{next.Text("no copy to keep could be checked, so none is deleted (")}
	for i, w := range whys {
		if i > 0 {
			parts = append(parts, next.Text("; "))
		}
		parts = append(parts, w)
	}
	return nil, next.Cat(append(parts, next.Text(")"))...), nil
}

// at is a copy's path, in its root, for a reason.
func at(c store.Candidate) next.Path { return next.Path{Root: c.RootPath, Rel: c.Path} }
