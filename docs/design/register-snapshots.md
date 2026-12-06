# Register snapshots
Decided and implemented 2026-11-13; restoring with a command designed 2026-12-02 (roadmap 43). The register holds
decisions (retentions, file dates) that exist nowhere else. A snapshot is taken at the end of every run that changed
the register, and the recent ones are kept (see Rotation), so the register can be rolled back to an earlier state with
`filo snapshots restore` (see Restoring).
They are a short-term safety net against Filo's own mistakes, such as a bad update, not a backup: they sit next to
the database, on the same disk. Copying the register's snapshots to a separate physical location is the user's job
(see Getting them off the machine).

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

## Restoring

`filo snapshots` lists the snapshots and `filo snapshots restore [SNAPSHOT]` puts one back as the register. Restoring
by hand (move `filo.db` and its `-wal` and `-shm` aside, copy a snapshot in) was the only way until then, and
forgetting the `-wal` file could let SQLite apply newer changes to the old copy. Since one update can clear retentions,
remove tags, and rename and move files, and `filo roots remove` forgets a root's decisions (see
[Roots](roots.md)), the snapshots are the safety net for a bad CSV and the only way back from a removal, so going
back is one command. A snapshot restores the register, never the files.

- **Commands.** `filo snapshots` lists them (read-only); `filo snapshots restore [SNAPSHOT]` restores one, `restore`
  as in `filo journal restore`, not a bare `filo restore`, which reads as restoring files. `-y` and `--dry-run` as
  every command that asks.
- **Listing.** Newest first: local time, age, schema state (current, upgraded on restore, too old, made by a newer
  filo) and kind (snapshot, before upgrade, before restore); a row that cannot be restored is marked. Each file is
  read with `store.Peek`, which reads its version without opening, upgrading or locking it.
- **Picking.** With no SNAPSHOT, the same list, numbered, and it asks which (terminal only; a number means something
  only within that run, since every write adds a snapshot). SNAPSHOT names one directly, by its time as listed
  (`2026-12-02T10:15:03`) or its file name; bash completion offers the restorable ones. `-y` without SNAPSHOT is
  refused.
- **Versions.** A snapshot is restorable if this filo can open it, now or after an upgrade: an older one with a
  migration path is upgraded as part of the restore. One too old (no path) or made by a newer filo is listed and
  refused.
- **Never opens the current register**, so it works when that register cannot be read (made by a newer filo after a
  downgrade, or damaged): exactly when it is needed most.
- **The work comes before asking.** Under Filo's lock, the snapshot is copied next to the register, the copy upgraded
  if older and checked to open as a register (`PRAGMA quick_check` and the schema check). Any failure changes nothing;
  yes only swaps files.
- **What it shows before asking:**
  1. The snapshot: time, age, and "upgraded from schema N" if so.
  2. Counts then and now, in one small table: roots, files, files with a retention, tags. (A full list of the
     decisions lost is an idea for later.)
  3. That files are not restored, counted from the current register's events since the snapshot's time and shown
     only when not zero: files filo deleted since stay deleted (listed as missing); files filo renamed or moved stay
     so (the next scan pairs them by hash).
  4. Synced directories: "N decisions about files in synced directories since then will come back from their
     journals" (only when not zero). A restore never writes undo lines to a journal; a shared mistake is fixed by
     deciding again (fix the CSV, `update`), which every device follows.
  5. A snapshot from before schema 14 has no device identity: restoring it makes this a new device (one line; see
     [Sharing](sharing.md)).
  6. Where the current register is kept.

  If the current register cannot be read, one line says so in place of 2 to 4.
- **Keeping the current register.** As `filo-before-restore-<time>Z.db` in the snapshot directory, outside the
  rotation (like the copies made before an upgrade), listed and restorable, removed only by the person. It is made
  with `VACUUM INTO`, which works whatever the register's schema; if that fails (a damaged file), its `.db`, `-wal`,
  `-shm` and `-journal` are moved aside as they are. If neither works, the restore is refused.
- **The swap.** Under the lock: the old `-wal`, `-shm` and `-journal` are dealt with first, so SQLite cannot apply
  them to the restored file, then the prepared copy is renamed over `filo.db` in one step (never a moment with no
  register; one moved aside is moved back if the rename fails) and flushed as snapshots are.
- **Restored mark.** The restore records in the restored register's `meta` a mark for each synced directory it has
  joined, so the first sync that reads that directory takes its own journal's newer lines in there without asking
  "restored or copied?" (a timer does not stall), then clears the directory's mark. A directory that run could not
  read (not found, not mounted) keeps its mark until a run reads it. Copy detection stays for every other case (see
  [Sharing](sharing.md), "Identity cases").
- **SQLite versions.** The SQLite file format is stable and readable by any newer SQLite; Filo's SQLite is embedded
  through `modernc.org/sqlite`, pinned in `go.mod`. A file this build's SQLite cannot read (an older build meeting a
  newer file) fails the open check before anything changes.

## Getting them off the machine

Written 2026-12-05 (roadmap 9d). The snapshots sit on the same disk as the register, so a lost disk takes both; the
backup of the register is a copy of its snapshots somewhere else, made with standard tools. Filo does not copy them
itself.

- **Safe to copy as files.** A snapshot is a finished file: it is written as `….db.tmp`, flushed, then renamed into
  place, and nothing opens it for writing after that. So any tool that copies files copies a whole, consistent
  register. Copying the live `filo.db` is not safe (it can miss commits still in its `-wal` file, or catch a page
  being written); copy the snapshots, not the database. Leave out `*.tmp`, a snapshot still being written.
- **Two ways.** (a) Make the snapshot directory a one-way synced directory to a machine that is backed up (in
  Syncthing, a Send Only folder on this device and a Receive Only folder there), or (b) back the snapshot directory
  up directly with the machine's own backup. A one-way sync also deletes there what the rotation prunes here, so the
  other machine holds the same recent set; its own backup keeps the older ones.
- **One directory per device.** Each device's snapshot directory stays its own, never a directory two devices sync
  into each other. A snapshot's name holds only its time, so in a shared directory each device's rotation would
  prune the other's snapshots, two snapshots taken at the same moment would collide, and `filo snapshots restore`
  could pick up another device's register. Copied elsewhere, each device's snapshots go in a directory of their own
  (for example one per device name).
- **Restoring from the copy.** Copy the snapshot back into this device's snapshot directory and run `filo snapshots
  restore`, which checks it opens as a register before anything changes (see Restoring).
