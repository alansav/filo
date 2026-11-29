# Register snapshots
Decided and implemented 2026-11-13. The register holds decisions (retentions, file dates) that exist nowhere else.
A snapshot is taken at the end of every run that changed the register, and the recent ones are kept (see Rotation),
so the register can be rolled back to an earlier state, by hand (see Restoring).
They are a short-term safety net against Filo's own mistakes, such as a bad update, not a backup: they sit next to
the database, on the same disk. Copying the register's snapshots to a separate physical location is the user's job.

- **What.** A consistent copy of the database, written with SQLite's `VACUUM INTO` into `<db>.snapshots/` next to
  it (`~/.local/share/filo/filo.db.snapshots/`). `VACUUM INTO` writes one self-contained, compacted file from a read
  transaction; copying `filo.db` instead could miss commits still in the WAL file or catch a page being written. It
  is a copy, not a compaction of the live database.
- **When.** At the end of every run that committed a change to the register, in `Store.Close`, while the lock is
  held; so no list of writing commands is kept. A scan that found nothing (no new, changed, moved or missing file,
  no error, no rule that set a policy) is not a change (2026-11-21, with `filo find`): its record is committed, but
  it takes no snapshot and leaves `meta.last_write_utc` alone. Snapshots protect decisions, and such a scan alters
  none, nor any file's record; a restored snapshot lacking a few of those scan records loses nothing the next scan
  does not write again. So an hourly timer, or a `find` (which scans first), does not leave a copy each time. An error
  found again (a directory still unreadable) records an event, so it counts as a change. Every write in the store goes through two helpers (`commit` and
  `exec`) that note the change only once it is committed (a test guards that rule), plus creating or upgrading the
  database. A run that only read takes none, and nor does one whose write was rolled back (a failed or interrupted
  scan; `total_changes()`, used at first, also counted those). An interrupted run that committed something takes
  one.
- **Before a schema upgrade**, a copy of the old database is kept as `filo-vN-before-upgrade-<time>Z.db`, outside
  the rotation, one per old version: an upgrade that keeps failing (a timer opening an old database every hour)
  does not pile up copies. If that copy cannot be written, the upgrade is refused.
- **Files.** `filo-YYYYMMDDTHHMMSS.mmmZ.db` (UTC); the time in the name, not the file's mtime, drives the rotation,
  so a copy or sync cannot disturb it. The temporary file is created empty with mode 0600 before `VACUUM INTO`
  fills it (otherwise SQLite creates it with the umask's mode and the register is readable while it is written),
  flushed to disk (`VACUUM INTO` does not), renamed into place, never over an existing file, and the directory is
  flushed after the rename; so a power cut cannot leave a torn newest snapshot once older ones are pruned. Leftover
  temporary files of either kind are removed by the next snapshot. Directory 0700 (an existing one is made private),
  files 0600: the register names every file. A snapshot directory that is a symlink, not a directory, or owned by
  another user is refused (hardening of 2026-11-13).
- **Rotation**. Snapshots are a short-term safety net; long-term copies are the backups of them. Kept: every
  snapshot from the last 24 hours (rolling, so working past midnight loses nothing); the newest three whatever their
  age (so a write after a month away keeps the state just before it); and, up to 31 days old, the newest of each of
  the seven most recent days with older snapshots, then the newest of each ISO week. Nothing else older than 31 days.
  Periods count only days that have snapshots. Pruning runs only after a new snapshot was written, and removes only
  files whose names are rotated snapshots; pre-upgrade copies and anything else in the directory are left alone. A
  snapshot dated more than a minute in the future (the clock was ahead) is kept but takes none of the newest places,
  and the report flags it.
- **Failure** never undoes the run's work: one line on stderr, `filo: warning: register snapshot failed: …`.
  `filo report` ends with a Register snapshots section (count, directory, latest), and warns when there are none
  though the register has changed, when the latest is older than the register's latest write, or when the
  directory cannot be read. The latest write is recorded in `meta.last_write_utc` by every run that writes, just
  before its snapshot and with the same time, so any change counts (a root's settings too). That is how a failing
  snapshot is noticed when scans run from a timer.
- **Restoring** is by hand: with no filo running, move `filo.db`, `filo.db-wal` and `filo.db-shm` aside and copy a
  snapshot to `filo.db`.
