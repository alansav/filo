package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alansav/filo/internal/filetemplate"
	"github.com/alansav/filo/internal/fsid"
	"github.com/alansav/filo/internal/next"
	"github.com/alansav/filo/internal/walk"
)

var (
	// ErrRootExists means the directory is already a root, under its own path or an alias (symlink, bind mount).
	ErrRootExists = errors.New("already a root")
	// ErrRootOverlap means the directory is inside, or contains, a root on the same filesystem.
	ErrRootOverlap = errors.New("overlaps an existing root")
	// ErrNoRoot means a path is not inside any registered root.
	ErrNoRoot = errors.New("not inside any root")
	// ErrNotMounted means the mount a root lives on is no longer mounted.
	ErrNotMounted = errors.New("root looks unmounted")
)

// statID is fsid.Stat, swappable in tests to simulate other filesystems and bind mounts.
var statID = fsid.Stat

// Root is a registered root directory.
type Root struct {
	ID        int64
	Path      string // absolute, symlinks resolved
	MountPath string // the mount point the root lives under when added; "" = the filesystem of /
	AddedUTC  string
	Settings
}

// Settings are a root's scan settings. Every scan of the root, whole or partial, uses them.
type Settings struct {
	IncludeHidden bool     // also scan hidden entries
	Ignore        []string // the ignore list: names skipped at any depth and paths relative to the root (walk.CheckEntry)
}

// Equal reports whether two settings scan the same entries.
func (a Settings) Equal(b Settings) bool {
	if a.IncludeHidden != b.IncludeHidden || len(a.Ignore) != len(b.Ignore) {
		return false
	}
	for i := range a.Ignore {
		if a.Ignore[i] != b.Ignore[i] {
			return false
		}
	}
	return true
}

// normal returns the settings with duplicate ignore names removed, in the order given.
func (a Settings) normal() Settings {
	out := Settings{IncludeHidden: a.IncludeHidden}
	seen := map[string]bool{}
	for _, n := range a.Ignore {
		if !seen[n] {
			seen[n] = true
			out.Ignore = append(out.Ignore, n)
		}
	}
	return out
}

func (a Settings) ignoresJSON() (string, error) {
	if len(a.Ignore) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(a.Ignore)
	return string(b), err
}

// Absorbed is an existing root that a new root took in.
type Absorbed struct {
	Path     string   // the old root, absolute
	Prefix   string   // its place in the new root, '/'-separated
	Settings Settings // its settings before; the new root's settings apply from now on
}

// AddRoot registers a directory as a root with default settings; see AddRootAbsorb.
func (s *Store) AddRoot(ctx context.Context, path string) (Root, error) {
	r, _, err := s.AddRootAbsorb(ctx, path, Settings{})
	return r, err
}

// AddRootAbsorb registers a directory as a root. It refuses an alias of an existing root, and a directory inside an
// existing root on the same filesystem (it is already covered). An existing root inside the new one on the same
// filesystem is absorbed: its paths, scans and events move into the new root under its directory, in the same
// transaction, so file identities, history and review decisions are kept. A root that cannot be checked now (not
// reachable, or its disk not mounted) is never absorbed: the add is refused instead. The new root's settings apply to
// everything it absorbs, and an absorbed root's path entries in its ignore list join the new root's, its directory in
// front.
func (s *Store) AddRootAbsorb(ctx context.Context, path string, set Settings) (Root, []Absorbed, error) {
	p, err := canonicalDir(path)
	if err != nil {
		return Root{}, nil, err
	}
	id, err := statID(p)
	if err != nil {
		return Root{}, nil, fmt.Errorf("root %s: %w", p, err)
	}
	mountPath, err := mountPathOf(p, id)
	if err != nil {
		return Root{}, nil, err
	}

	existing, err := s.Roots(ctx)
	if err != nil {
		return Root{}, nil, err
	}
	type take struct {
		e      Root
		prefix string
	}
	var takes []take
	for _, e := range existing {
		prefix, err := overlap(p, id, e)
		if err != nil {
			return Root{}, nil, err
		}
		if prefix != "" {
			takes = append(takes, take{e, prefix})
		}
	}

	// An absorbed root's path entries still skip the same paths, under its directory; its name entries would skip
	// far wider in the new root, so they are left out.
	set.Ignore = slices.Clone(set.Ignore)
	for _, t := range takes {
		for _, e := range t.e.Ignore {
			if strings.Contains(e, "/") {
				carried := underPrefix(t.prefix, e)
				if err := walk.CheckEntry(carried); err != nil {
					return Root{}, nil, fmt.Errorf("%w: root %s inside it cannot be absorbed, since its ignore list "+
						"entry %s cannot be carried over under its directory: %w", ErrRootOverlap, t.e.Path, e, err)
				}
				set.Ignore = append(set.Ignore, carried)
			}
		}
	}
	r := Root{Path: p, MountPath: mountPath, AddedUTC: time.Now().UTC().Format(time.RFC3339), Settings: set.normal()}
	ignores, err := r.ignoresJSON()
	if err != nil {
		return Root{}, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Root{}, nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO roots (path, mount_path, added_utc, include_hidden, ignores)
		VALUES (?, ?, ?, ?, ?)`, r.Path, nullString(r.MountPath), r.AddedUTC, r.IncludeHidden, ignores)
	if err != nil {
		return Root{}, nil, fmt.Errorf("add root %s: %w", p, err)
	}
	if r.ID, err = res.LastInsertId(); err != nil {
		return Root{}, nil, err
	}
	var absorbed []Absorbed
	for _, t := range takes {
		if err := absorb(ctx, tx, t.e.ID, r.ID, t.prefix); err != nil {
			return Root{}, nil, fmt.Errorf("absorb root %s into %s: %w", t.e.Path, p, err)
		}
		absorbed = append(absorbed, Absorbed{Path: t.e.Path, Prefix: t.prefix, Settings: t.e.Settings})
	}
	if err := s.commit(tx); err != nil {
		return Root{}, nil, err
	}
	return r, absorbed, nil
}

// absorb moves root old into root into, under prefix: its paths, scans (a scan of the old root is a scan of the new
// one scoped to prefix), events, excluded directories, directory rules, tag indexes, synced directories and the marks
// found, then deletes the old root. Files keep
// their IDs, so their history and review decisions are untouched.
func absorb(ctx context.Context, tx *sql.Tx, old, into int64, prefix string) error {
	under := func(col string) string {
		return `CASE WHEN ` + col + ` IS NULL OR ` + col + ` = '' THEN ? ELSE ? || '/' || ` + col + ` END`
	}
	stmts := []struct {
		q    string
		args []any
	}{
		// Event paths are relative to their scan's root. A returned file's other_path is relative to the root it
		// came from, which the detail names ("... from root /x"): that one stays as it is.
		{`UPDATE events SET path = ` + under("path") + `,
			other_path = CASE WHEN other_path IS NULL OR other_path = '' OR detail LIKE '% from root %' THEN other_path
			                  ELSE ? || '/' || other_path END
			WHERE scan_id IN (SELECT id FROM scans WHERE root_id = ?)`, []any{prefix, prefix, prefix, old}},
		{`UPDATE paths SET root_id = ?, path = ? || '/' || path WHERE root_id = ?`, []any{into, prefix, old}},
		{`UPDATE scans SET root_id = ?, scope = ` + under("scope") + ` WHERE root_id = ?`,
			[]any{into, prefix, prefix, old}},
		// An excluded directory follows its root ('' was the whole old root: it is now its directory).
		{`UPDATE excluded_dirs SET root_id = ?, path = ` + under("path") + ` WHERE root_id = ?`,
			[]any{into, prefix, prefix, old}},
		// A directory rule too ('' was the whole old root: it is now its directory).
		{`UPDATE rules SET root_id = ?, dir = ` + under("dir") + ` WHERE root_id = ?`, []any{into, prefix, prefix, old}},
		// A filing rule's inbox and its move to, a directory relative to the root (not one asked), and a declined
		// offer's inbox. The move to is a template: the old root's place goes in quoted, so a { in it stays a {.
		{`UPDATE filing_rules SET root_id = ?, inbox = ` + under("inbox") + `,
			move_to = CASE WHEN move_to IS NULL OR move_to = '?' THEN move_to ELSE ? || '/' || move_to END
			WHERE root_id = ?`, []any{into, prefix, prefix, filetemplate.Quote(prefix), old}},
		{`UPDATE filing_declines SET root_id = ?, inbox = ` + under("inbox") + ` WHERE root_id = ?`,
			[]any{into, prefix, prefix, old}},
		// A tag index too: its files' paths are relative to its directory, so they stay as they are.
		{`UPDATE tag_indexes SET root_id = ?, dir = ` + under("dir") + ` WHERE root_id = ?`,
			[]any{into, prefix, prefix, old}},
		// A synced directory, and a mark found, too.
		{`UPDATE synced_dirs SET root_id = ?, dir = ` + under("dir") + ` WHERE root_id = ?`,
			[]any{into, prefix, prefix, old}},
		{`UPDATE found_marks SET root_id = ?, dir = ` + under("dir") + ` WHERE root_id = ?`,
			[]any{into, prefix, prefix, old}},
		{`DELETE FROM roots WHERE id = ?`, []any{old}},
	}
	for _, st := range stmts {
		if _, err := tx.ExecContext(ctx, st.q, st.args...); err != nil {
			return err
		}
	}
	return nil
}

// overlap compares a candidate root p (identity id) with an existing root e. It returns e's place inside p
// ('/'-separated) if p should absorb e, "" if they do not overlap or are nested across filesystems, or an error if p
// must be refused.
func overlap(p string, id fsid.ID, e Root) (string, error) {
	if p == e.Path {
		return "", fmt.Errorf("%w: %s", ErrRootExists, e.Path)
	}
	eid, reachable := reachableID(e)
	if reachable && eid == id {
		return "", fmt.Errorf("%w: %s is the same directory as root %s", ErrRootExists, p, e.Path)
	}

	inside := isWithin(p, e.Path) || (reachable && hasAncestor(p, eid))
	around := isWithin(e.Path, p) || hasAncestor(e.Path, id)
	if !inside && !around {
		return "", nil
	}
	if !reachable {
		return "", fmt.Errorf("%w: %s and root %s are nested, and %s cannot be checked now (not reachable or not "+
			"mounted); make it reachable and try again", ErrRootOverlap, p, e.Path, e.Path)
	}
	if eid.Dev != id.Dev {
		return "", nil // nested across filesystems: both stay roots
	}
	if inside {
		return "", next.Wrap(fmt.Errorf("%w: %s is already inside root %s", ErrRootOverlap, p, e.Path), next.ScanInside, p)
	}
	// e is inside p: by path, or below an alias of p (a bind mount).
	base := p
	if !isWithin(e.Path, p) {
		d, ok := ancestorWithID(e.Path, id, false)
		if !ok {
			return "", fmt.Errorf("%w: cannot place root %s inside %s", ErrRootOverlap, e.Path, p)
		}
		base = d
	}
	rel, err := filepath.Rel(base, e.Path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("%w: cannot place root %s inside %s", ErrRootOverlap, e.Path, p)
	}
	return filepath.ToSlash(rel), nil
}

// reachableID returns a root's identity if it can be checked now: it exists and its mount, if any, is mounted.
func reachableID(r Root) (fsid.ID, bool) {
	if checkRoot(r) != nil {
		return fsid.ID{}, false
	}
	id, err := statID(r.Path)
	return id, err == nil
}

// Roots lists the registered roots, ordered by path.
func (s *Store) Roots(ctx context.Context) ([]Root, error) {
	out, err := queryAll(ctx, s.db, func(rows *sql.Rows) (Root, error) {
		var r Root
		var ignores string
		if err := rows.Scan(&r.ID, &r.Path, &r.MountPath, &r.AddedUTC, &r.IncludeHidden, &ignores); err != nil {
			return r, err
		}
		if err := json.Unmarshal([]byte(ignores), &r.Ignore); err != nil {
			return r, fmt.Errorf("root %s: ignore names: %w", r.Path, err)
		}
		if len(r.Ignore) == 0 {
			r.Ignore = nil
		}
		return r, nil
	}, `SELECT id, path, coalesce(mount_path, ''), added_utc, include_hidden, ignores FROM roots ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list roots: %w", err)
	}
	return out, nil
}

// RootAt returns the root at path: the root itself, not a directory inside it.
func (s *Store) RootAt(ctx context.Context, path string) (Root, error) {
	p, err := canonicalDir(path)
	if err != nil {
		return Root{}, err
	}
	roots, err := s.Roots(ctx)
	if err != nil {
		return Root{}, err
	}
	for _, r := range roots {
		if r.Path == p {
			return r, nil
		}
	}
	return Root{}, next.Wrap(fmt.Errorf("%w: %s is not a root", ErrNoRoot, p), next.ListRoots, "")
}

// SetSettings replaces the settings of the root at path (see RootAt) and returns the root as it was and as it is
// now, with the settings stored. The next scan uses the new settings. Settings equal to the root's write nothing,
// so a run that changes nothing takes no snapshot.
func (s *Store) SetSettings(ctx context.Context, path string, set Settings) (before, after Root, err error) {
	r, err := s.RootAt(ctx, path)
	if err != nil {
		return Root{}, Root{}, err
	}
	set = set.normal()
	if set.Equal(r.Settings) {
		return r, r, nil
	}
	ignores, err := set.ignoresJSON()
	if err != nil {
		return Root{}, Root{}, err
	}
	if _, err := s.exec(ctx, `UPDATE roots SET include_hidden = ?, ignores = ? WHERE id = ?`,
		set.IncludeHidden, ignores, r.ID); err != nil {
		return Root{}, Root{}, fmt.Errorf("set settings of root %s: %w", r.Path, err)
	}
	after = r
	after.Settings = set
	return r, after, nil
}

// Resolve maps a scan target to its root and a scope relative to that root ('/'-separated, "" for the whole root).
// The deepest root containing the target by path wins; failing that, a root reached through an alias (bind mount) of
// one of the target's ancestors. The target must be a directory on the root's filesystem, and the root must pass
// CheckRoot.
func (s *Store) Resolve(ctx context.Context, target string) (Root, string, error) {
	p, err := canonicalDir(target)
	if err != nil {
		return Root{}, "", err
	}
	roots, err := s.Roots(ctx)
	if err != nil {
		return Root{}, "", err
	}

	var best Root
	var base string // the directory standing for best.Path: best.Path itself, or an alias of it
	for _, r := range roots {
		if (p == r.Path || isWithin(p, r.Path)) && len(r.Path) > len(base) {
			best, base = r, r.Path
		}
	}
	if base == "" {
		for _, r := range roots {
			rid, ok := reachableID(r)
			if !ok {
				continue
			}
			if d, ok := ancestorWithID(p, rid, true); ok && len(d) > len(base) {
				best, base = r, d
			}
		}
	}
	if base == "" {
		return Root{}, "", next.Wrap(fmt.Errorf("%w: %s", ErrNoRoot, p), next.AddRoot, "")
	}

	if err := CheckRoot(best); err != nil {
		return Root{}, "", err
	}
	tid, err := statID(p)
	if err != nil {
		return Root{}, "", fmt.Errorf("%s: %w", p, err)
	}
	rid, err := statID(best.Path)
	if err != nil {
		return Root{}, "", fmt.Errorf("root %s: %w", best.Path, err)
	}
	if tid.Dev != rid.Dev {
		return Root{}, "", next.New(fmt.Sprintf("%s is on a different filesystem from root %s", p, best.Path),
			next.AddOwnRoot, "")
	}

	rel, err := filepath.Rel(base, p)
	if err != nil {
		return Root{}, "", err
	}
	if rel == "." {
		rel = ""
	}
	return best, filepath.ToSlash(rel), nil
}

// CheckRoot verifies a root can be scanned: it must still be a directory and, if it lives on a mounted filesystem,
// that mount point must still be mounted (on a different device from its parent) with the root on it. A scan must
// call this before walking, so an unmounted disk never looks like deleted files.
func CheckRoot(r Root) error {
	return checkRoot(r)
}

func checkRoot(r Root) error {
	fi, err := os.Lstat(r.Path)
	if err != nil {
		return fmt.Errorf("root %s: %w", r.Path, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("root %s is no longer a directory", r.Path)
	}
	if r.MountPath == "" {
		return nil
	}
	notMounted := fmt.Errorf("%w: %s is not mounted (root %s); mount it and retry", ErrNotMounted, r.MountPath, r.Path)
	mid, err := statID(r.MountPath)
	if err != nil {
		return notMounted
	}
	pid, err := statID(filepath.Dir(r.MountPath))
	if err != nil {
		return fmt.Errorf("parent of %s: %w", r.MountPath, err)
	}
	if pid.Dev == mid.Dev {
		return notMounted
	}
	rid, err := statID(r.Path)
	if err != nil {
		return fmt.Errorf("root %s: %w", r.Path, err)
	}
	if rid.Dev != mid.Dev {
		return fmt.Errorf("%w: root %s is no longer on the filesystem mounted at %s", ErrNotMounted, r.Path, r.MountPath)
	}
	return nil
}

// mountPathOf returns the mount point p (identity id) lives under: the deepest directory, p itself or an ancestor,
// whose device differs from its parent's. "" means p is on the same filesystem as /, which cannot be unmounted.
func mountPathOf(p string, id fsid.ID) (string, error) {
	d := p
	for {
		parent := filepath.Dir(d)
		if parent == d {
			return "", nil
		}
		pid, err := statID(parent)
		if err != nil {
			return "", fmt.Errorf("%s: %w", parent, err)
		}
		if pid.Dev != id.Dev {
			return d, nil
		}
		d, id = parent, pid
	}
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// canonicalDir makes path absolute, resolves symlinks and requires a directory.
func canonicalDir(path string) (string, error) {
	if path == "" {
		return "", errors.New("path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", path)
	}
	return resolved, nil
}

// isWithin reports whether child is strictly below parent, by path.
func isWithin(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// hasAncestor reports whether a strict ancestor of p has identity id.
func hasAncestor(p string, id fsid.ID) bool {
	_, ok := ancestorWithID(p, id, false)
	return ok
}

// ancestorWithID returns the deepest directory among p's ancestors (and p itself if includeSelf) with identity id.
func ancestorWithID(p string, id fsid.ID, includeSelf bool) (string, bool) {
	d := p
	if !includeSelf {
		d = filepath.Dir(p)
		if d == p {
			return "", false
		}
	}
	for {
		if got, err := statID(d); err == nil && got == id {
			return d, true
		}
		next := filepath.Dir(d)
		if next == d {
			return "", false
		}
		d = next
	}
}

// CountPaths counts the current paths of the files and symlinks under the root with this ID (relative to it,
// '/'-separated) for which match is true, reading them one at a time: what filo roots set uses to say how many
// registered files a root's new settings skip.
func (s *Store) CountPaths(ctx context.Context, rootID int64, match func(path string) bool) (int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path FROM paths WHERE root_id = ? AND valid_to_scan IS NULL`, rootID)
	if err != nil {
		return 0, fmt.Errorf("paths of root %d: %w", rootID, err)
	}
	defer rows.Close()
	var n int64
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return 0, fmt.Errorf("paths of root %d: %w", rootID, err)
		}
		if match(p) {
			n++
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("paths of root %d: %w", rootID, err)
	}
	return n, nil
}

// ErrNoDir is a directory of a root, kept in the register (a rule's), that is not a directory on the disk.
var ErrNoDir = errors.New("no such directory")

// CheckDir checks directory dir of root r on the disk: the register keeps no directories, so an empty one still
// counts. ErrNoDir if it is gone or not a directory; another error if it cannot be looked at. The caller checks the
// root first (CheckRoot): a root that cannot be reached cannot be checked.
func CheckDir(r Root, dir string) error {
	fi, err := os.Stat(AbsPath(r.Path, dir))
	switch {
	case errors.Is(err, os.ErrNotExist) || (err == nil && !fi.IsDir()):
		return ErrNoDir
	case err != nil:
		return err
	}
	return nil
}
