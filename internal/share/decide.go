package share

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/alansav/filo/internal/covers"
	"github.com/alansav/filo/internal/device"
	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/retention"
	"github.com/alansav/filo/internal/ruleid"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/tags"
)

// Kinds of file decision lines (docs/design/sharing.md, What is shared).
const (
	KindDate      = "date"      // a file's file_date
	KindRetention = "retention" // a file's retention: its own, or the name of its policy
	KindTag       = "tag"       // one tag on a file, added or removed
	KindTrigger   = "trigger"   // a file's trigger cell: NAME or PERIOD after NAME ("": none)
	KindCovers    = "covers"    // the dates a file covers, in their shortest spelling ("": none)
	KindQuestion  = "question"  // a question waiting about a file: the rule's shared ID ("": answered or dropped)
)

// coversVersion is the journal format a covers line is written in, and at least the one it must be read in: a build
// reading only version 1 would skip it, and so count a period from file_date alone, an end sooner than the cover
// allows; version 2 makes it stop reading that journal instead (docs/design/covers.md, Sharing).
const coversVersion = 2

// lineVersion is the journal format a line of kind is written in.
func lineVersion(kind string) int {
	if kind == KindCovers {
		return coversVersion
	}
	return journal.Version1
}

// Keys of the things a file decision decides: one file's date, its retention, or one of its tags.
const (
	keyDate      = "date"
	keyRetention = "retention"
	keyTrigger   = "trigger"
	keyCovers    = "covers"
	keyTagPrefix = "tag:"
	// keyQuestionPrefix and the field (as the register spells it: store.QuestionCovers, "tag:due") is a question's.
	keyQuestionPrefix = "question:"
)

// Ref names a line in a journal: a decision a new one replaces.
type Ref struct {
	Dev string `json:"dev"`
	Seq int64  `json:"seq"`
}

// FileBody is the body of a file decision line: the file's shared ID, its content and path (relative to the synced
// directory's top) when it was decided, the decisions it replaces, and the decision: the date or the retention ("":
// cleared), or for a tag line the tag as spelled and, as the value, the same when it is added or "" when it is
// removed.
type FileBody struct {
	File     string `json:"file"`
	Hash     string `json:"hash"`
	Path     string `json:"path"`
	Replaces []Ref  `json:"replaces"`
	Value    string `json:"value"`
	Tag      string `json:"tag,omitempty"`
	What     string `json:"what,omitempty"`  // a fact line: place or deleted
	Field    string `json:"field,omitempty"` // a question line: the field waiting
}

// IsFileKind reports whether a line of kind is a file decision.
func IsFileKind(kind string) bool {
	return kind == KindDate || kind == KindRetention || kind == KindTag || kind == KindFact || kind == KindTrigger ||
		kind == KindCovers || kind == KindQuestion
}

// tagKey is the key a tag's decisions share: its key and folded value, so one tag in any case is one thing decided.
func tagKey(t tags.Tag) string { return keyTagPrefix + t.Key + ":" + t.Folded() }

// readDecision reads a file decision line of synced directory id, checking every part: a line that does not check
// is refused (an error), never applied.
func readDecision(id int64, l journal.Line) (store.Decision, []store.LineRef, error) {
	var b FileBody
	if err := l.Body(&b); err != nil {
		return store.Decision{}, nil, err
	}
	switch {
	case !device.ValidID(b.File):
		return store.Decision{}, nil, errors.New("not a file's shared ID")
	case b.Hash != "" && !validHash(b.Hash):
		return store.Decision{}, nil, errors.New("not a content hash")
	}
	if err := journal.CheckPath(b.Path); err != nil {
		return store.Decision{}, nil, err
	}
	d := store.Decision{SyncedID: id, Dev: l.Dev, Seq: l.Seq, FID: b.File, Hash: b.Hash, Path: b.Path, Value: b.Value,
		Current: true}
	switch l.Kind {
	case KindDate:
		d.Key = keyDate
		if b.Value != "" {
			if _, err := retention.ParseDate(b.Value); err != nil {
				return store.Decision{}, nil, err
			}
		}
	case KindRetention:
		d.Key = keyRetention
		if b.Value != "" && !store.IsPolicyRef(b.Value) {
			if _, err := retention.ParseRetention(b.Value); err != nil {
				return store.Decision{}, nil, err
			}
		}
		if store.IsPolicyRef(b.Value) {
			if _, err := store.PolicyName(b.Value); err != nil {
				return store.Decision{}, nil, err
			}
		}
	case KindTrigger:
		d.Key = keyTrigger
		name, after, err := store.ParseTriggerCell(b.Value)
		if err != nil {
			return store.Decision{}, nil, err
		}
		if cell := store.TriggerCell(name, after); cell != b.Value {
			return store.Decision{}, nil, fmt.Errorf("a trigger cell not as Filo writes it: %q", b.Value)
		}
	case KindCovers:
		d.Key = keyCovers
		if l.V < coversVersion {
			return store.Decision{}, nil, fmt.Errorf("a covers line in format version %d, not %d", l.V, coversVersion)
		}
		if b.Value != "" {
			c, err := covers.Parse(b.Value)
			if err != nil {
				return store.Decision{}, nil, err
			}
			if c.String() != b.Value {
				return store.Decision{}, nil, fmt.Errorf("a cover not as Filo writes it: %q", b.Value)
			}
		}
	case KindFact:
		switch b.What {
		case "place", "deleted":
			d.Key = "fact:" + b.What
		default:
			return store.Decision{}, nil, errors.New("not a fact")
		}
	case KindQuestion:
		if !store.ValidQuestionField(b.Field) {
			return store.Decision{}, nil, fmt.Errorf("not a field a question waits on: %q", b.Field)
		}
		if b.Value != "" && !ruleid.Valid(b.Value) {
			return store.Decision{}, nil, fmt.Errorf("not a rule's shared ID: %q", b.Value)
		}
		d.Key = keyQuestionPrefix + b.Field
	case KindTag:
		t, err := tags.Parse(b.Tag)
		if err != nil {
			return store.Decision{}, nil, err
		}
		if b.Value != "" && b.Value != t.String() {
			return store.Decision{}, nil, errors.New("a tag line whose value is not its tag")
		}
		d.Key = tagKey(t)
	default:
		return store.Decision{}, nil, fmt.Errorf("not a file decision: %s", l.Kind)
	}
	refs := make([]store.LineRef, 0, len(b.Replaces))
	for _, r := range b.Replaces {
		if !device.ValidID(r.Dev) || r.Seq < 1 {
			return store.Decision{}, nil, errors.New("a replaced line that is not one")
		}
		refs = append(refs, store.LineRef{Dev: r.Dev, Seq: r.Seq})
	}
	return d, refs, nil
}

func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// effective is the value in effect for a key from its current decisions: the one value they share, or, in a
// conflict, the safe one, which never makes a file deletable sooner (docs/design/sharing.md, Ordering and conflicts):
// for a date or a retention, none wins (the file then needs a decision, and is never deletable), unless the file's
// cover gives no date an end, then the latest keep until, forever latest of all; for a trigger cell, none wins (the file falls back to its retention, never sooner),
// then the latest end, a waiting trigger's latest of all; for a cover, the one that ends latest, an open end latest
// of all, and any cover wins over none (docs/design/covers.md, Sharing); for a tag, added wins over removed; for a
// question, answered wins over waiting (docs/design/file-rules.md, Sharing), and of two rules the first.
// keepUntil works a date, a retention or a trigger cell out to the date the file would be kept until ("" when it
// cannot be: then none wins too).
func effective(key string, ds []store.Decision, keepUntil func(key, value string) string) (string, bool) {
	if len(ds) == 0 {
		return "", false
	}
	isTag := strings.HasPrefix(key, keyTagPrefix)
	conflict := false
	for _, d := range ds[1:] {
		if (!isTag && d.Value != ds[0].Value) || (isTag && (d.Value == "") != (ds[0].Value == "")) {
			conflict = true // a tag: only added against removed, not two spellings
		}
	}
	if !conflict {
		return ds[0].Value, false
	}
	if strings.HasPrefix(key, keyQuestionPrefix) {
		for _, d := range ds {
			if d.Value == "" {
				return "", true
			}
		}
		return ds[0].Value, true
	}
	if key == keyCovers {
		best, bestTo := "", ""
		for _, d := range ds {
			if c, err := covers.Parse(d.Value); err == nil && c.To > bestTo {
				best, bestTo = d.Value, c.To // an open end is covers.OpenEnd, after any date
			}
		}
		return best, true
	}
	if key == keyDate || key == keyRetention || key == keyTrigger {
		best, bestUntil := "", ""
		for i, d := range ds {
			u := ""
			if d.Value != "" || key == keyDate {
				u = keepUntil(key, d.Value) // no date still has an end when the file's cover gives one
			}
			if u == "" {
				return "", true
			}
			if i == 0 || later(u, bestUntil) {
				best, bestUntil = d.Value, u
			}
		}
		return best, true
	}
	for _, d := range ds {
		if d.Value != "" {
			return d.Value, true
		}
	}
	return "", true
}

// later reports whether keep-until a is later than b: forever is the latest.
func later(a, b string) bool {
	switch {
	case a == b:
		return false
	case a == store.Forever:
		return true
	case b == store.Forever:
		return false
	}
	return a > b
}

// FileDecisions counts the file decisions among raw journal lines (a line that does not parse is not counted).
func FileDecisions(raws [][]byte) int64 {
	var n int64
	for _, raw := range raws {
		if l, err := journal.Parse(raw); err == nil && IsFileKind(l.Kind) {
			n++
		}
	}
	return n
}
