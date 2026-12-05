# Register
- SQLite, one row per file identity, in **one database per device holding any number of roots**. Default location:
  `$XDG_DATA_HOME/filo/filo.db` (usually `~/.local/share/filo/filo.db`) on Linux and BSD,
  `~/Library/Application Support/filo/filo.db` on macOS, `%LocalAppData%\filo\filo.db` on Windows. `--db` (or
  `FILO_DB`) overrides it. Created automatically on first run; the default `filo` directory is the only directory
  Filo creates (mode 0700), and an explicit `--db` path must have an existing parent.
- **Never synced.** The default location is outside every root, so the register is never inside a synced directory and
  never scanned. The register stays per device; each has a device ID, key and name in `meta`, so the decisions it
  shares through a synced directory's journal name their device (see [Sharing decisions between devices](sharing.md);
  until 2026-11-28 there was no device column, because nothing left the device).
- Driver: `modernc.org/sqlite` (pure Go, no CGO, plain `database/sql`), chosen 2026-11-11 at v1.62.0.
- `meta.schema_version` must equal the build's version. An older database is upgraded when it is opened, one version
  at a time, each step in its own transaction with the version bump (from any version from 1 to 19); a newer version, or an older
  one with no migration, is refused, as is a SQLite file without Filo's `meta` keys. WAL mode is set only after those checks pass, so
  a foreign database is never modified.
- One writer at a time: an `flock` on `<db>.lock`, taken before the database is opened. The kernel drops it if Filo
  dies, so there are no stale locks. Non-unix platforms have no lock, so they refuse to open the register. Each
  scan is applied in a single transaction. The lock file is opened with `O_NOFOLLOW`, so a symlink planted in its
  place is refused, not followed.
- **The database path is checked** (security review, issue #15): the database's directory is resolved (symlinks
  followed) before the lock is taken, so one database reached through two symlinked directories has one lock. Then the
  database and its WAL, SHM and journal files, where they exist, must each be a regular file owned by the user, not a
  symlink: SQLite opens them by path and has no way to refuse a symlink, so one planted in their place would be
  followed. What is left is a hard link to the database under another name, which takes another lock.
- **The database's directory must be private** (issue #22): owned by the user, and not writable by the group or
  others, or the database is refused before the lock is taken and before anything is created in it (with how to fix
  it: `chmod go-w DIR`, or another directory). Whoever can write to the directory could swap the database or a
  companion file for a symlink in the instant between the check above and SQLite's open, or create a `-wal` file
  before SQLite does, and the driver cannot open them by descriptor. So `--db /tmp/f.db` is refused (`/tmp` is
  shared); a throwaway database goes in a private temporary directory (`--db "$(mktemp -d)/f.db"`). The default
  `filo` directory is created 0700. The directories above it are not checked.
- **The schema is not trusted** (2026-11-13): `PRAGMA trusted_schema = OFF` on every connection, so triggers and
  views stored in an altered or swapped database cannot call functions with side effects.
- **Statistics for the query planner** (item 53): closing a register opened for writing runs `PRAGMA optimize`, which
  gathers statistics (`ANALYZE`) only for the tables whose queries would gain from them, and is usually a no-op. It
  writes only SQLite's own `sqlite_stat` tables, so it needs no snapshot of its own; the read-only connection of bash
  completion never runs it.
- When the database does not exist yet, Filo creates it with mode 0600, and SQLite gives its WAL and SHM files the
  same mode. An existing database keeps its mode: Filo never changes it.
- The database, its WAL/SHM/journal files, the lock file and the snapshot directory are never scanned, wherever they
  are.
