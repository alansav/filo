package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/tags"
)

// What filing leaves for later (docs/design/file-rules.md): the questions waiting for an answer about a file a rule
// filed unattended, asked by the next interactive run wherever the file is then, and the offers declined in an
// inbox, which are not made again.

// The fields a question can wait on; a tag's is QuestionTag and its key.
const (
	QuestionRenameTo  = "rename_to"
	QuestionMoveTo    = "move_to"
	QuestionFileDate  = "file_date"
	QuestionCovers    = "covers"
	QuestionRetention = "retention"
	QuestionTag       = "tag:"
)

// ErrQuestionField means a question on something that is not a field of a filing rule.
var ErrQuestionField = errors.New("not a field a question can wait on")

// checkQuestionField checks that field is one a question can wait on.
func checkQuestionField(field string) error {
	switch field {
	case QuestionRenameTo, QuestionMoveTo, QuestionFileDate, QuestionCovers, QuestionRetention:
		return nil
	}
	if k, ok := strings.CutPrefix(field, QuestionTag); ok && tags.ValidKey(k) && k == strings.ToLower(k) {
		return nil
	}
	return fmt.Errorf("%q: %w", field, ErrQuestionField)
}

// FilingQuestion is a question waiting about a file: the field, the rule that filed it, and where the file is now.
type FilingQuestion struct {
	FileID   int64
	Field    string
	RuleID   int64
	RuleRID  string
	RootID   int64 // 0 with Path "": the file is not present now
	RootPath string
	Path     string
	FiledAs  string // its path, relative to its root, when it was filed (the filed event's); "" if not recorded
	Arrived  string // its path in the inbox, before it was filed
	AskedUTC string
}

// AddFilingQuestions records that fields wait for an answer about a file rule ruleID filed. A field already waiting
// stays as it was.
func (s *Store) AddFilingQuestions(ctx context.Context, fileID, ruleID int64, fields []string, now time.Time) error {
	for _, f := range fields {
		if err := checkQuestionField(f); err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range fields {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO filing_questions (file_id, field, rule_id, asked_utc)
			VALUES (?, ?, ?, ?)`, fileID, f, ruleID, utc(now)); err != nil {
			return fmt.Errorf("add question: %w", err)
		}
	}
	return s.commit(tx)
}

// FilingQuestions returns every question waiting, with where each file is now, ordered by file, then field.
func (s *Store) FilingQuestions(ctx context.Context) ([]FilingQuestion, error) {
	qs, err := queryAll(ctx, s.db, func(rows *sql.Rows) (FilingQuestion, error) {
		var q FilingQuestion
		var rootID sql.NullInt64
		var rootPath, path sql.NullString
		err := rows.Scan(&q.FileID, &q.Field, &q.RuleID, &q.RuleRID, &q.AskedUTC, &rootID, &rootPath, &path,
			&q.FiledAs, &q.Arrived)
		q.RootID, q.RootPath, q.Path = rootID.Int64, rootPath.String, path.String
		return q, err
	}, `SELECT q.file_id, q.field, q.rule_id, fr.rid, q.asked_utc, p.root_id, ro.path, p.path,
		       coalesce(fe.path, ''), coalesce(fe.other_path, '')
		FROM filing_questions q
		LEFT JOIN events fe ON fe.id = (SELECT max(e.id) FROM events e WHERE e.file_id = q.file_id AND e.kind = ?)
		JOIN filing_rules fr ON fr.id = q.rule_id
		LEFT JOIN paths p ON p.file_id = q.file_id AND p.valid_to_scan IS NULL
		LEFT JOIN roots ro ON ro.id = p.root_id
		ORDER BY q.file_id, q.field`, EventFiled)
	if err != nil {
		return nil, fmt.Errorf("read questions: %w", err)
	}
	return qs, nil
}

// RemoveFilingQuestions removes the questions on fields about a file (answered, or no longer to ask), and says how
// many there were.
func (s *Store) RemoveFilingQuestions(ctx context.Context, fileID int64, fields []string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int64
	for _, f := range fields {
		res, err := tx.ExecContext(ctx, `DELETE FROM filing_questions WHERE file_id = ? AND field = ?`, fileID, f)
		if err != nil {
			return 0, fmt.Errorf("remove question: %w", err)
		}
		k, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		n += k
	}
	if n == 0 {
		return 0, nil // nothing to change: no write, so no snapshot
	}
	return n, s.commit(tx)
}

// DeclineOffer records that the offer of a rule for names of the shape matches in an inbox was declined, so it is
// not made again. Declining it again changes nothing.
func (s *Store) DeclineOffer(ctx context.Context, rootID int64, inbox, matches string, now time.Time) error {
	if err := checkRuleDir(inbox); err != nil {
		return err
	}
	shape, err := filetemplate.ParseShape(matches)
	if err != nil {
		return fmt.Errorf("matches %q: %w: %w", matches, ErrFilingField, err)
	}
	matches = shape.String()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkRuleRoot(ctx, tx, rootID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO filing_declines (root_id, inbox, matches, declined_utc)
		VALUES (?, ?, ?, ?)`, rootID, inbox, matches, utc(now))
	if err != nil {
		return fmt.Errorf("decline offer: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err // declined before: no write, so no snapshot
	}
	return s.commit(tx)
}

// FilingDeclines returns the shapes of the offers declined in an inbox, in order.
func (s *Store) FilingDeclines(ctx context.Context, rootID int64, inbox string) ([]string, error) {
	ms, err := queryAll(ctx, s.db, func(rows *sql.Rows) (string, error) {
		var m string
		return m, rows.Scan(&m)
	}, `SELECT matches FROM filing_declines WHERE root_id = ? AND inbox = ? ORDER BY matches`, rootID, inbox)
	if err != nil {
		return nil, fmt.Errorf("read declines: %w", err)
	}
	return ms, nil
}
