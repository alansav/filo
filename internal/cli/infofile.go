package cli

import (
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/alansav/filo/internal/info"
	"github.com/alansav/filo/internal/report"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/view"
)

// timeLeft says how far a date (YYYY-MM-DD) is from today: "in 2 years 2 months", "in 12 days", "today", or, once
// past, "1 year 3 months ago". Years and months while there is at least a month, days under a month.
func timeLeft(today, until string) string {
	t0, err0 := time.Parse(time.DateOnly, today)
	t1, err1 := time.Parse(time.DateOnly, until)
	if err0 != nil || err1 != nil {
		return ""
	}
	if t0.Equal(t1) {
		return "today"
	}
	past := t1.Before(t0)
	if past {
		t0, t1 = t1, t0
	}
	months := (t1.Year()-t0.Year())*12 + int(t1.Month()) - int(t0.Month())
	if t1.Day() < t0.Day() {
		months--
	}
	var span string
	if months >= 1 {
		y, m := months/12, months%12
		switch {
		case m == 0:
			span = view.Plural(int64(y), "year", "years")
		case y == 0:
			span = view.Plural(int64(m), "month", "months")
		default:
			span = view.Plural(int64(y), "year", "years") + " " + view.Plural(int64(m), "month", "months")
		}
	} else {
		span = view.Plural(int64(t1.Sub(t0).Hours()/24), "day", "days")
	}
	if past {
		return span + " ago"
	}
	return "in " + span
}

// renderFile writes the file: its title line (with [n/total] when total > 1), then its File, Retention, Tags (a regular
// file) and Copies parts, and with history every path it has had. today (YYYY-MM-DD) is for the time left.
func renderFile(v *view.Renderer, f info.File, n, total int, today string, history bool) {
	st, attention := f.Summary()
	dir := path.Dir(f.Path)
	if dir == "." {
		dir = ""
	}
	v.Subject(view.Subject{N: n, Total: total, Name: path.Base(f.Path), Status: st, Attention: attention,
		Facts: []string{report.Size(f.Size)}, Dir: store.AbsPath(f.RootPath, dir)})
	file, retention := fileFields(f, history), retentionFields(f, today)
	w := view.LabelWidth(file, retention)
	v.Part("File")
	v.Fields(w, file)
	v.Part("Retention")
	v.Fields(w, retention)
	if f.Kind == "file" {
		renderTags(v, f)
	}
	renderCopies(v, f)
	renderShared(v, f)
	if history {
		v.Part("Paths", view.Plural(int64(len(f.Paths)), "path", "paths")+", newest first")
		rows := make([]view.FileRow, len(f.Paths))
		for i, p := range f.Paths {
			rows[i] = view.FileRow{Root: p.RootPath, Rel: p.Path, Note: seen(p)}
		}
		v.Files(view.FileList{Rows: rows})
	}
}

// renderTags writes the file's tags: a part counting them ("Tags   2 tags", or "none"), then one tag a line, so a
// tag that holds the separator, or reads "none", cannot be mistaken. A file filo deleted keeps them in the register,
// though no listing shows them: the part says so.
func renderTags(v *view.Renderer, f info.File) {
	if len(f.Tags) == 0 {
		v.Part("Tags", "none")
		return
	}
	facts := []string{view.Plural(int64(len(f.Tags)), "tag", "tags")}
	if f.DeletedUTC != "" {
		facts = append(facts, "as when it was deleted")
	}
	v.Part("Tags", facts...)
	rows := make([]view.ListRow, len(f.Tags))
	for i, t := range f.Tags {
		rows[i] = view.ListRow{Name: t.String()}
	}
	v.List(rows)
}

// seen is when Filo saw a file at a path: "2026-11-12 to 2026-11-13", or "2026-11-13 to now".
func seen(p store.ShownPath) string {
	to := "now"
	if p.ToScan != 0 {
		to = info.Date(p.ToUTC)
	}
	return info.Date(p.FromUTC) + " to " + to
}

func fileFields(f info.File, history bool) []view.Field {
	pathField := view.Field{Label: "path", Value: f.AbsPath(), Path: true}
	switch f.Disk {
	case info.DiskGone:
		pathField.Attention = "not on disk"
	case info.DiskThere:
		pathField.Attention = "something is at this path now: run filo scan"
	case info.DiskNoRoot:
		pathField.Attention = "cannot be checked: " + f.DiskWhy
	case info.DiskError:
		pathField.Attention = "cannot be checked: " + f.DiskWhy
	}
	fields := []view.Field{pathField,
		{Label: "root", Value: f.RootPath, Path: true},
		{Label: "size", Value: report.Size(f.Size)},
	}
	if f.Kind == "symlink" {
		link := view.Field{Label: "link to", Value: f.LinkTarget}
		if f.LinkBroken {
			link.Attention = "broken"
		}
		fields = append(fields, link)
	}
	modified := view.Field{Label: "modified", Value: report.LocalTime(time.Unix(0, f.MtimeNS))}
	if f.Present {
		switch f.Disk {
		case info.DiskUnchanged:
			modified.Note = "unchanged since the last scan"
			if f.LastScanUTC != "" {
				modified.Note += " (" + info.Date(f.LastScanUTC) + ")"
			}
			if f.Kind == "file" && (f.Hash == "" || f.UnreadableSince != 0) {
				modified.Note += "; the next scan reads it again" // as a scan would: no content on record to trust
			}
		case info.DiskChanged:
			modified.Attention = "changed on disk since the last scan: run filo scan"
		}
	}
	fields = append(fields, modified)
	if f.Kind == "file" {
		sum := view.Field{Label: "sha256", Value: f.Hash}
		if f.Hash == "" {
			sum.Value = "none: never read"
		}
		switch f.Verify {
		case info.VerifyMatches:
			sum.Note = "content matches the register (read now)"
		case info.VerifyDiffers:
			sum.Attention = "differs from the register (read now)"
		case info.VerifyFailed:
			sum.Attention = "could not be read: " + f.VerifyWhy
		case info.VerifySkipped:
			sum.Note = "not read: no content to compare"
		}
		fields = append(fields, sum)
	}
	fields = append(fields, view.Field{Label: "first seen",
		Value: info.Date(f.FirstSeenUTC) + " (scan #" + strconv.FormatInt(f.FirstSeenScan, 10) + ")"})
	if len(f.Paths) > 1 && !history {
		p := f.Paths[1]
		moved := view.Field{Label: "moved from", Value: p.AbsPath(), Path: true, Note: seen(p)}
		if more := len(f.Paths) - 2; more > 0 {
			moved.Note += "   ... " + strconv.Itoa(more) + " more: --history"
		}
		fields = append(fields, moved)
	}
	return fields
}

func retentionFields(f info.File, today string) []view.Field {
	var status view.Field
	status.Label = "status"
	switch {
	case f.DeletedUTC != "":
		status.Value = "deleted by filo"
	case !f.Present:
		status.Attention = "missing: run filo scan, if it was moved"
	default:
		switch f.Status {
		case store.StatusKept:
			status.Value = "kept"
		case store.StatusForever:
			status.Value = "forever"
		case store.StatusWaiting:
			status.Value = "waiting for " + f.Trigger
		case store.StatusNoEnd:
			status.Value = "no end: its cover is still open"
		case store.StatusExpired:
			status.Attention = "expired: a deletion candidate (filo dispose)"
		case store.StatusChanged:
			status.Attention = "changed: past its retention, with other content than it was set on"
		case store.StatusUndated:
			status.Attention = "undated: no retention"
		case store.StatusNeedsFileDate:
			status.Attention = "needs a file_date: its policy " + f.Policy + " (" + f.PolicyValue + ") counts from one"
		case store.StatusPossibleMove:
			status.Attention = "possible move: it may be " + f.MoveFrom
		case store.StatusUnreadable:
			status.Attention = "unreadable since " + info.Date(f.UnreadableSinceUTC)
		}
	}
	fields := []view.Field{status}

	retention := view.Field{Label: "retention", Value: f.Retention}
	switch {
	case f.Policy != "":
		value := f.PolicyValue
		if value == "" {
			value = "no value yet"
		}
		retention.Value = f.Policy + " (" + value + ")"
		if f.RuleID != 0 {
			retention.Value += ", a policy set by rule " + path.Join(f.RuleDir, f.RulePattern)
		}
	case f.Retention == "":
		retention.Value = "none"
	}
	fields = append(fields, retention)
	if f.Trigger != "" {
		trigger := view.Field{Label: "trigger", Value: store.TriggerCell(f.Trigger, f.TriggerAfter), Note: "waiting"}
		if f.TriggerFired != "" {
			trigger.Note = "fired on " + f.TriggerFired
		}
		fields = append(fields, trigger)
	}
	if f.FileDate != "" {
		fields = append(fields, view.Field{Label: "file_date", Value: f.FileDate})
	}
	if c := f.Cover(); !c.IsZero() {
		fields = append(fields, view.Field{Label: "covers", Value: c.String()})
	}
	if f.Waiting() || f.NoEnd() {
		fields = append(fields, view.Field{Label: "keep_until", Value: f.KeepUntilCell()})
	} else if f.KeepUntil != "" {
		keep := view.Field{Label: "keep_until", Value: f.KeepUntil}
		if p := f.CoverPeriod(); p != "" {
			keep.Value += " (" + p + " after covers ends)"
		}
		if f.Present && f.KeepUntil != store.Forever {
			if left := timeLeft(today, f.KeepUntil); f.KeepUntil < today {
				keep.Attention = left
			} else {
				keep.Note = left
			}
		}
		fields = append(fields, keep)
	}
	if f.ReviewedUTC != "" {
		by := info.Date(f.ReviewedUTC)
		if f.ReviewedBy != "" {
			by += ", by filo " + commandName(f.ReviewedBy)
		}
		if f.Kind == "file" && f.ReviewedHash != "" && f.Hash != "" {
			if f.ReviewedHash == f.Hash {
				by += ", on this content"
			} else {
				by += ", on other content"
			}
		}
		fields = append(fields, view.Field{Label: "reviewed", Value: by})
	}
	return fields
}

func renderCopies(v *view.Renderer, f info.File) {
	if len(f.Copies) == 0 {
		return
	}
	facts := []string{view.Plural(int64(len(f.Copies)), "other file", "other files") + " with the same content"}
	switch {
	case !f.Present:
	case f.Excluded:
		facts = append(facts, "not counted: this file is under an excluded directory")
	case f.Always:
		facts = append(facts, "marked always: never a duplicate")
	case f.OneRecordSet:
		facts = append(facts, "kept as separate records")
	case f.CopiesInGroups:
		facts = append(facts, "counted as a duplicate")
	}
	v.Part("Copies", facts...)
	rows := make([]view.FileRow, len(f.Copies))
	for i, c := range f.Copies {
		note := "until " + c.KeepUntil
		switch {
		case c.Waiting(), c.NoEnd():
			note = c.KeepUntilCell()
		case c.KeepUntil == store.Forever:
			note = "kept forever"
		case c.KeepUntil == "":
			note = "no retention"
		}
		rows[i] = view.FileRow{Root: c.RootPath, Rel: c.Path, Note: note}
	}
	v.Files(view.FileList{Rows: rows})
}

// renderShared writes the decisions in effect from the devices sharing the file, each with where and when it came
// from; a conflict lists both sides, under the attention marker, until a new decision replaces them.
func renderShared(v *view.Renderer, f info.File) {
	if len(f.Shared) == 0 {
		return
	}
	conflicts := 0
	for _, d := range f.Shared {
		if d.Conflict {
			conflicts++
		}
	}
	facts := []string{view.Plural(int64(len(f.Shared)), "decision", "decisions")}
	if conflicts > 0 {
		facts = append(facts, "devices disagree: the safe side applies until a new decision")
	}
	v.Part("Shared", facts...)
	fields := make([]view.Field, len(f.Shared))
	for i, d := range f.Shared {
		value := d.Value
		if value == "" {
			value = "none"
			if strings.HasPrefix(d.What, "tag ") {
				value = "removed"
			}
		}
		fl := view.Field{Label: d.What, Value: value, Note: "from " + d.Device + ", " + shortTime(d.Decided)}
		if d.Conflict {
			fl.Attention = "in conflict"
		}
		fields[i] = fl
	}
	v.Fields(0, fields)
}

// recordedAs are the commands the register records by the names they had when the run was recorded, with the names
// they have now (docs/design/commands.md: renamed 2026-11-29).
var recordedAs = map[string]string{"set": "file set", "delete": "dispose", "policies": "retention",
	"filing": "rules apply"}

// commandName is how a recorded command (review_batches.command) is named now.
func commandName(recorded string) string {
	if now, ok := recordedAs[recorded]; ok {
		return now
	}
	return recorded
}
