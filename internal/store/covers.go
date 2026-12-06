package store

import (
	"context"
	"fmt"

	"github.com/alansav/filo/internal/covers"
)

// The dates a file covers (docs/design/covers.md): one range of dates per file, or none, stored as its first and last
// day (files.covers_from and covers_to, an open end as covers.OpenStart or covers.OpenEnd). A retention period counts
// from the later of the file's file_date and its cover's last day; with a cover no file_date is needed, and with a
// cover that has no end a period gives no keep_until yet: the file is in force (FileItem.InForce).

// coversFields is the one spelling, in SQL, of a file's cover as read: its first and last day ("" each for none). A
// query on alias f (files) reads the two into FileItem's CoversFrom and CoversTo.
const coversFields = `coalesce(f.covers_from, ''), coalesce(f.covers_to, '')`

// Cover is the file's cover, the zero Cover for none.
func (f FileItem) Cover() covers.Cover { return covers.Cover{From: f.CoversFrom, To: f.CoversTo} }

// InForce reports whether the file is in force (status in force): its retention, its own or its policy's value, is a
// period and its cover has no end, so it has no keep_until yet; a fired trigger that gives it one ends that.
func (f FileItem) InForce() bool {
	value := f.Retention
	if f.Policy != "" {
		value = f.PolicyValue
	}
	return f.CoversTo == covers.OpenEnd && IsPeriod(value) && f.KeepUntil == ""
}

// fileCoversCell is a file's cover in its shortest spelling, "" for none, as a review records it (reviews.covers).
func fileCoversCell(ctx context.Context, q querier, fileID int64) (string, error) {
	var c covers.Cover
	if err := q.QueryRowContext(ctx, `SELECT `+coversFields+` FROM files f WHERE f.id = ?`, fileID).
		Scan(&c.From, &c.To); err != nil {
		return "", fmt.Errorf("read the cover of file %d: %w", fileID, err)
	}
	return c.String(), nil
}

// KeepUntilCovered is KeepUntil for a file with a cover whose last day is coversTo ("" for none): a period counts from
// the later of fileDate and coversTo, so no file_date is needed, and gives "" while the cover has no end (in force).
// A date, forever and "" are not affected.
func KeepUntilCovered(fileDate, coversTo, retention string) (string, error) {
	if coversTo != "" && IsPeriod(retention) {
		if coversTo == covers.OpenEnd {
			return "", nil
		}
		fileDate = max(fileDate, coversTo)
	}
	return KeepUntil(fileDate, retention)
}
