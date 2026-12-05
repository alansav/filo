package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/share"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// filo journal (docs/design/sharing.md, "Commands"). With no subcommand it lists the
// synced directories with a journal, each with its devices, and the marks found, then the next step; add starts a
// journal (marks a directory), joins one marked on another device (after showing the devices there and asking), or
// confirms one moved there; remove leaves one; ignore stops a found mark being reported; trust, retire and restore
// act on a device, after asking.

const journalUsage = "filo journal [DIR] | add DIR [-y] [--dry-run] | remove DIR [-y] [--dry-run] | ignore DIR | " +
	"trust|untrust|retire DEVICE [DIR] [-y] [--dry-run] | restore DEVICE [-y] [--dry-run]"

func (e *env) journal(ctx context.Context, dbBefore string, args []string) error {
	sub, rest := rootsSub(args)
	switch sub {
	case "trust", "untrust", "retire", "restore":
		return e.journalDevice(ctx, dbBefore, sub, rest)
	case "", "add", "remove", "ignore":
	default:
		if _, err := os.Stat(sub); err != nil {
			return usageError{fmt.Sprintf("unknown journal command %q, and no directory of that name", sub)}
		}
		sub, rest = "", args // filo journal DIR
	}
	fl := e.flags("journal")
	db := dbFlag(fl, dbBefore)
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "journal", rest)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	n := 1
	switch {
	case sub == "" && len(pos) > 1:
		return usageError{"wrong number of arguments: " + journalUsage}
	case sub == "":
		n = len(pos)
	case len(pos) != 1:
		return usageError{"wrong number of arguments: " + journalUsage}
	}
	if (*yes || *dry) && sub != "add" && sub != "remove" {
		return usageError{"-y and --dry-run are for journal add, remove, trust, retire and restore"}
	}
	var abs string
	if n == 1 {
		if err := checkTilde("DIR", pos[0]); err != nil {
			return err
		}
		if abs, err = syncedDirArg(pos[0], sub != "remove" && sub != ""); err != nil {
			return err
		}
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	switch sub {
	case "add":
		return e.journalAdd(ctx, s, abs, *yes)
	case "remove":
		return e.journalRemove(ctx, s, abs, *yes)
	case "ignore":
		return e.journalIgnore(ctx, s, abs)
	}
	return e.journalList(ctx, s, abs)
}

// syncedDirArg is DIR made absolute, with symlinks resolved; it must be a directory on the disk if onDisk.
func syncedDirArg(arg string, onDisk bool) (string, error) {
	p, err := filepath.Abs(arg)
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	} else if onDisk {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	if onDisk {
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			return "", fmt.Errorf("%s is not a directory", p)
		}
	}
	return p, nil
}

// importAll reads every joined synced directory's journals before the command goes on (docs/design/sharing.md, Timing).
func (e *env) importAll(ctx context.Context, s *store.Store) (share.Report, error) {
	return share.Import(ctx, s, now())
}

// journalList is filo journal [DIR]: each synced directory with a journal (or DIR's), its devices, the marks found,
// then the next step to take.
func (e *env) journalList(ctx context.Context, s *store.Store, dir string) error {
	rep, err := e.importAll(ctx, s)
	if err != nil {
		return err
	}
	found, err := share.FoundMarks(ctx, s)
	if err != nil {
		return err
	}
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return err
	}
	r := e.view
	ignored := 0
	for _, d := range dirs {
		if d.State == store.SyncedIgnored {
			ignored++
		}
	}
	var shown []share.DirReport
	for _, dr := range rep.Dirs {
		if dir == "" || dr.Dir.Abs() == dir {
			shown = append(shown, dr)
		}
	}
	if dir != "" {
		if len(shown) == 0 {
			return fmt.Errorf("%s is not a joined synced directory (filo journal lists them)", dir)
		}
		rep.Dirs, found, ignored = shown, nil, 0
	}
	if len(rep.Dirs) == 0 && len(found) == 0 {
		r.Heading("Synced directories", view.Where{}, "none")
		r.Blank()
		r.Next("Next: filo journal add DIR starts a journal in a directory a sync service shares, or joins one " +
			"started on another device")
		return nil
	}
	facts := []string{report.Count(int64(len(rep.Dirs))) + " joined"}
	if len(found) > 0 {
		facts = append(facts, report.Count(int64(len(found)))+" found")
	}
	if ignored > 0 {
		facts = append(facts, report.Count(int64(ignored))+" ignored")
	}
	r.Heading("Synced directories", view.Where{}, facts...)
	devs, err := s.KnownDevices(ctx)
	if err != nil {
		return err
	}
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	for _, dr := range rep.Dirs {
		r.Blank()
		e.renderSyncedDir(dr, devs)
		in, err := s.KnownDevicesIn(ctx, dr.Dir.ID) // each device's standing in this journal
		if err != nil {
			return err
		}
		e.renderDevices(dr, me.ID, in)
	}
	e.renderFound(found)
	if next := journalNext(rep, found, me.ID, devs); next != "" {
		r.Blank()
		r.Next(next)
	}
	return nil
}

// deviceArg is how a command names device d: its name, or the start of its ID when another device known has the
// same name (names come from host names, and share.FindDevice refuses an ambiguous one).
func deviceArg(d store.KnownDevice, devs []store.KnownDevice) string {
	for _, o := range devs {
		if o.Dev != d.Dev && strings.EqualFold(o.Name, d.Name) {
			return d.Dev[:8]
		}
	}
	return shellQuote(d.Name)
}

// journalNext is the step filo journal suggests (docs/design/sharing.md, "Commands"): a
// mark found and not joined, then a device waiting for a decision, then a journal no other device has written to
// yet; "" when nothing waits.
func journalNext(rep share.Report, found []share.Found, me string, devs []store.KnownDevice) string {
	for _, f := range found {
		if f.Kind == share.FoundNew {
			return "Next: filo journal add " + shellQuote(f.Abs()) + " joins the journal found there"
		}
	}
	for _, dr := range rep.Dirs {
		if len(dr.Strange) > 0 {
			return "Next: filo journal trust " + deviceArg(dr.Strange[0], devs) + " " + shellQuote(dr.Dir.Abs()) + ", once its fingerprint matches filo device " +
				"on that device"
		}
	}
	for _, dr := range rep.Dirs {
		alone := true
		for _, j := range dr.Journals {
			if j.Dev != me && j.Seq > 0 {
				alone = false
			}
		}
		if alone {
			return "Next: once the sync service has copied " + shellQuote(dr.Dir.Abs()) + " (with its hidden " +
				journal.FiloDir + " directory), filo journal add " + shellQuote(dr.Dir.Abs()) + " on each other " +
				"device joins it"
		}
	}
	return ""
}

// renderSyncedDir writes one joined synced directory: its path and devices, then its problems and notes.
func (e *env) renderSyncedDir(dr share.DirReport, devs []store.KnownDevice) {
	r := e.view
	names := map[string]string{}
	for _, d := range devs {
		names[d.Dev] = d.Name
	}
	var facts []string
	n := 0
	for _, j := range dr.Journals {
		if j.Seq > 0 {
			n++
		}
	}
	facts = append(facts, report.Plural(int64(n), "device", "devices"))
	if len(dr.Strange) > 0 {
		facts = append(facts, report.Count(int64(len(dr.Strange)))+" not trusted")
	}
	r.Section(r.Tilde(dr.Dir.Abs()), facts...)
	if len(dr.Problems) == 0 && len(dr.Strange) == 0 && len(dr.Others) == 0 && dr.Conflicts == 0 {
		r.Count(view.Done, "no problems")
	}
	if dr.Conflicts > 0 {
		r.Count(view.Attention, report.Plural(int64(dr.Conflicts), "decision", "decisions")+" in conflict: the safe "+
			"side applies until a new decision; the export's conflict column shows them")
	}
	if dr.Waiting > 0 {
		r.Count(view.Neutral, report.Plural(int64(dr.Waiting), "decision waits", "decisions wait")+
			" for its file or content to arrive")
	}
	for _, p := range dr.Problems {
		r.Count(view.Attention, p)
	}
	for _, n := range dr.Notes {
		r.Count(view.Done, n)
	}
	for _, d := range dr.Strange {
		r.Count(view.Attention, fmt.Sprintf("%s (%s) shares decisions there but is not trusted: filo journal "+
			"trust %s %s", d.Name, d.Dev[:8], deviceArg(d, devs), shellQuote(dr.Dir.Abs())))
	}
	for _, o := range dr.Others {
		what := "not Filo's: left alone"
		if o.Note != "" {
			what = o.Note + ": left alone"
		}
		r.Count(view.Attention, filepath.Join(dr.Dir.Abs(), journal.FiloDir, o.Name)+": "+what)
	}
}

// renderFound writes the marks found that this device has neither joined nor ignored, each with what to do.
func (e *env) renderFound(found []share.Found) {
	if len(found) == 0 {
		return
	}
	r := e.view
	r.Blank()
	r.Section("Found", report.Count(int64(len(found))))
	for _, f := range found {
		p := r.Tilde(f.Abs())
		switch f.Kind {
		case share.FoundNew:
			r.Count(view.Attention, p+": a synced directory this device has not joined: filo journal add "+
				shellQuote(f.Abs())+" joins it, filo journal ignore "+shellQuote(f.Abs())+" stops this")
		case share.FoundMoved:
			r.Count(view.Attention, p+" holds the mark of "+r.Tilde(f.Of.Abs())+", which is gone from there: "+
				"if it moved, filo journal add "+shellQuote(f.Abs())+" says so")
		case share.FoundCopy:
			if f.Problem != "" {
				r.Count(view.Attention, p+" holds the mark of "+r.Tilde(f.Of.Abs())+": "+f.Problem)
				continue
			}
			r.Count(view.Attention, p+" is a copy of "+r.Tilde(f.Of.Abs())+" (its mark): not joined")
		case share.FoundNested:
			r.Count(view.Attention, p+" holds a mark, inside or around "+r.Tilde(f.Of.Abs())+": a synced "+
				"directory cannot hold another")
		default:
			r.Count(view.Attention, p+": "+f.Problem+"; look inside its "+journal.FiloDir+", and remove it if it "+
				"is not a synced directory's")
		}
	}
}

func (e *env) journalAdd(ctx context.Context, s *store.Store, abs string, yes bool) error {
	if _, err := e.importAll(ctx, s); err != nil {
		return err
	}
	t, err := share.Inspect(ctx, s, abs)
	if err != nil {
		return err
	}
	r := e.view
	switch {
	case t.Moved != nil:
		r.Heading("Synced directory moved?", view.Where{}, r.Tilde(t.Abs))
		r.Count(view.Neutral, "it holds the mark of "+r.Tilde(t.Moved.Abs())+", which is gone from there")
		if err := e.outputErr(); err != nil {
			return err
		}
		ok, err := e.confirmChange(ctx, "Record that "+r.Tilde(t.Moved.Abs())+" moved to "+r.Tilde(t.Abs)+"?",
			yes, nil)
		if err != nil || !ok {
			return err
		}
		if err := s.MoveSynced(ctx, t.Moved.ID, t.Root.ID, t.Rel); err != nil {
			return err
		}
		if _, err := e.importAll(ctx, s); err != nil {
			return err
		}
		r.Outcome("Moved", r.Tilde(t.Moved.Abs())+" → "+r.Tilde(t.Abs))
		return nil
	case t.Plan != nil:
		return e.journalJoin(ctx, s, t, yes)
	}
	if e.dryRun {
		r.Heading("Synced directory to mark", view.Where{}, r.Tilde(t.Abs))
		r.Count(view.Neutral, "its decisions would be shared through "+r.Tilde(filepath.Join(t.Abs, journal.FiloDir))+
			"/, which scans skip")
		// The rules above it, as the real run lists them (askRulesAbove asks nothing in a dry run).
		sd := store.SyncedDir{RootID: t.Root.ID, RootPath: t.Root.Path, Dir: t.Rel}
		above, err := rulesAbove(ctx, s, sd)
		if err != nil {
			return err
		}
		if err := e.askRulesAbove(ctx, s, sd, above, yes); err != nil {
			return err
		}
		r.Blank()
		r.Next("Dry run: nothing changed.")
		return nil
	}
	sd, problems, err := share.Mark(ctx, s, t, now())
	if err != nil {
		return err
	}
	for _, p := range problems {
		e.errorLine("warning: " + p)
	}
	r.Heading("Synced directory marked", view.Where{}, r.Tilde(sd.Abs()))
	r.Count(view.Neutral, "its decisions are shared through "+r.Tilde(filepath.Join(sd.Abs(), journal.FiloDir))+
		"/, which scans skip")
	above, err := rulesAbove(ctx, s, sd)
	if err != nil {
		return err
	}
	if err := e.askRulesAbove(ctx, s, sd, above, yes); err != nil {
		return err
	}
	r.Blank()
	r.Next("Next: once the sync service has copied it, with its hidden " + journal.FiloDir + " directory, filo journal add " +
		"DIR on each other device joins it; filo indexes add DIR browses its files by tag on every device")
	return nil
}

func (e *env) journalJoin(ctx context.Context, s *store.Store, t share.Target, yes bool) error {
	r := e.view
	p := t.Plan
	r.Heading("Join", view.Where{}, r.Tilde(t.Abs))
	r.Count(view.Neutral, fmt.Sprintf("a synced directory (ID %s), marked by %s on %s", p.SyncID[:8],
		p.MarkedByName(), shortTime(p.Marked)))
	r.Blank()
	r.Section("Devices sharing decisions there", report.Count(int64(len(p.Devices))))
	fields := make([]view.Field, 0, len(p.Devices))
	for _, d := range p.Devices {
		facts := []string{"first seen " + shortTime(d.Created)}
		if d.Seen != "" {
			facts = append(facts, "last seen "+shortTime(d.Seen))
		}
		facts = append(facts, report.Plural(int64(d.Lines), "line", "lines"))
		switch {
		case d.Self:
			facts = append(facts, "this device, before")
		case d.Trusted:
			facts = append(facts, "trusted already")
		}
		fields = append(fields, view.Field{Label: d.Name, Value: d.Fingerprint, Note: r.Join(facts...),
			Attention: d.Problem})
	}
	r.Fields(0, fields)
	for _, o := range p.Others {
		what := "not Filo's: left alone"
		if o.Note != "" {
			what = o.Note
		}
		r.Count(view.Attention, filepath.Join(t.Abs, journal.FiloDir, o.Name)+": "+what)
	}
	r.Blank()
	r.Paragraph(0, "Compare each fingerprint with filo device on that device. Joining trusts these devices: "+
		"the decisions they share there are taken in here.")
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChange(ctx, "Trust these devices and share decisions in "+r.Tilde(t.Abs)+"?", yes, nil)
	if err != nil || !ok {
		return err
	}
	sd, notes, err := share.Join(ctx, s, t, now())
	if err != nil {
		return err
	}
	if !yes {
		r.Blank()
	}
	r.Outcome("Joined", r.Tilde(sd.Abs()), report.Plural(int64(len(p.Devices)), "device", "devices")+" trusted")
	for _, n := range notes {
		r.Count(view.Attention, n)
	}
	above, err := rulesAbove(ctx, s, sd)
	if err != nil {
		return err
	}
	return e.askRulesAbove(ctx, s, sd, above, yes)
}

func (e *env) journalRemove(ctx context.Context, s *store.Store, abs string, yes bool) error {
	dirs, err := s.SyncedDirs(ctx)
	if err != nil {
		return err
	}
	var sd *store.SyncedDir
	for i, d := range dirs {
		if d.Abs() == abs {
			sd = &dirs[i]
		}
	}
	if sd == nil {
		return fmt.Errorf("%s is not a synced directory this device knows (filo journal lists them)", abs)
	}
	r := e.view
	if sd.State == store.SyncedIgnored {
		if e.dryRun {
			r.Heading("Forget that it is ignored", view.Where{}, r.Tilde(abs))
			r.Blank()
			r.Next("Dry run: nothing changed.")
			return nil
		}
		if err := s.RemoveSynced(ctx, sd.ID); err != nil {
			return err
		}
		r.Heading("No longer ignored", view.Where{}, r.Tilde(abs))
		return nil
	}
	r.Heading("Leave", view.Where{}, r.Tilde(abs))
	r.Count(view.Neutral, "this device stops sharing decisions there; its files and every journal stay as they are")
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChange(ctx, "Stop sharing decisions in "+r.Tilde(abs)+"?", yes, nil)
	if err != nil || !ok {
		return err
	}
	if err := s.RemoveSynced(ctx, sd.ID); err != nil {
		return err
	}
	if !yes {
		r.Blank()
	}
	r.Outcome("Left", r.Tilde(abs))
	return nil
}

func (e *env) journalIgnore(ctx context.Context, s *store.Store, abs string) error {
	if err := share.Ignore(ctx, s, abs, now()); err != nil {
		return err
	}
	r := e.view
	r.Heading("Ignored", view.Where{}, r.Tilde(abs))
	r.Count(view.Neutral, "its mark is no longer reported, here or in a copy; filo journal remove "+shellQuote(abs)+
		" undoes this")
	return nil
}

// shortTime is an RFC 3339 time as a date and minute, or as it is if it is not one.
func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}

// journalDevice is filo journal trust, untrust, retire and restore (sub): an act on one device, after asking; trust,
// untrust and retire in one synced directory's journal (DIR, which may be left out when the device is in one only).
func (e *env) journalDevice(ctx context.Context, dbBefore, sub string, args []string) error {
	fl := e.flags("journal " + sub)
	db := dbFlag(fl, dbBefore)
	yes := yesFlag(fl)
	dry := dryRunFlag(fl)
	pos, err := e.parse(fl, "journal", args)
	if err != nil {
		return err
	}
	e.dryRun = *dry
	if len(pos) < 1 || len(pos) > 2 || (sub == "restore" && len(pos) != 1) {
		return usageError{"wrong number of arguments: " + journalUsage}
	}
	dirArg := ""
	if len(pos) == 2 {
		if err := checkTilde("DIR", pos[1]); err != nil {
			return err
		}
		dirArg = pos[1]
	}
	s, err := e.open(ctx, *db)
	if err != nil {
		return err
	}
	defer e.closeStore(s)
	if _, err := e.importAll(ctx, s); err != nil {
		return err
	}
	if sub == "restore" {
		return e.journalRestore(ctx, s, pos[0], *yes)
	}
	kd, err := share.FindDevice(ctx, s, pos[0])
	if err != nil {
		return err
	}
	sd, err := deviceDir(ctx, s, kd, dirArg)
	if err != nil {
		return err
	}
	if kd, err = share.DeviceIn(ctx, s, kd, sd); err != nil {
		return err
	}
	switch sub {
	case "trust":
		return e.journalTrust(ctx, s, kd, sd, *yes)
	case "untrust":
		return e.journalUntrust(ctx, s, kd, sd, *yes)
	}
	return e.journalRetire(ctx, s, kd, sd, *yes)
}

// deviceDir is the synced directory a trust, untrust or retire acts in: DIR when given (a synced directory this
// device joined), or else the one synced directory where kd has a journal.
func deviceDir(ctx context.Context, s *store.Store, kd store.KnownDevice, dirArg string) (store.SyncedDir, error) {
	if dirArg != "" {
		abs, err := syncedDirArg(dirArg, false)
		if err != nil {
			return store.SyncedDir{}, err
		}
		dirs, err := s.SyncedDirs(ctx)
		if err != nil {
			return store.SyncedDir{}, err
		}
		for _, d := range dirs {
			if d.Abs() == abs && d.State == store.SyncedJoined {
				return d, nil
			}
		}
		return store.SyncedDir{}, fmt.Errorf("%s is not a synced directory this device joined (filo journal lists them)", abs)
	}
	in, err := share.Where(ctx, s, kd.Dev)
	if err != nil {
		return store.SyncedDir{}, err
	}
	switch len(in) {
	case 0:
		return store.SyncedDir{}, fmt.Errorf("%s has no journal in a synced directory this device joined", kd.Name)
	case 1:
		return in[0], nil
	}
	return store.SyncedDir{}, usageError{fmt.Sprintf("%s has a journal in %d synced directories: give the DIR "+
		"(trust is per synced directory; filo journal lists them)", kd.Name, len(in))}
}

// journalOrder is the order filo journal lists a synced directory's devices in (docs/design/sharing.md,
// "Commands"): this device first, then the others by name, by ID where names are the same. It sorts a copy.
func journalOrder(js []store.JournalState, me string, byDev map[string]store.KnownDevice) []store.JournalState {
	out := slices.Clone(js)
	slices.SortFunc(out, func(a, b store.JournalState) int {
		switch {
		case a.Dev == b.Dev:
			return 0
		case a.Dev == me:
			return -1
		case b.Dev == me:
			return 1
		}
		if c := strings.Compare(byDev[a.Dev].Name, byDev[b.Dev].Name); c != 0 {
			return c
		}
		return strings.Compare(a.Dev, b.Dev)
	})
	return out
}

// renderDevices writes the devices of one synced directory: each one's name and key fingerprint, whether it is
// trusted (and who vouched for it), when it last ran there, and whether it has this device's latest decisions.
func (e *env) renderDevices(dr share.DirReport, me string, devs []store.KnownDevice) {
	r := e.view
	byDev := map[string]store.KnownDevice{}
	for _, d := range devs {
		byDev[d.Dev] = d
	}
	mine := int64(0)
	for _, j := range dr.Journals {
		if j.Dev == me {
			mine = j.Seq
		}
	}
	var fields []view.Field
	for _, j := range journalOrder(dr.Journals, me, byDev) {
		if j.Seq == 0 && j.Dev != me {
			continue // only its standing here (vouched for): no journal of its read yet
		}
		kd := byDev[j.Dev]
		facts := []string{j.Dev[:8]}
		switch {
		case j.Dev == me:
			facts = append(facts, "this device")
		case j.RetiredSeq > 0:
			facts = append(facts, "retired by "+nameIn(byDev, kd.RetiredBy))
		case kd.Untrusted():
			facts = append(facts, "untrusted by "+nameIn(byDev, kd.UntrustedBy))
		case kd.VouchedBy != "":
			facts = append(facts, "trusted, vouched for by "+nameIn(byDev, kd.VouchedBy))
		case kd.Trusted():
			facts = append(facts, "trusted")
		}
		st, seen := dr.Status[j.Dev]
		if seen {
			facts = append(facts, "last seen "+shortTime(st.Seen))
		}
		facts = append(facts, report.Plural(j.Seq, "line", "lines"))
		if j.Dev != me && j.RetiredSeq == 0 && seen {
			switch got := st.Applied[me]; {
			case got >= mine:
				facts = append(facts, "has this device's latest")
			case got == 0:
				facts = append(facts, "has none of this device's lines yet")
			default:
				facts = append(facts, fmt.Sprintf("has this device's lines to %d of %d", got, mine))
			}
		}
		fp := ""
		if k, err := decodeKey(kd.Key); err == nil {
			fp = k
		}
		fields = append(fields, view.Field{Label: kd.Name, Value: fp, Note: r.Join(facts...), Attention: j.Problem})
	}
	for _, d := range dr.Strange {
		fp, _ := decodeKey(d.Key)
		fields = append(fields, view.Field{Label: d.Name, Value: fp, Note: r.Join(d.Dev[:8], "not trusted")})
	}
	r.Fields(2, fields)
}

func nameIn(devs map[string]store.KnownDevice, dev string) string {
	if d, ok := devs[dev]; ok {
		return d.Name
	}
	return dev
}

func (e *env) journalTrust(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir,
	yes bool) error {
	if kd.Trusted() {
		return fmt.Errorf("%s is trusted in %s already", kd.Name, sd.Abs())
	}
	r := e.view
	fp, err := decodeKey(kd.Key)
	if err != nil {
		return err
	}
	r.Heading("Trust", view.Where{}, kd.Name, "in "+r.Tilde(sd.Abs()))
	r.Fields(0, []view.Field{{Label: "ID", Value: kd.Dev}, {Label: "fingerprint", Value: fp,
		Note: "compare it with filo device on " + kd.Name}})
	r.Paragraph(0, "Trusting it here takes in the decisions it shares in this synced directory, and vouches for it "+
		"here: your other devices that trust this one here trust it too. It gives it nothing in any other synced "+
		"directory.")
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChange(ctx, "Trust "+kd.Name+" in "+r.Tilde(sd.Abs())+"?", yes, nil)
	if err != nil || !ok {
		return err
	}
	terr := share.Trust(ctx, s, kd, sd, now())
	if _, err := e.importAll(ctx, s); err != nil {
		return err
	}
	if !yes {
		r.Blank()
	}
	if terr != nil {
		r.Outcome("Trusted", kd.Name, "in "+r.Tilde(sd.Abs()))
		return fmt.Errorf("the vouch was not written: %w", terr)
	}
	r.Outcome("Trusted", kd.Name, "in "+r.Tilde(sd.Abs()))
	return nil
}

// journalUntrust is filo journal untrust DEVICE [DIR]: the device is not trusted in that synced directory, on
// purpose (docs/design/sharing.md, "Trust, per journal").
func (e *env) journalUntrust(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir,
	yes bool) error {
	r := e.view
	r.Heading("Untrust", view.Where{}, kd.Name, kd.Dev[:8], "in "+r.Tilde(sd.Abs()))
	r.Paragraph(0, "Its decisions taken in so far stay. Anything it writes in this synced directory from now on is "+
		"refused, here and on your other devices that read this one's journal there, and it is no longer reported "+
		"as waiting for a decision. Devices trusted there only because it vouched for them are not trusted either. "+
		"filo journal trust undoes it.")
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChange(ctx, "Untrust "+kd.Name+" in "+r.Tilde(sd.Abs())+"?", yes, nil)
	if err != nil || !ok {
		return err
	}
	lost, uerr := share.Untrust(ctx, s, kd, sd, now())
	if uerr != nil && !errors.Is(uerr, share.ErrLineNotWritten) {
		return uerr // refused: nothing recorded
	}
	if uerr != nil {
		uerr = fmt.Errorf("%w (run filo journal untrust again to write it)", uerr)
	}
	if !yes {
		r.Blank()
	}
	r.Outcome("Untrusted", kd.Name, "in "+r.Tilde(sd.Abs()))
	for _, d := range lost {
		r.Count(view.Attention, d.Name+" was trusted only because "+kd.Name+" vouched for it: no longer trusted here "+
			"(filo journal trust "+d.Dev[:8]+" "+shellQuote(sd.Abs())+" trusts it again)")
	}
	return uerr
}

func (e *env) journalRetire(ctx context.Context, s *store.Store, kd store.KnownDevice, sd store.SyncedDir,
	yes bool) error {
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	switch {
	case kd.Dev == me.ID:
		return errors.New("this device cannot retire itself: retire it from another device")
	case kd.Retired():
		return fmt.Errorf("%s is retired in %s already", kd.Name, sd.Abs())
	}
	r := e.view
	r.Heading("Retire", view.Where{}, kd.Name, kd.Dev[:8], "in "+r.Tilde(sd.Abs()))
	r.Paragraph(0, "For a device that is gone. Its decisions so far stay. Anything it writes in this synced "+
		"directory from now on is refused, here and on your other devices; its journal is never deleted. If it is "+
		"still in use, it must join again as a new device (filo device new there); for one still in use that "+
		"should no longer decide here, filo journal untrust.")
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChange(ctx, "Retire "+kd.Name+" in "+r.Tilde(sd.Abs())+"?", yes, nil)
	if err != nil || !ok {
		return err
	}
	if err := share.Retire(ctx, s, kd, sd, now()); err != nil {
		return err
	}
	if !yes {
		r.Blank()
	}
	r.Outcome("Retired", kd.Name, "in "+r.Tilde(sd.Abs()))
	return nil
}

// syncedAfterScan notes the marks the scans found and reads the journals, then says in one line what needs the
// person, if anything (filo journal has the rest). A problem here never fails the scan.
func (e *env) syncedAfterScan(ctx context.Context, s *store.Store, sums []scannedRoot) {
	now := now()
	for _, sr := range sums {
		root, err := s.RootAt(ctx, sr.root)
		if err != nil {
			continue
		}
		if err := share.NoteMarks(ctx, s, root, sr.scope, sr.filoDirs, now); err != nil {
			e.errorLine("warning: noting the synced directories found: " + err.Error())
		}
	}
	rep, err := e.importAll(ctx, s)
	if err != nil {
		e.errorLine("warning: reading the synced directories' journals: " + err.Error())
		return
	}
	found, err := share.FoundMarks(ctx, s)
	if err != nil {
		return
	}
	strange, conflicts := 0, 0
	for _, d := range rep.Dirs {
		strange += len(d.Strange)
		conflicts += d.Conflicts
	}
	var facts []string
	if n := rep.Problems(); n > 0 {
		facts = append(facts, report.Plural(int64(n), "problem", "problems"))
	}
	if strange > 0 {
		facts = append(facts, report.Plural(int64(strange), "device not trusted", "devices not trusted"))
	}
	if conflicts > 0 {
		facts = append(facts, report.Plural(int64(conflicts), "decision in conflict", "decisions in conflict"))
	}
	if len(found) > 0 {
		facts = append(facts, report.Plural(int64(len(found)), "mark found", "marks found"))
	}
	if len(facts) == 0 {
		return
	}
	r := e.view
	r.Blank()
	r.Outcome("Synced", facts...)
	r.Next("Next: filo journal")
}

// scannedRoot is what syncedAfterScan needs of one scan: where it was, and the directories holding .filo.
type scannedRoot struct {
	root, scope string
	filoDirs    []string
}

// syncedReport writes the report's Synced part: each joined synced directory's problems, and the marks found.
func (e *env) syncedReport(ctx context.Context, s *store.Store) error {
	rep, err := e.importAll(ctx, s)
	if err != nil {
		return err
	}
	found, err := share.FoundMarks(ctx, s)
	if err != nil {
		return err
	}
	if len(rep.Dirs) == 0 && len(found) == 0 {
		return nil
	}
	devs, err := s.KnownDevices(ctx)
	if err != nil {
		return err
	}
	r := e.view
	r.Blank()
	r.Section("Synced", report.Count(int64(len(rep.Dirs)))+" joined")
	for _, dr := range rep.Dirs {
		e.renderSyncedDir(dr, devs)
	}
	e.renderFound(found)
	return nil
}

// decodeKey is a device's key fingerprint from its stored public key.
func decodeKey(key string) (string, error) { return share.FingerprintOf(key) }

// notSeenAfter is how long a trusted device may go unseen in its synced directories before every command warns
// about it, and how long a "no" to retiring it lasts (docs/design/sharing.md, Timing).
const notSeenAfter = 30 * 24 * time.Hour

// warnNotSeen warns about each trusted device (not this one, not retired) not seen for notSeenAfter in any synced
// directory it shares, unless the question was put off; in a terminal it asks whether to retire it, saying what that
// means. A no, or no terminal, puts the question off for notSeenAfter on this device; -y never answers it.
func (e *env) warnNotSeen(ctx context.Context, s *store.Store, rep share.Report) error {
	if len(rep.Dirs) == 0 {
		return nil
	}
	me, err := s.Device(ctx)
	if err != nil {
		return err
	}
	now := now()
	last := map[string]time.Time{} // each device's latest sign of life, in any synced directory
	for _, dr := range rep.Dirs {
		for _, j := range dr.Journals {
			if j.Dev == me.ID || j.RetiredSeq > 0 {
				continue
			}
			if t, ok := lastSign(dr, j); ok && t.After(last[j.Dev]) {
				last[j.Dev] = t // no known time at all: never warned about as unseen
			}
		}
	}
	devs, err := s.KnownDevices(ctx)
	if err != nil {
		return err
	}
	for _, kd := range devs {
		seen, ok := last[kd.Dev]
		if !ok || !kd.Trusted() || kd.Retired() || now.Sub(seen) < notSeenAfter {
			continue
		}
		if until, err := time.Parse(time.RFC3339, kd.SnoozedUntil); err == nil && now.Before(until) {
			continue
		}
		e.errorLine(fmt.Sprintf("%s has not been seen in its synced directories for %s: if it is gone, filo "+
			"journal retire %s DIR, in each synced directory where it is", kd.Name, howLong(now.Sub(seen)), kd.Name))
		retire := false
		if e.canPrompt() && !e.dryRun { // a dry run asks nothing it would act on
			r := e.view
			r.Paragraph(0, fmt.Sprintf("Retiring %s keeps every decision it made; anything it writes from now on "+
				"is refused, here and on every device that trusts this one. If it is still in use, it then has to "+
				"join again as a new device.", kd.Name))
			if retire, err = e.askOne(ctx, "Retire "+kd.Name+"?", nil); err != nil {
				return err
			}
		}
		if retire {
			in, err := share.Where(ctx, s, kd.Dev)
			if err != nil {
				return err
			}
			for _, sd := range in { // a device gone is retired in every synced directory where it has a journal
				d, err := share.DeviceIn(ctx, s, kd, sd)
				if err != nil {
					return err
				}
				if d.Retired() {
					continue
				}
				if err := share.Retire(ctx, s, d, sd, now); err != nil {
					return err
				}
			}
			e.view.Next(kd.Name + " retired.")
			continue
		}
		if e.dryRun { // a dry run writes nothing, a snooze neither: the warning comes again on the next run
			continue
		}
		kd.SnoozedUntil = now.Add(notSeenAfter).UTC().Format(time.RFC3339)
		if _, err := s.ApplySynced(ctx, store.SyncedChange{Devices: []store.KnownDevice{kd}}); err != nil {
			return err
		}
	}
	return nil
}

// lastSign is the latest sign of life of journal j's device in synced directory dr: its status file's time, or else
// its last line's; false when neither can be read.
func lastSign(dr share.DirReport, j store.JournalState) (time.Time, bool) {
	if st, ok := dr.Status[j.Dev]; ok {
		if t, err := time.Parse(time.RFC3339, st.Seen); err == nil {
			return t, true
		}
	}
	if l, err := journal.Parse(j.Last); err == nil {
		if t, err := time.Parse(time.RFC3339, l.Time); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// takeOwnRestored takes this device's own newer journal lines in without asking in each synced directory whose
// restored mark the register carries (put back by filo snapshots restore; docs/design/sharing.md, Identity cases), so
// a timer does not stall on the question, and clears a directory's mark once this run has read it: only the first
// sync that reads it after a restore is spared the question, and copy detection stays for every other case. A
// directory not read this run (not found, not mounted) keeps its mark; a mark of a directory no longer joined is
// cleared. Said on stderr, as the other notes of an import, so a timer's log keeps it. A synced directory where the
// lines cannot be taken in (a fork: two machines write as this device) is warned about and left as it is, so
// askAhead asks about it as about any other. A dry run changes nothing and leaves the marks. It returns the report as
// it is after.
func (e *env) takeOwnRestored(ctx context.Context, s *store.Store, rep share.Report) (share.Report, error) {
	if e.dryRun || e.cmd == "__complete" {
		return rep, nil
	}
	marked, err := s.Restored(ctx)
	if err != nil || len(marked) == 0 {
		return rep, err
	}
	taken := false
	joined := map[string]bool{}
	for _, dr := range rep.Dirs {
		id := dr.Dir.SyncID
		joined[id] = true
		if !marked[id] || !dr.Read {
			continue
		}
		if dr.Ahead {
			n, problems, err := takeOwn(ctx, s, dr.Dir, now())
			if err != nil {
				e.errorLine("warning: " + e.view.Tilde(dr.Dir.Abs()) + ": " + err.Error())
			} else {
				e.errorLine(report.Plural(int64(n), "line", "lines") + " of this device's taken in, in " +
					e.view.Tilde(dr.Dir.Abs()) + ": the register was restored from a snapshot")
				for _, p := range problems {
					e.errorLine("warning: " + p)
				}
				taken = true
			}
		}
		if err := s.ClearRestored(ctx, id); err != nil {
			return rep, err
		}
	}
	for id := range marked {
		if !joined[id] {
			if err := s.ClearRestored(ctx, id); err != nil {
				return rep, err
			}
		}
	}
	if !taken {
		return rep, nil
	}
	return e.importAll(ctx, s)
}

// takeOwn is share.TakeOwn (a variable so a test can make it fail).
var takeOwn = share.TakeOwn

// askAhead asks, for each synced directory where this device's journal holds lines its register does not, which it
// is (docs/design/sharing.md, Identity cases): the register was restored from a snapshot or a backup (those lines are
// this device's decisions made after it: taken in), or it was copied from another machine (this register needs a new
// device ID, and to be trusted again). Later, or no terminal, leaves it: nothing is written there meanwhile, and
// filo journal says so. It returns the report as it is after.
func (e *env) askAhead(ctx context.Context, s *store.Store, rep share.Report) (share.Report, error) {
	if !e.canPrompt() || e.cmd == "__complete" || e.dryRun {
		return rep, nil
	}
	var ahead []store.SyncedDir
	for _, dr := range rep.Dirs {
		if dr.Ahead {
			ahead = append(ahead, dr.Dir)
		}
	}
	if len(ahead) == 0 {
		return rep, nil
	}
	r := e.view
	for _, sd := range ahead {
		r.Note(view.Attention, "this device's journal in "+r.Tilde(sd.Abs())+" holds lines this register does not")
	}
	r.Paragraph(0, "Either the register was restored from a snapshot or a backup, and those lines are decisions "+
		"this device made since (take them in), or it was copied from another machine, which writes as this device "+
		"(give this register a new device ID; the other devices then trust it again).")
	if err := e.outputErr(); err != nil {
		return rep, err
	}
	pr := newPrompter(e.stdin)
	pr.end, pr.check = r.Blank, e.outputErr
	choice, err := e.askChoice(ctx, pr, "Was this register restored, or copied?", []view.Choice{
		{Key: "r", Word: "restored"}, {Key: "c", Word: "copied"}, {Key: "l", Word: "later"}}, "l")
	pr.close()
	if err != nil {
		return rep, err
	}
	switch choice {
	case "r":
		for _, sd := range ahead {
			n, problems, err := share.TakeOwn(ctx, s, sd, now())
			if err != nil {
				return rep, err
			}
			r.Count(view.Done, report.Plural(int64(n), "line", "lines")+" of this device's taken in, in "+
				r.Tilde(sd.Abs()))
			for _, p := range problems {
				r.Count(view.Attention, p)
			}
		}
	case "c":
		d, err := s.NewDeviceIdentity(ctx)
		if err != nil {
			return rep, err
		}
		r.Count(view.Done, "this register is now a new device, "+d.ID[:8]+"; on another device, once its journal "+
			"is there: filo journal trust "+d.ID[:8])
	default:
		return rep, nil
	}
	return e.importAll(ctx, s)
}

// journalRestore writes back device DEVICE's journal where it is lost or cut short, from the lines this register keeps
// of it, after showing where and asking (or -y).
func (e *env) journalRestore(ctx context.Context, s *store.Store, arg string, yes bool) error {
	kd, err := share.FindDevice(ctx, s, arg)
	if err != nil {
		return err
	}
	if me, err := s.Device(ctx); err != nil {
		return err
	} else if kd.Dev == me.ID {
		return errors.New("this is this device: its journal is written back by its own runs where it writes " +
			"(where it was retired, it writes nothing)")
	}
	in, err := share.Where(ctx, s, kd.Dev)
	if err != nil {
		return err
	}
	var need []store.SyncedDir
	for _, sd := range in {
		ok, err := share.NeedsRestore(ctx, s, sd, kd.Dev)
		if err != nil {
			return err
		}
		if ok {
			need = append(need, sd)
		}
	}
	r := e.view
	if len(need) == 0 {
		r.Heading("Nothing to restore", view.Where{}, kd.Name, "its journal is whole in every synced directory")
		return nil
	}
	r.Heading("Restore", view.Where{}, kd.Name, report.Plural(int64(len(need)), "journal", "journals"))
	for _, sd := range need {
		r.Count(view.Neutral, "write back its journal in "+r.Tilde(sd.Abs())+", from this register's copy")
	}
	if err := e.outputErr(); err != nil {
		return err
	}
	ok, err := e.confirmChange(ctx, "Write back "+kd.Name+"'s journal?", yes, nil)
	if err != nil || !ok {
		return err
	}
	done, err := share.Restore(ctx, s, kd, need)
	if err != nil {
		return err
	}
	if !yes {
		r.Blank()
	}
	r.Outcome("Restored", kd.Name, report.Plural(int64(len(done)), "journal", "journals"))
	return nil
}
