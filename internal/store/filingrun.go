package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/tags"
)

// Filing a file (docs/design/file-rules.md, "Filing"): the files waiting in an inbox, the rename or move a rule asks
// for, checked as filo update's are, and the record that a file was filed, with the questions left about it.

// EventFiled is the event that says a filing rule filed a file: its path then, and the rule's shared ID as detail.
// A file with one is not filed again.
const EventFiled = "filed"

// filedRenamed and filedMoved are the moved event detail of a rename and a move made by filing.
const (
	filedRenamed = "renamed by filo rules apply"
	filedMoved   = "moved by filo rules apply"
)

// lastFiledQuery reads where the files a rule filed are now, the most recent first.
const lastFiledQuery = `SELECT ro.path, p.path
	FROM events e
	JOIN files f ON f.id = e.file_id
	JOIN paths p ON p.file_id = f.id AND p.valid_to_scan IS NULL
	JOIN roots ro ON ro.id = p.root_id
	WHERE e.kind = '` + EventFiled + `' AND e.detail = ? AND f.kind = 'file' AND f.deleted_utc IS NULL
	ORDER BY e.id DESC LIMIT 1`

// LastFiled returns where the most recent file the filing rule rid filed that is still present is now: its root's
// path and its path relative to it; "" when there is none.
func (s *Store) LastFiled(ctx context.Context, rid string) (rootPath, rel string, err error) {
	err = s.db.QueryRowContext(ctx, lastFiledQuery, rid).Scan(&rootPath, &rel)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read the files rule %s filed: %w", rid, err)
	}
	return rootPath, rel, nil
}

// FiledPlace is a file a filing rule filed that is still present: where it was filed to and where it is now, each
// relative to its root ('/'-separated); SameRoot says whether it is still in the rule's root.
type FiledPlace struct {
	Filed, Now string
	SameRoot   bool
}

// FiledPlaces returns where each present file the filing rule rid (in root rootID) filed was filed to and is now:
// filed to as its last filed event says (a question settled later may have moved it, and recorded it filed again).
func (s *Store) FiledPlaces(ctx context.Context, rootID int64, rid string) ([]FiledPlace, error) {
	out, err := queryAll(ctx, s.db, func(rows *sql.Rows) (FiledPlace, error) {
		var fp FiledPlace
		return fp, rows.Scan(&fp.Filed, &fp.Now, &fp.SameRoot)
	}, `SELECT e.path, p.path, p.root_id = ?
		FROM events e
		JOIN files f ON f.id = e.file_id
		JOIN paths p ON p.file_id = f.id AND p.valid_to_scan IS NULL
		WHERE e.kind = '`+EventFiled+`' AND e.detail = ? AND f.kind = 'file' AND f.deleted_utc IS NULL
		  AND NOT EXISTS (SELECT 1 FROM events l WHERE l.file_id = e.file_id AND l.kind = '`+EventFiled+`'
		                  AND l.id > e.id)
		ORDER BY e.id`, rootID, rid)
	if err != nil {
		return nil, fmt.Errorf("read the files rule %s filed: %w", rid, err)
	}
	return out, nil
}

// InboxFile is a present regular file directly in an inbox, with what filing reads of it.
type InboxFile struct {
	FileID       int64
	RootID       int64
	RootPath     string
	Path         string // relative to the root, '/'-separated
	FileDate     string // YYYY-MM-DD, or ""
	Policy       string // its policy's name, or ""
	OwnRetention bool   // a retention of its own, not a policy
	Covered      bool   // it has a cover
	Tags         []tags.Tag
	Filed        bool   // a filing rule filed it before
	Waiting      bool   // a question waits about it
	SinceUTC     string // when the scan that first saw it started
}

// Name is the file's name.
func (f InboxFile) Name() string { return path.Base(f.Path) }

// InboxFiles returns the present regular files directly in a directory of a root (inbox, relative to it, "" for the
// root itself), ordered by path.
func (s *Store) InboxFiles(ctx context.Context, rootID int64, inbox string) ([]InboxFile, error) {
	cond, args := "", []any{rootID}
	if inbox != "" {
		// The paths under inbox/, by their range: '0' is the byte after '/'.
		cond, args = ` AND p.path > ? AND p.path < ?`, append(args, inbox+"/", inbox+"0")
	}
	fs, err := readInboxFiles(ctx, s, `p.root_id = ?`+cond, args...)
	if err != nil {
		return nil, fmt.Errorf("read the files in %s: %w", dirLabel(inbox), err)
	}
	var out []InboxFile
	for _, f := range fs {
		if relDir(f.Path) == inbox {
			out = append(out, f)
		}
	}
	return out, nil
}

// FilingFile returns a file as InboxFiles reads one, wherever it is; false if it is not present (or not a regular
// file).
func (s *Store) FilingFile(ctx context.Context, fileID int64) (InboxFile, bool, error) {
	fs, err := readInboxFiles(ctx, s, `f.id = ?`, fileID)
	if err != nil || len(fs) == 0 {
		return InboxFile{}, false, err
	}
	return fs[0], true, nil
}

// readInboxFiles reads the present regular files whose path matches cond, ordered by path, with their tags.
func readInboxFiles(ctx context.Context, s *Store, cond string, args ...any) ([]InboxFile, error) {
	fs, err := queryAll(ctx, s.db, func(rows *sql.Rows) (InboxFile, error) {
		var f InboxFile
		return f, rows.Scan(&f.FileID, &f.RootID, &f.RootPath, &f.Path, &f.FileDate, &f.Policy, &f.OwnRetention,
			&f.Covered, &f.Filed, &f.Waiting, &f.SinceUTC)
	}, `SELECT f.id, p.root_id, ro.path, p.path, coalesce(f.file_date, ''), coalesce(pol.name, ''),
		       f.retention IS NOT NULL, f.covers_from IS NOT NULL,
		       EXISTS (SELECT 1 FROM events e WHERE e.file_id = f.id AND e.kind = '`+EventFiled+`'),
		       EXISTS (SELECT 1 FROM filing_questions q WHERE q.file_id = f.id),
		       coalesce((SELECT sc.started_utc FROM scans sc WHERE sc.id = f.first_seen_scan), '')
		FROM paths p
		JOIN files f ON f.id = p.file_id
		JOIN roots ro ON ro.id = p.root_id
		LEFT JOIN policies pol ON pol.id = f.policy_id
		WHERE p.valid_to_scan IS NULL AND f.kind = 'file' AND f.deleted_utc IS NULL AND `+cond+`
		ORDER BY p.path`, args...)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(fs))
	for i, f := range fs {
		ids[i] = f.FileID
	}
	ts, err := s.FileTags(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range fs {
		fs[i].Tags = ts[fs[i].FileID]
	}
	return fs, nil
}

// FilingMove returns the rename or move of a present file to name in dir (relative to its root, "" for the root
// itself), checked as filo update checks one (checkPath is package dispose's rules for a new path): nil with no
// reason when the file is there already; nil with why when it cannot be made.
func (s *Store) FilingMove(ctx context.Context, fileID int64, dir, name string,
	checkPath func(oldRel, newRel string, includeHidden bool, ignore []string) string) (*Rename, next.Reason, error) {
	c, present, err := renameCandidate(ctx, s.db, fileID)
	if err != nil {
		return nil, next.Reason{}, err
	}
	if !present {
		return nil, next.Text("no longer present, so it cannot be renamed or moved"), nil
	}
	rn := Rename{Candidate: c, Dir: dir, Name: name}
	if rn.NewPath() == c.Path {
		return nil, next.Reason{}, nil
	}
	root, err := s.RootAt(ctx, c.RootPath)
	if err != nil {
		return nil, next.Reason{}, err
	}
	own, err := s.OwnPaths(ctx)
	if err != nil {
		return nil, next.Reason{}, err
	}
	if _, why, err := checkNewPath(ctx, s.db, rn, root.Settings, own, checkPath); err != nil || why.Text != "" {
		return nil, why, err
	}
	return &rn, next.Reason{}, nil
}

// FilingRecorder records the renames and moves filing makes in a rename run (package dispose's RenameRecorder), each
// moved event saying it was filo rules apply's.
type FilingRecorder struct{ r *RenameRun }

// Filing returns the recorder of filing's renames and moves in this run.
func (r *RenameRun) Filing() FilingRecorder { return FilingRecorder{r} }

// Renamed records that filing renamed or moved c to newPath, as RenameRun.Renamed records one.
func (f FilingRecorder) Renamed(ctx context.Context, c Candidate, newPath string, now time.Time) error {
	return f.r.record(ctx, c, newPath, filedRenamed, filedMoved)
}

// Filed records that a rule filed a file that arrived at arrived and is now at rel in a root: a filed event in the
// run's scan of the root, so it is not filed again, and the questions left about it (fields, as AddFilingQuestions
// takes them), in one transaction.
func (r *RenameRun) Filed(ctx context.Context, fileID, rootID int64, arrived, rel string, rule FilingRule,
	fields []string, now time.Time) error {
	for _, f := range fields {
		if err := checkQuestionField(f); err != nil {
			return err
		}
	}
	scanID, err := r.scan(ctx, rootID)
	if err != nil {
		return err
	}
	tx, err := r.s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO events (scan_id, kind, file_id, path, other_path, detail)
		VALUES (?, ?, ?, ?, ?, ?)`, scanID, EventFiled, fileID, rel, arrived, rule.RID); err != nil {
		return fmt.Errorf("record filing: %w", err)
	}
	for _, f := range fields {
		if err := addQuestion(ctx, tx, fileID, f, rule.ID, rule.RID, "", now); err != nil {
			return err
		}
	}
	return r.s.commit(tx)
}
