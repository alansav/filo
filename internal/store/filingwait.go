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

// ValidQuestionField reports whether field is one a question can wait on, as the register spells it.
func ValidQuestionField(field string) bool { return checkQuestionField(field) == nil }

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
	var rid string
	if err := tx.QueryRowContext(ctx, `SELECT rid FROM filing_rules WHERE id = ?`, ruleID).Scan(&rid); err != nil {
		return fmt.Errorf("add question: %w", err)
	}
	for _, f := range fields {
		if err := addQuestion(ctx, tx, fileID, f, ruleID, rid, "", now); err != nil {
			return err
		}
	}
	return s.commit(tx)
}

// addQuestion records in tx that field waits about a file, asked by rule ruleID (shared ID rid), and, if it was not
// waiting already, the change in the questions' history, made by command ("" here, CommandJournal for another
// device's). It says nothing of one waiting already, which stays as it was.
func addQuestion(ctx context.Context, tx *sql.Tx, fileID int64, field string, ruleID int64, rid, command string,
	now time.Time) error {
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO filing_questions (file_id, field, rule_id, asked_utc)
		VALUES (?, ?, ?, ?)`, fileID, field, ruleID, utc(now))
	if err != nil {
		return fmt.Errorf("add question: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return recordQuestion(ctx, tx, fileID, field, rid, command, now)
}

// removeQuestion removes in tx the question on field about a file, recording the change in the questions' history
// (by command), and says whether one was waiting.
func removeQuestion(ctx context.Context, tx *sql.Tx, fileID int64, field, command string, now time.Time) (bool,
	error) {
	res, err := tx.ExecContext(ctx, `DELETE FROM filing_questions WHERE file_id = ? AND field = ?`, fileID, field)
	if err != nil {
		return false, fmt.Errorf("remove question: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	return true, recordQuestion(ctx, tx, fileID, field, "", command, now)
}

// recordQuestion adds a change to the questions' history: field waits about a file for rule rid ("": answered or
// dropped), by command.
func recordQuestion(ctx context.Context, tx *sql.Tx, fileID int64, field, rid, command string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO filing_question_changes (file_id, field, rid, command, changed_utc)
		VALUES (?, ?, ?, ?, ?)`, fileID, field, rid, command, utc(now)); err != nil {
		return fmt.Errorf("record question: %w", err)
	}
	return nil
}

// QuestionEvent is a question that began or stopped waiting on this device: the file, the field, and the rule's
// shared ID ("" when it stopped).
type QuestionEvent struct {
	ID     int64
	FileID int64
	Field  string
	RID    string
}

// QuestionChangesSince returns the question changes after after, but those that applied a journal's, in order.
func (s *Store) QuestionChangesSince(ctx context.Context, after int64) ([]QuestionEvent, error) {
	evs, err := queryAll(ctx, s.db, func(rows *sql.Rows) (QuestionEvent, error) {
		var e QuestionEvent
		return e, rows.Scan(&e.ID, &e.FileID, &e.Field, &e.RID)
	}, `SELECT id, file_id, field, rid FROM filing_question_changes WHERE id > ? AND command != ? ORDER BY id`,
		after, CommandJournal)
	if err != nil {
		return nil, fmt.Errorf("read question changes: %w", err)
	}
	return evs, nil
}

// JournalFilingQuestion applies another device's question about a file: with rid "", the question on field stops
// waiting (if it was); with a rule's shared ID, it waits for that rule (one waiting already stays as it was). The
// change is recorded with command "journal", so it is never written to this device's journal again. It returns
// false, changing nothing, while the rule rid names is not here.
func (s *Store) JournalFilingQuestion(ctx context.Context, fileID int64, field, rid string, now time.Time) (bool,
	error) {
	if err := checkQuestionField(field); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	changed := false
	if rid == "" {
		if changed, err = removeQuestion(ctx, tx, fileID, field, CommandJournal, now); err != nil {
			return false, err
		}
	} else {
		var ruleID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM filing_rules WHERE rid = ?`, rid).Scan(&ruleID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil // the rule is not here yet: the question waits for it
		}
		if err != nil {
			return false, fmt.Errorf("read the question's rule: %w", err)
		}
		var have int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM filing_questions WHERE file_id = ? AND field = ?`,
			fileID, field).Scan(&have); err != nil {
			return false, err
		}
		if have == 0 {
			if err := addQuestion(ctx, tx, fileID, field, ruleID, rid, CommandJournal, now); err != nil {
				return false, err
			}
			changed = true
		}
	}
	if !changed {
		return true, nil // nothing to change: no write, so no snapshot
	}
	return true, s.commit(tx)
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
func (s *Store) RemoveFilingQuestions(ctx context.Context, fileID int64, fields []string, now time.Time) (int64,
	error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int64
	for _, f := range fields {
		removed, err := removeQuestion(ctx, tx, fileID, f, "", now)
		if err != nil {
			return 0, err
		}
		if removed {
			n++
		}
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
