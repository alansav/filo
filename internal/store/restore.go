package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alansav/filo/internal/next"
)

// Restoring a snapshot as the register (docs/design/register-snapshots.md, "Restoring"). PrepareRestore does all the
// work that can fail before the person is asked: under Filo's lock it copies the snapshot next to the register,
// upgrades the copy if it is older, checks that it opens as a register and works out what the question shows. It
// never opens the current register the way Open does (only reads it, if it can), so a register made by a newer filo
// or a damaged one can be replaced. Nothing changes until Commit.

// metaRestored, followed by a synced directory's sync ID, is the key of its restored mark: it records in a restored
// register when it was restored, so the first sync that reads that directory takes this device's own newer journal
// lines in there without asking whether the register was restored or copied (docs/design/sharing.md).
const metaRestored = "restored_utc:"

// restoreName is the prepared copy, in the snapshot directory (the same file system as the register, so the swap is
// one rename). Its name ends as a snapshot's temporary file does, so one an interrupted restore left is removed by
// the next snapshot, or the next restore.
const restoreName = snapPrefix + "restore.db" + tmpSuffix

var (
	// ErrNoSnapshot means there is no snapshot of that name in the snapshot directory.
	ErrNoSnapshot = errors.New("no such snapshot")
	// ErrNotRestorable means the snapshot is one this filo cannot restore (too old, made by a newer filo, or not a
	// register).
	ErrNotRestorable = errors.New("this snapshot cannot be restored")
)

// RestoreCounts are a register's numbers the restore question compares: roots, files (with a current path), those
// with a retention (their own or a policy's), and the tags on them.
type RestoreCounts struct {
	Roots, Files, Retained, Tags int64
}

// RestorePlan is what a prepared restore will do, for the question asked before it.
type RestorePlan struct {
	Snapshot     SnapshotFile
	UpgradedFrom int           // the snapshot's schema version when the copy was upgraded; 0 when it was current
	UpgradeNotes []next.Reason // what that upgrade dropped or changed
	NewDevice    bool          // the snapshot predates device identities (schema 14): restored, this is a new device
	Then         RestoreCounts

	// The current register, read without opening it the way Open does. Current is what Peek found; CurrentProblem
	// why it could not be read ("" when it could). Now, Deleted, Moved and Synced are known only when CurrentRead.
	Current        PeekState
	CurrentVersion int
	CurrentProblem string
	CurrentRead    bool
	Now            RestoreCounts
	Deleted        int64    // files filo deleted since the snapshot: they stay deleted, and are missing once restored
	Moved          int64    // files filo renamed or moved since: they stay so, and the next scan pairs them by hash
	Synced         [][]byte // journal lines kept since the snapshot in synced directories it had joined: they come back

	KeptAs string // where the current register will be kept; "" when there is none (no file, or an empty one)
}

// Restore is a prepared restore. It holds the register's lock until Close.
type Restore struct {
	lock     *lockFile
	dbPath   string
	snapDir  string
	prepared string // the prepared copy; "" once it is the register
	now      time.Time
	plan     RestorePlan
}

// Plan is what the restore will do.
func (r *Restore) Plan() RestorePlan { return r.plan }

// Close removes the prepared copy unless it was restored, and releases the lock.
func (r *Restore) Close() error {
	var errs []error
	if r.prepared != "" {
		if err := removeIfThere(r.prepared); err != nil {
			errs = append(errs, err)
		}
		for _, sfx := range []string{"-journal", "-wal", "-shm"} {
			removeIfThere(r.prepared + sfx)
		}
	}
	return errors.Join(append(errs, r.lock.release())...)
}

func removeIfThere(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// PrepareRestore prepares restoring the snapshot named name (a file name in the snapshot directory, as
// ListSnapshots gives it) as the register at dbPath ("" = the default), at now. On error nothing is left locked and
// nothing has changed.
func PrepareRestore(ctx context.Context, dbPath, name string, now time.Time) (*Restore, error) {
	if dbPath == "" {
		def, err := DefaultDBPath()
		if err != nil {
			return nil, err
		}
		dbPath = def
	}
	path, err := resolveExisting(dbPath)
	if err != nil {
		return nil, err
	}
	if err := checkDBDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	// The register's files are replaced or moved by path: never one that is a symlink or someone else's.
	if err := checkDBFiles(path); err != nil {
		return nil, err
	}
	lock, err := acquireLock(lockPath(path))
	if err != nil {
		if errors.Is(err, ErrLocked) {
			return nil, fmt.Errorf("%w: %s", ErrLocked, path)
		}
		return nil, err
	}
	r := &Restore{lock: lock, dbPath: path, snapDir: SnapshotDir(path), now: now}
	if err := r.prepare(ctx, name); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}

func (r *Restore) prepare(ctx context.Context, name string) error {
	snap, err := r.find(ctx, name)
	if err != nil {
		return err
	}
	r.plan.Snapshot = snap
	r.prepared = filepath.Join(r.snapDir, restoreName)
	if err := copyDB(ctx, snap.Path, r.prepared); err != nil {
		return fmt.Errorf("copy the snapshot %s: %w", name, err)
	}
	then, err := r.check(ctx)
	if err != nil {
		return fmt.Errorf("snapshot %s: %w", name, err)
	}
	if err := syncFile(r.prepared); err != nil {
		return fmt.Errorf("flush the copy of %s: %w", name, err)
	}
	r.current(ctx, then)
	// Kept if anything of it holds data: an empty database file whose -wal or -journal does not is still kept, since
	// the swap removes those.
	for _, sfx := range []string{"", "-wal", "-journal"} {
		if fi, err := os.Lstat(r.dbPath + sfx); err == nil && fi.Size() > 0 {
			r.plan.KeptAs = filepath.Join(r.snapDir, beforeRestorePrefix+r.now.UTC().Format(snapLayout)+snapSuffix)
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("database file %s: %w", r.dbPath+sfx, err)
		}
	}
	return nil
}

// noJournals reports whether the database at path has neither a -wal nor a -journal file, so it can be opened
// immutable: SQLite then reads neither, and a hot rollback journal must be read (rolled back) like a WAL.
func noJournals(path string) bool {
	for _, sfx := range []string{"-wal", "-journal"} {
		if _, err := os.Lstat(path + sfx); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return true
}

// find finds the snapshot named name, one this filo can restore. Listing the directory also removes the temporary
// files an interrupted snapshot or restore left (the lock is held).
func (r *Restore) find(ctx context.Context, name string) (SnapshotFile, error) {
	entries, err := openSnapshotDir(r.snapDir)
	if err != nil {
		return SnapshotFile{}, err
	}
	kind, t, ok := snapshotKind(name)
	i := -1
	for j, e := range entries {
		if e.Name() == name && e.Type().IsRegular() {
			i = j
		}
	}
	if !ok || i < 0 {
		return SnapshotFile{}, fmt.Errorf("%w: %s in %s", ErrNoSnapshot, name, r.snapDir)
	}
	f := SnapshotFile{Name: name, Path: filepath.Join(r.snapDir, name), Time: t, Kind: kind}
	p, err := Peek(ctx, f.Path)
	if err != nil {
		return SnapshotFile{}, fmt.Errorf("%w: %w", ErrNotRestorable, err)
	}
	f.State, f.Version = p.State, p.Version
	switch f.State {
	case PeekCurrent, PeekUpgrade:
		return f, nil
	case PeekNewer:
		return f, fmt.Errorf("%w: %s is schema %d, made by a newer filo (this one uses %d)", ErrNotRestorable, name,
			f.Version, SchemaVersion)
	case PeekNoMigration:
		return f, fmt.Errorf("%w: %s is schema %d, too old for this filo to upgrade", ErrNotRestorable, name, f.Version)
	default:
		return f, fmt.Errorf("%w: %s is not a Filo register", ErrNotRestorable, name)
	}
}

// copyDB writes a copy of the database at src to dst with VACUUM INTO, through this build's SQLite, src opened read
// only. dst is created empty and private first, and must not exist.
func copyDB(ctx context.Context, src, dst string) error {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_, err = os.Lstat(src + "-wal")
	db, err := sql.Open("sqlite", copyDSN(src, errors.Is(err, fs.ErrNotExist)))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, dst)
	return err
}

// check opens the prepared copy, checks it (SQLite's quick check, then that it is a register this filo opens),
// upgrades it if it is older, records that it was restored, and returns what it holds. It is left in rollback mode,
// with no WAL file beside it: the next Open turns WAL on again.
func (r *Restore) check(ctx context.Context) (copyState, error) {
	db, err := sql.Open("sqlite", dsn(r.prepared))
	if err != nil {
		return copyState{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := quickCheck(ctx, db); err != nil {
		return copyState{}, err
	}
	v, err := checkVersion(ctx, db)
	if err != nil {
		return copyState{}, err
	}
	if v < SchemaVersion {
		notes, err := upgrade(ctx, db, v)
		if err != nil {
			return copyState{}, err
		}
		r.plan.UpgradedFrom, r.plan.UpgradeNotes = v, notes
		r.plan.NewDevice = v < 14
	}
	// A mark for each synced directory it has joined; any a snapshot of a restored register carried is replaced.
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM meta WHERE substr(key, 1, length(?)) = ?`, []any{metaRestored, metaRestored}},
		{`INSERT INTO meta (key, value) SELECT ? || sync_id, ? FROM synced_dirs WHERE state = 'joined'`,
			[]any{metaRestored, r.now.UTC().Format(time.RFC3339)}},
	} {
		if _, err := db.ExecContext(ctx, q.sql, q.args...); err != nil {
			return copyState{}, fmt.Errorf("record the restore: %w", err)
		}
	}
	st, err := readCopyState(ctx, db)
	if err != nil {
		return copyState{}, err
	}
	r.plan.Then = st.counts
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode = DELETE`); err != nil {
		return copyState{}, err
	}
	return st, db.Close()
}

// quickCheck runs SQLite's quick integrity check.
func quickCheck(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA quick_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return err
		}
		if p != "ok" {
			problems = append(problems, p)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("the database is damaged: %s", strings.Join(problems, "; "))
	}
	return nil
}

// copyState is what the restore compares in the snapshot: its counts, and, for each synced directory it had joined
// (by sync ID), the last journal line it kept of each device.
type copyState struct {
	counts RestoreCounts
	joined map[string]map[string]int64
}

func readCopyState(ctx context.Context, db *sql.DB) (copyState, error) {
	st := copyState{joined: map[string]map[string]int64{}}
	var err error
	if st.counts, err = readCounts(ctx, db); err != nil {
		return st, err
	}
	rows, err := db.QueryContext(ctx, `SELECT sd.sync_id, coalesce(jl.dev, ''), coalesce(max(jl.seq), 0)
		FROM synced_dirs sd LEFT JOIN journal_lines jl ON jl.synced_id = sd.id
		WHERE sd.state = 'joined' GROUP BY sd.sync_id, jl.dev`)
	if err != nil {
		return st, fmt.Errorf("read the synced directories: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, dev string
		var seq int64
		if err := rows.Scan(&id, &dev, &seq); err != nil {
			return st, err
		}
		if st.joined[id] == nil {
			st.joined[id] = map[string]int64{}
		}
		if dev != "" {
			st.joined[id][dev] = seq
		}
	}
	return st, rows.Err()
}

// readCounts counts what RestoreCounts holds.
func readCounts(ctx context.Context, db *sql.DB) (RestoreCounts, error) {
	var c RestoreCounts
	err := db.QueryRowContext(ctx, `WITH cur AS (
			SELECT f.id, f.retention, f.policy_id FROM files f
			WHERE f.id IN (SELECT file_id FROM paths WHERE valid_to_scan IS NULL))
		SELECT (SELECT count(*) FROM roots), (SELECT count(*) FROM cur),
			(SELECT count(*) FROM cur WHERE retention IS NOT NULL OR policy_id IS NOT NULL),
			(SELECT count(*) FROM tags WHERE file_id IN (SELECT id FROM cur))`).
		Scan(&c.Roots, &c.Files, &c.Retained, &c.Tags)
	if err != nil {
		return c, fmt.Errorf("count the register: %w", err)
	}
	return c, nil
}

// current reads what the question shows of the current register, if it can be read: its counts, what filo did to
// files since the snapshot, and the journal lines that come back. Not being able to read it is not a failure: the
// restore is for exactly that case.
func (r *Restore) current(ctx context.Context, then copyState) {
	p, err := Peek(ctx, r.dbPath)
	if err != nil {
		r.plan.CurrentProblem = err.Error()
		return
	}
	r.plan.Current, r.plan.CurrentVersion = p.State, p.Version
	if p.State != PeekCurrent {
		return
	}
	if err := r.readCurrent(ctx, then); err != nil {
		r.plan.CurrentProblem = err.Error()
		r.plan.Now, r.plan.Deleted, r.plan.Moved, r.plan.Synced = RestoreCounts{}, 0, 0, nil
		return
	}
	r.plan.CurrentRead = true
}

func (r *Restore) readCurrent(ctx context.Context, then copyState) error {
	db, err := sql.Open("sqlite", readOnlyDSN(r.dbPath, noJournals(r.dbPath)))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if r.plan.Now, err = readCounts(ctx, db); err != nil {
		return err
	}
	since := r.plan.Snapshot.Time.UTC().Format(time.RFC3339Nano)
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM files
		WHERE deleted_utc IS NOT NULL AND julianday(deleted_utc) > julianday(?)`, since).Scan(&r.plan.Deleted); err != nil {
		return fmt.Errorf("count the files deleted since: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(DISTINCT e.file_id) FROM events e JOIN scans sc ON sc.id = e.scan_id
		WHERE sc.kind = 'rename' AND e.kind = 'moved' AND julianday(sc.started_utc) > julianday(?)`, since).
		Scan(&r.plan.Moved); err != nil {
		return fmt.Errorf("count the files renamed or moved since: %w", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT sd.sync_id, jl.dev, jl.seq, jl.raw FROM journal_lines jl
		JOIN synced_dirs sd ON sd.id = jl.synced_id ORDER BY sd.sync_id, jl.dev, jl.seq`)
	if err != nil {
		return fmt.Errorf("read the journal lines: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, dev string
		var seq int64
		var raw []byte
		if err := rows.Scan(&id, &dev, &seq, &raw); err != nil {
			return err
		}
		if devs, ok := then.joined[id]; ok && seq > devs[dev] {
			r.plan.Synced = append(r.plan.Synced, raw)
		}
	}
	return rows.Err()
}

// Commit restores the prepared copy as the register (docs/design/register-snapshots.md, "Restoring"): it keeps the
// current register as KeptAs, removes its -wal, -shm and -journal files so SQLite cannot apply them to the restored
// file, then renames the copy over the database in one step and flushes the directory. If the current register
// cannot be kept, nothing is changed and the restore is refused; if the copy cannot be put in place after the
// register was moved aside, it is moved back.
func (r *Restore) Commit(ctx context.Context) error {
	if r.prepared == "" {
		return errors.New("this restore was done already")
	}
	moved := false
	if r.plan.KeptAs != "" {
		var err error
		if moved, err = r.keep(ctx); err != nil {
			return err
		}
	}
	if !moved {
		for _, sfx := range []string{"-wal", "-shm", "-journal"} {
			if err := removeIfThere(r.dbPath + sfx); err != nil {
				return fmt.Errorf("remove the register's %s file (the register is kept as %s): %w", sfx, r.plan.KeptAs, err)
			}
		}
	}
	if err := renameIntoPlace(r.prepared, r.dbPath); err != nil {
		if moved {
			// Never left with no register: what was moved aside goes back.
			if perr := r.putBack(keptSuffixes); perr != nil {
				return fmt.Errorf("put the snapshot in place: %w; and the register moved to %s could not be put back: %w",
					err, r.plan.KeptAs, perr)
			}
			return fmt.Errorf("put the snapshot in place (nothing was changed): %w", err)
		}
		return fmt.Errorf("put the snapshot in place (the register is kept as %s): %w", r.plan.KeptAs, err)
	}
	r.prepared = ""
	syncDir(filepath.Dir(r.dbPath))
	return nil
}

// keep keeps the current register as KeptAs: a copy written with VACUUM INTO, which reads it whatever its schema,
// or, if that fails (a damaged file), the database and its -wal, -shm and -journal files moved there as they are
// (moved reports that). If neither works, nothing is changed.
func (r *Restore) keep(ctx context.Context) (moved bool, err error) {
	db, err := sql.Open("sqlite", copyDSN(r.dbPath, noJournals(r.dbPath)))
	if err == nil {
		db.SetMaxOpenConns(1)
		err = writeSnapshot(ctx, db, r.snapDir, filepath.Base(r.plan.KeptAs))
		db.Close()
	}
	if err == nil {
		return false, nil
	}
	copyErr := err
	// Moved one at a time, the database last; any failure puts back what was moved.
	var done []string
	for _, sfx := range keptSuffixes {
		src := r.dbPath + sfx
		if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := fmt.Errorf("%s exists already", r.plan.KeptAs+sfx)
		if _, lerr := os.Lstat(r.plan.KeptAs + sfx); errors.Is(lerr, fs.ErrNotExist) {
			err = os.Rename(src, r.plan.KeptAs+sfx)
		}
		if err != nil {
			r.putBack(done)
			return false, fmt.Errorf("keep the current register: it could not be copied (%w) nor moved (%w)", copyErr, err)
		}
		done = append(done, sfx)
	}
	syncDir(r.snapDir)
	return true, nil
}

// keptSuffixes are the register's files keep moves aside when it cannot copy it, one at a time, the database last.
var keptSuffixes = []string{"-shm", "-wal", "-journal", ""}

// renameIntoPlace renames the prepared copy over the register (a variable so a test can make it fail).
var renameIntoPlace = os.Rename

// putBack moves back the register's files keep moved aside, those with the suffixes given, where they are there.
func (r *Restore) putBack(suffixes []string) error {
	var errs []error
	for _, sfx := range suffixes {
		if _, err := os.Lstat(r.plan.KeptAs + sfx); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.Rename(r.plan.KeptAs+sfx, r.dbPath+sfx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Restored gives the sync IDs of the synced directories whose restored mark the register carries: it was put back
// by a restore (filo snapshots restore) and no sync has read them since. The first sync that reads one takes this
// device's own newer journal lines in there without asking whether it was restored or copied
// (docs/design/sharing.md, "Identity cases").
func (s *Store) Restored(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT substr(key, length(?) + 1) FROM meta
		WHERE substr(key, 1, length(?)) = ?`, metaRestored, metaRestored, metaRestored)
	if err != nil {
		return nil, fmt.Errorf("read the restored marks: %w", err)
	}
	defer rows.Close()
	marked := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		marked[id] = true
	}
	return marked, rows.Err()
}

// ClearRestored removes the restored mark of the synced directory syncID, once a sync has read it.
func (s *Store) ClearRestored(ctx context.Context, syncID string) error {
	_, err := s.exec(ctx, `DELETE FROM meta WHERE key = ?`, metaRestored+syncID)
	return err
}

// CurrentText says why the current register could not be read; "" when there is none.
func (p RestorePlan) CurrentText() string {
	if p.CurrentProblem != "" {
		return p.CurrentProblem
	}
	v := "schema " + strconv.Itoa(p.CurrentVersion)
	switch p.Current {
	case PeekUpgrade:
		return v + ", older than this filo"
	case PeekNoMigration:
		return v + ", too old for this filo"
	case PeekNewer:
		return "made by a newer filo, " + v
	case PeekNotFilo:
		return "not a filo register"
	}
	return "" // PeekMissing: no register
}
