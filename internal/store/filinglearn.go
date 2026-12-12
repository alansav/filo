package store

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"slices"
	"strings"
)

// FilingExample is how the person filed a file that arrived in a directory (docs/design/file-rules.md, "Learning"):
// a file whose first path was directly in the directory, first seen there after its root's first scan (so it appeared
// there, not moved in), and that later had another path. Filed is its first path outside the directory, or its last
// name if it never left it.
type FilingExample struct {
	FileID       int64
	RootID       int64
	RootPath     string
	Inbox        string // the directory it appeared in, relative to the root, '/'-separated; "" for the root
	Name         string // its name there
	FiledDir     string // the directory it was filed in, as Inbox
	FiledName    string // the name it was filed as
	Current      string // its path now, relative to the root; "" when it has none (missing, deleted)
	FileDate     string // YYYY-MM-DD, or ""
	Policy       string // its policy's name, or ""
	OwnRetention bool   // a retention of its own, not a policy
	Covered      bool   // it has a cover
	Tags         []FilingTag
	Seen         int64 // the scan it appeared in: a later example has a larger one
}

// examplePath is one row of a candidate file's path history.
type examplePath struct {
	fileID, rootID   int64
	rootPath, path   string
	from, firstSeen  int64
	current          bool
	fileDate, policy string
	ownRet, covered  bool
}

// FilingExamples returns the examples whose inbox is at dir or below it in a root (rootID 0: in every root), in the
// order they appeared (by root, then scan, then file).
func (s *Store) FilingExamples(ctx context.Context, rootID int64, dir string) ([]FilingExample, error) {
	first := map[int64]int64{} // each root's first scan
	type rootScan struct{ root, scan int64 }
	rss, err := queryAll(ctx, s.db, func(rows *sql.Rows) (rootScan, error) {
		var r rootScan
		return r, rows.Scan(&r.root, &r.scan)
	}, `SELECT root_id, min(id) FROM scans WHERE kind = 'scan' GROUP BY root_id`) // a row per run: read whole
	if err != nil {
		return nil, fmt.Errorf("read first scans: %w", err)
	}
	for _, r := range rss {
		first[r.root] = r.scan
	}
	cond, args := "", []any(nil)
	if rootID != 0 {
		cond, args = ` AND p.root_id = ?`, []any{rootID}
	}
	ps, err := queryAll(ctx, s.db, func(rows *sql.Rows) (examplePath, error) {
		var p examplePath
		return p, rows.Scan(&p.fileID, &p.rootID, &p.rootPath, &p.path, &p.from, &p.current, &p.firstSeen,
			&p.fileDate, &p.policy, &p.ownRet, &p.covered)
	}, `SELECT p.file_id, p.root_id, ro.path, p.path, p.valid_from_scan, p.valid_to_scan IS NULL, f.first_seen_scan,
		       coalesce(f.file_date, ''), coalesce(pol.name, ''), f.retention IS NOT NULL, f.covers_from IS NOT NULL
		FROM paths p
		JOIN files f ON f.id = p.file_id
		JOIN roots ro ON ro.id = p.root_id
		LEFT JOIN policies pol ON pol.id = f.policy_id
		WHERE p.file_id IN (SELECT file_id FROM paths GROUP BY file_id HAVING count(*) > 1)`+cond+`
		ORDER BY p.file_id, p.valid_from_scan, p.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("read path histories: %w", err)
	}
	var out []FilingExample
	for i := 0; i < len(ps); {
		j := i + 1
		for j < len(ps) && ps[j].fileID == ps[i].fileID {
			j++
		}
		if x, ok := example(ps[i:j], first); ok {
			if rootID == 0 || dir == "" || x.Inbox == dir || strings.HasPrefix(x.Inbox, dir+"/") {
				out = append(out, x)
			}
		}
		i = j
	}
	for i := range out {
		if out[i].Tags, err = queryAll(ctx, s.db, func(rows *sql.Rows) (FilingTag, error) {
			var t FilingTag
			return t, rows.Scan(&t.Key, &t.Value)
		}, `SELECT key, value FROM tags WHERE file_id = ? ORDER BY key, folded`, out[i].FileID); err != nil {
			return nil, fmt.Errorf("read an example's tags: %w", err)
		}
	}
	sortExamples(out)
	return out, nil
}

// example reads one file's path history (in order, at least two paths) as an example, if it is one.
func example(ps []examplePath, first map[int64]int64) (FilingExample, bool) {
	p0 := ps[0]
	if f, ok := first[p0.rootID]; !ok || p0.from != p0.firstSeen || p0.firstSeen <= f {
		return FilingExample{}, false // there at its root's first scan, or moved in
	}
	inbox := relDir(p0.path)
	x := FilingExample{FileID: p0.fileID, RootID: p0.rootID, RootPath: p0.rootPath, Inbox: inbox,
		Name: path.Base(p0.path), FileDate: p0.fileDate, Policy: p0.policy, OwnRetention: p0.ownRet,
		Covered: p0.covered, Seen: p0.firstSeen}
	filed, left := "", false
	for _, p := range ps[1:] {
		if p.rootID != p0.rootID {
			continue
		}
		if p.current {
			x.Current = p.path
		}
		if !left {
			filed, left = p.path, relDir(p.path) != inbox
		}
	}
	if filed == "" || filed == p0.path {
		return FilingExample{}, false
	}
	x.FiledDir, x.FiledName = relDir(filed), path.Base(filed)
	return x, true
}

// sortExamples orders examples by root, then the scan each appeared in, then file.
func sortExamples(xs []FilingExample) {
	slices.SortStableFunc(xs, func(a, b FilingExample) int {
		if c := strings.Compare(a.RootPath, b.RootPath); c != 0 {
			return c
		}
		if a.Seen != b.Seen {
			return int(a.Seen - b.Seen)
		}
		return int(a.FileID - b.FileID)
	})
}
