# Disposal
Package `internal/dispose`, the only code that changes the user's files: deleting them from `filo dispose`, and
renaming or moving them within their root from `filo update`, making the directories a move needs (see [Tags](tags.md),
"Renaming a file by its `name` cell" and "Moving a file by its `directory` cell"). A test
(`TestOnlyDisposeChangesUserFiles`) fails on any call that removes or renames on the disk anywhere else, but in the
three files that handle only Filo's own files: the register's snapshots, an `-o` output file, and a tag index's pages.

- **Deletion is permanent.** No quarantine and no recycle bin: the bin can fill up with large files, and is
  missing on network disks; backups are what make a deletion recoverable. (The private directory a file passes
  through as it is deleted, below, exists only for that instant.) So the list the person confirms, and the
  check below, are what keep it safe.
- **`filo dispose [DIR] [-y] [--dry-run]`** (`--dry-run`: the list, then nothing deleted) lists the candidates (expired files) under DIR, or under every root, with their end date,
  size and path, and their total size; `filo dispose DIR` narrows it. In a terminal the list is cut at 10 (see [Terminal
  output](terminal-output.md), Long lists), and it asks `Delete all N, select one by one, or none? [a/s/N]`, or, when
  the list was cut, `Delete all N, select one by one, list every file, or none? [a/s/l/N]` (*l* is offered only then:
  otherwise every file is on screen already; and "every", not "all", so the word is not in two choices):
  - *a* deletes them all, each through the check below. If the list was cut, it first shows every file and asks once
    more (`Delete these N files? [y/N]`), so nothing is deleted that was not on screen;
  - *s* goes file by file: `d delete · r new retention · s skip · q quit`. *r* asks for a new retention (a date, a
    period counted from `file_date`, `forever`, or a policy, as in the CSV), saves it at once and drops the file from
    the list; a period on a file without a `file_date` is refused and asked again. *s* leaves it a candidate. *q* stops:
    what was deleted stays deleted, the rest is untouched;
  - *l* lists every file and asks again, without *l*;
  - *n*, Enter or end of input: nothing (an unrecognised answer asks again).
  One file asks `Delete it, give it a new retention, or neither? [d/r/N]` instead (item 62: answering *a*, meant as
  "list them all", once deleted the one file at once): *d* deletes it through the check below, as in the one-by-one
  step; *r* asks for its new retention at once, as that step does; *n*, Enter or end of input leaves it.
  Without a terminal it only lists. **`-y`** deletes them all without asking, in a terminal or not, so deletion can
  be run from a script: that is the person's choice, never Filo's.
- **The check at the moment of deleting** (one check; decided 2026-11-12). Each file is re-read and re-hashed just
  before it is deleted, after a quick size and modification-time comparison that skips a changed file without reading
  it. It is deleted only if:
  - it is still at its recorded path, as the same file (same inode);
  - it can be read: otherwise it is not deleted, a warning says why, and it is flagged unreadable as a scan would;
  - its content hash is the one its retention was set on (`files.reviewed_hash`); for a symlink, its target is the
    one recorded. Otherwise it is skipped ("changed since its retention was set"), its new hash is recorded, and it
    needs a new retention.

  A file that can be read but not deleted (its directory is not writable) is skipped and reported, and stays a
  candidate. Dropped as checks: recently modified (the re-hash covers it; reading or opening a file does not change
  its modification time, but saving does), sync and lock companion files (`.~lock.*#`, `~$*`, `.syncthing.*.tmp`,
  `*.part`), and whether a process has the file open (platform-specific, and deleting an open file does not break the
  app: a later save brings the file back, as a new file that needs a decision).
- **Recording.** Each deletion is written to the register straight after the file is removed, so Ctrl-C part-way
  leaves an accurate record. The file's row stays, marked deleted (`files.deleted_utc`), with its last path, hash,
  size and retention: those rows are the history of what Filo deleted, so there is no separate table. Its current
  path is closed and a `deleted` event recorded.
- **Restored files are new rows.** Deleted rows are never relinked by a scan's pairing (unlike a missing file that
  returns), so a file restored from a backup comes back as a new file with no retention, needing a decision; an old
  retention can never carry over to it. A scan that finds a new file with the same content as a deleted one says so
  ("same content as a file deleted on 2027-03-14"), as a hint only; the rows stay separate. So there is no
  `filo restore`.
- **Empty directories.** A directory is removed only if this run deleted its last entry: never a directory that was
  already empty, never one Filo deleted nothing from, never a root. Before removing it, Filo lists it on disk and
  removes it only if it has no entries at all (hidden files included), then removes it with the call that refuses a
  non-empty directory, so anything that appeared in between keeps it. Then it works up: a parent emptied by that removal
  is checked and removed the same way, stopping at the root. The summary says how many directories were removed.
- **Summary and exit code.** "Deleted N files (size). Skipped M:" and one line per skipped file and why. Exit code 0
  when everything went as decided (a changed file is an expected outcome), 1 if a file could not be read or deleted.
- **`filo report`** adds "deleted by filo: N files, SIZE freed (last run DATE: n files, SIZE)" to its Retention
  section, from the deleted rows.
- **Syncthing propagates deletes**: a delete on one device removes the file on every device that shares the Syncthing
  folder. Filo treats synced roots like any other, except that in a synced directory `filo dispose` shows where each
  retention came from and when the other devices were last seen (see [Sharing decisions between devices](sharing.md)).
  Accepted risks: a delete made on a decision another device has changed but not yet synced, and a delete on one device
  racing an edit of the same file on another (what happens is the sync service's choice).
- **Details:**
  - *A delete run is recorded as a scan of kind `delete`.* A closed path and an event both need a scan, so the run
    adds one `scans` row (`kind = 'delete'`, whole root) in each root where it first records something; deleted
    paths close at it, and its `deleted`, `changed` and `error` events belong to it. It is finished when the run
    ends, however it ends. The last scan `filo report` shows per root counts only `kind = 'scan'`; the latest scan
    an export records includes delete runs, which only orders events. The report's "last run" is the delete scans
    sharing the latest start time (recorded to the nanosecond, so runs do not collide).
  - *What a skipped file leaves behind.* Size or modification time differs (the quick check): nothing is
    recorded; the next scan records the change. Same size and time but another hash: the new content is recorded
    with a `changed` event, as a scan would. Cannot be read: flagged unreadable with an `error` event, and exit 1.
    Gone, replaced (another inode), no longer the same kind, or a symlink pointing elsewhere: nothing is recorded;
    the message says to run `filo scan`. Cannot be deleted: nothing is recorded, it stays a candidate, and exit 1.
    A last `lstat` just before the removal checks inode, size and modification time against what was read.
  - *Only inside its root*. Before anything else, the recorded path must be a clean
    relative path below a clean, absolute root (no `..`), and every directory from the root down must still be a real
    directory, each checked with `lstat`: a symlink there means the tree changed since the scan (skipped, "run filo
    scan"). Directories above the root are not checked: a symlink there (a home directory moved to another disk) moves
    the whole root, which scans handle. The directory check is repeated at the last look before the unlink, since
    hashing a large file leaves time for a directory to be swapped. A path outside its root can only come from an
    altered register (`../../.ssh/id_ed25519` with that file's hash): it is refused with exit 1. The hash check alone
    does not stop that, since whoever can edit the register can usually read the file.
  - *Through the directory checked, never by path* (security review, issue #13). The directory holding the file is
    opened once, from the root down, each directory through the one above it (`os.Root`, `openat` with
    `O_NOFOLLOW`), each a real directory and the very one its `lstat` saw (same device and inode). The file's `lstat`,
    its symlink target, its hash, the last look and the removal all go through that open directory, so a directory
    swapped for a symlink cannot send any of them elsewhere. The last look also checks, by path, that every directory
    from the root down is still the very one opened, so a directory moved out of the root while the file was hashed
    (with a new one made in its place) stops the deletion. A copy kept for a duplicate is checked the same way, and
    pruning reaches each empty directory the same way, with the same check before the `rmdir`. What is left is a move
    in the instant between the last look and the removal: the file then removed is still the one checked, in the
    directory that was checked, wherever that has just been moved to. Only someone who can write to those directories
    can do that, and they could remove the file themselves.
  - *Through a private directory* (issue #21; Linux). After the last look, another file could be put at the name (an
    editor or Syncthing saving a new version by renaming it into place) and be deleted unseen. So the file is not
    unlinked at its name: a new directory `.filo-delete-<random>` is made next to it (mode 0700), opened, and checked
    to be that very directory (not a symlink, the one `lstat` sees at its name, empty), owned by the user and not
    writable by anyone else (only write access lets anyone replace an entry in it); the file is moved into it
    (`renameat`, through the open directories), looked at there (the same file on disk, kind, size and modification
    time as at the last look), then unlinked, and the empty private directory removed. If what was moved is not the
    file checked, it is not deleted: it is moved back to its name with `renameat2(RENAME_NOREPLACE)`, which never
    replaces anything, and the file is skipped ("changed as it was being deleted, so it was put back"). Putting it
    back restores exactly what the other program made; leaving it hidden would let Syncthing delete it everywhere. A
    file checked that then cannot be unlinked there (an append-only file) is put back the same way, and the run says
    it could not be deleted (exit 1). If its name is taken again by then, or `renameat2` is refused, it stays in the
    private directory and the run says where (exit 1). Such a directory, or one left by a run that was killed in
    between, is reported by every scan and never touched by Filo (see [Scan](scan.md)). A directory at the private
    directory's name that is not empty, or not the one opened, is never used and left alone: the file stays, and the run
    fails with exit 1.
    *Where no private directory can be had,* the file is unlinked at its name after the last look, as before #21, so
    the instant between the two remains there: when the directory cannot be made for a full disk, a used-up quota or
    a read-only filesystem (deleting must still free space on a full disk), and when the directory made comes out
    owned by someone else or writable by others (filesystems without Unix modes: FAT, exFAT, NTFS, network shares;
    the directory is then removed). The same happens if, in the instant after it is made, another user puts an empty
    directory of their own in its place; they could delete the file directly anyway. Other platforms always unlink at
    the name after the last look (untested).
  - *Removal* is `unlinkat` relative to the open directory: for a file or symlink without flags (it refuses a
    directory), and for a directory with `AT_REMOVEDIR` (it refuses a non-empty directory and a file). On Unix
    systems other than Linux, whose Go `syscall` package has no `unlinkat`, the removal goes through the open
    directory's `Remove` after an `lstat` through it (a swap between the two stays inside that directory); that and
    the fallback on other platforms are untested.
  - *A file deleted by filo is never "missing"*: pairing (returned files) skips deleted rows. A new file with a
    deleted file's content gets a `same_as_deleted` event, shown in the scan summary and the report.
  - *`[r]etention…`* keeps the file's `file_date`, works `keep_until` out again, and is recorded as a one-row batch
    with command `delete`. A retention that is still past says so; the file still leaves this run's list.
  - *Prompts* are read in the background, so Ctrl-C ends a wait for an answer; nothing is deleted after it.
- *Triggers* (see [Triggers](triggers.md)): the run ends by flagging the triggers due for review, and removes a
  fired trigger whose last file it deleted, with a line; `filo duplicates apply` removes one the same way.
- Scheduled runs only ever scan; Filo never schedules a deletion.
