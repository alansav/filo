package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// eventsOfScanQuery reads a scan's events, through ix_events_scan.
const eventsOfScanQuery = `SELECT kind, coalesce(file_id, 0), coalesce(path, ''), coalesce(other_path, ''),
	coalesce(detail, '') FROM events WHERE scan_id = ? ORDER BY id`

// Events returns a scan's events in the order they were recorded.
func (s *Store) Events(ctx context.Context, scanID int64) ([]Event, error) {
	out, err := queryAll(ctx, s.db, func(rows *sql.Rows) (Event, error) {
		var e Event
		err := rows.Scan(&e.Kind, &e.FileID, &e.Path, &e.OtherPath, &e.Detail)
		return e, err
	}, eventsOfScanQuery, scanID)
	if err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}
	return out, nil
}

// Interval is one location in a file's history. To is 0 while it is the current path.
type Interval struct {
	RootID int64
	Path   string
	From   int64
	To     int64
}

// History returns a file's path intervals, oldest first.
func (s *Store) History(ctx context.Context, fileID int64) ([]Interval, error) {
	out, err := queryAll(ctx, s.db, func(rows *sql.Rows) (Interval, error) {
		var iv Interval
		err := rows.Scan(&iv.RootID, &iv.Path, &iv.From, &iv.To)
		return iv, err
	}, `SELECT root_id, path, valid_from_scan, coalesce(valid_to_scan, 0)
		FROM paths WHERE file_id = ? ORDER BY valid_from_scan, id`, fileID)
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	return out, nil
}

// ScanInfo is a recorded scan's summary row.
type ScanInfo struct {
	ID, RootID                                              int64
	Scope                                                   string
	FilesSeen, New, Changed, Moved, Missing, Errors, MsTook int64
	Finished                                                bool
	StartedUTC, FinishedUTC                                 string
}

// LastScanCovering returns when the latest finished scan that covered all of scope in the root finished: a scan of
// the whole root, of scope itself or of a directory above it ("" for the whole root). "" if there was none.
func (s *Store) LastScanCovering(ctx context.Context, rootID int64, scope string) (string, error) {
	var finished string
	err := s.db.QueryRowContext(ctx, `SELECT finished_utc FROM scans
		WHERE root_id = ? AND kind = 'scan' AND finished_utc IS NOT NULL
		  AND (scope = '' OR scope = ? OR substr(?, 1, length(scope) + 1) = scope || '/')
		ORDER BY id DESC LIMIT 1`, rootID, scope, scope).Scan(&finished)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("last scan: %w", err)
	}
	return finished, nil
}

// Scan returns one recorded scan, or false if there is none with that id.
func (s *Store) Scan(ctx context.Context, id int64) (ScanInfo, bool, error) {
	var si ScanInfo
	var finished sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, root_id, scope, coalesce(files_seen, 0), coalesce(new_count, 0),
		coalesce(changed_count, 0), coalesce(moved_count, 0), coalesce(missing_count, 0), coalesce(error_count, 0),
		coalesce(elapsed_ms, 0), finished_utc, started_utc FROM scans WHERE id = ?`, id).Scan(&si.ID, &si.RootID, &si.Scope,
		&si.FilesSeen, &si.New, &si.Changed, &si.Moved, &si.Missing, &si.Errors, &si.MsTook, &finished, &si.StartedUTC)
	if err == sql.ErrNoRows {
		return ScanInfo{}, false, nil
	}
	if err != nil {
		return ScanInfo{}, false, fmt.Errorf("read scan #%d: %w", id, err)
	}
	si.Finished = finished.Valid
	si.FinishedUTC = finished.String
	return si, true, nil
}

// RowCounts returns the number of rows in each register table.
func (s *Store) RowCounts(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for _, t := range []string{"roots", "scans", "files", "paths", "events", "exports", "export_rows", "review_batches", "reviews",
		"always_hashes", "duplicate_records", "excluded_dirs", "policies", "policy_changes", "rules", "tags", "tag_changes",
		"tag_keys", "tag_key_values", "tag_indexes", "tag_index_files"} {
		var n int64
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM `+t).Scan(&n); err != nil {
			return nil, fmt.Errorf("count %s: %w", t, err)
		}
		out[t] = n
	}
	return out, nil
}
