# Filo: roadmap

**The future.** Of three documents, this is the future: `roadmap.md` (what Filo is not yet), `design.md` (the
present: what it is) and `history.md` (the past: how it got here).

Everything Filo does not do: the work planned, ideas, open questions, deferred improvements, and ideas rejected. What
Filo does today is in `design.md` and the subject files under `design/`; how it was built is in `history.md`. An item
stays here while it is discussed and designed. When work on it starts, its design moves into its subject's file under
`design/` (the first commit of its branch); when it is complete, nothing of it is left here. Items keep their numbers,
so gaps in the numbering are work already done, or ideas rejected (see Rejected, at the end: 14 is deleting to the
trash; 6 and 20 were rejected in the review of 2026-12-01). Last updated: 2026-12-01.

## Direction

Agreed 2026-11-17. Filo's job is the lifecycle of files: knowing what there is, deciding how long each file stays,
and getting rid of it safely when its time comes. The register is how it does that, not the job itself.

- **Filo knows and decides; it deletes because deletion needs its checks** (the re-hash, the root check and the
  hard-link check at the moment of deleting). **Any other action on files is done by standard tools, from lists
  Filo writes** (a list for `tar`, a script of `mv` lines the person reads and runs). This keeps it one tool, in the
  Unix sense of programs that work together. Clarified 2026-11-27: this rules out clones of file commands (`filo
  mv`, `filo cp`), not changes made through the export and bulk update, such as renaming a file by editing its
  `name` cell (built, see `design.md`).
- **Filo stays outside the file system.** Making Filo a file system (every move seen as it happens, no scans) was
  considered and not taken: a bug in it could then lose data on every read and write, while today a broken Filo
  leaves the files untouched and the worst case is a wrong register, which the snapshots cover (principle 3, fail
  safe). It is also far more work.

### The goal: finding files by tags, not by directories
Agreed 2026-11-19/20 (the "virtual file system" of commit f3b092a; not a file system, see above). Received files
land in one simple, stable structure (`received/YYYY/MM/YYYY-MM-DD British Gas Bill for October 2026.pdf`, 17b). The
person tags files in Filo (`sender:British Gas`, `type:bill`, `project:house sale`) and finds them by tag rather
than by a directory tree, from the command line or through a list piped to standard tools. A project is a tag, and
Filo can write a markdown note linking to its files. Tagging happens on any device: after a first pass that tags
everything, the routine is to drop a file in the inbox, tag it, and move it to `received/YYYY/MM/`. **Everything
about a file that is not in the file itself is shared between devices** (tags, retentions, file dates, rules,
policies, deletes by Filo) **for files in synced directories** (built: `design/sharing.md`), the only files that are on several devices;
what each device observes (roots, inodes, scan history) stays its own. Tags and retentions are matched differently
on the other device: a retention by content hash (an edited file needs a new decision), a tag by hash and then path
(an edit keeps it; see 9, and `design/tags.md`).

## Next three

Agreed in the review of 2026-12-01. A single priority order kept going stale (a need found in use rightly goes ahead
of the queue, and each feature built changes what is left), so the roadmap holds only the next three; the rest is
grouped by area, in no order, and the next three are picked again when one is done.

1. 43 restoring a register snapshot (the way back from `roots remove`)
2. 49 tag key definitions (the clutter in `filo tags`)

## Groups

- **Getting through the backlog** (working through the current CSV): 5a, 5b, 17b
- **Undo and safety net:** 43, 16, 27a, 27b, 46
- **File deletes** (privacy, performance and space recovery): 35, 13, 15
- **Retention policies:** 47, 10, 17a
- **Organising files:** 49, 21, 18b, 29
- **Content integrity:** 7a, 7b, 7c, 8
- **Scans and visibility:** 23, 24, 28, Later a, Later e
- **Platforms:** 50
- **Internals and docs:** 25, 26, 30, 32, 33, 9d
- **Long term:** Later c

## Items

Each item: what it is, then its value (V) and complexity (C), rough estimates on a scale of 1 to 10, then any notes
from earlier discussions. Notes are starting points for the design, not decisions, unless they say so.

### 5a. Progress line in the report (V6, C2)
A line in `filo report` showing how far dating has got: files with a `file_date`, files with a retention, and per
directory what is left. The report's "Where most need one" list already covers part of the last.

### 5b. `filo export --needing-retention` (V6, C2)
Writes only the files the report counts as needing a retention, so each CSV is shorter and holds only work still to
do.

### 7a. `filo scan --verify` (V5, C3)
A scan re-hashes only files whose size, mtime, ctime or inode changed, so bytes that rot in place go unnoticed until
backups have pruned the good copy. `--verify` re-hashes everything and reports content that changed with nothing
else changing. The register's hash is the reference, so it finds rot that happened after Filo first hashed a file
(an edit not yet scanned shows by its mtime, so it is told apart), not corruption from before.

### 7b. Checking sidecar hash files (V3, C3)
Sidecar files (`file.sha256`, `SHA256SUMS`) give a reference from outside, which finds corruption from before the
first hash. They can be checked against the register's SHA-256 at no extra read (MD5 or SHA-1 sidecars would need
another read); a mismatch (corruption, or a sidecar left from before an edit) is reported, never resolved. Perhaps a
separate `filo verify [DIR]`.

### 7c. Vital files and `filo export checksums -o FILE` (V4, C4)
Making references easy for files that are vital: a "vital" flag on files and one standard `SHA256SUMS` file
(checkable with `sha256sum -c`) written where the person chooses. Writing a sidecar next to each file was considered
and is not proposed: it would be a new kind of write into the scanned trees, and each sidecar would arrive at the
next scan as a new file needing a retention.

### 8. Backup awareness (V6, C8)
Principle 2 says backups make deletion recoverable; Filo cannot check it. Being in a directory Vorta backs up is a
weak signal (the backup may not have run, may have failed, or may predate the current content). The strong one is
"this content is in archive X from date Y": match Borg archive listings (path, size, mtime, perhaps a content hash;
Borg's listing options to be checked against its documentation) against the register, giving each file a "last seen
in a backup" date. It may only ever add warnings to `filo dispose` ("in no backup"), never make deleting easier.
Open: reading Borg directly or through Vorta's settings, the cost of listing a large archive, the repository
passphrase, and that Borg runs on another machine.

### 9d. Backing up the snapshots (V4, C1)
A docs task, no code: a note in `design/register-snapshots.md` on getting the snapshots off the machine, so a lost
disk does not take the register with it. A snapshot is a finished file that nothing opens for writing, so unlike the
live database it is safe to copy with standard tools: (a) make the snapshot directory a one-way synced directory to
a machine that is backed up, or (b) back the snapshot directory up directly. Each device's snapshot directory must
stay its own: a snapshot's name holds only its time, so in a directory shared by two devices each device's rotation
would prune the other's snapshots, two snapshots taken at once would collide, and a restore could pick up another
device's register.

### 10. A summary for scheduled scans (V3, C2)
A short line ("4 files past retention, 2 need a decision") a timer can pass to a desktop notification, so candidates
do not sit unnoticed. Filo still never deletes on its own. Perhaps with it, a finer split of exit codes.

### 13. Removing empty directories (V5, C4)
Removing directories that hold no files and were already there (`filo dispose` already removes the directories its own
run empties, see `design/disposal.md`). Destructive, so through `filo dispose` and `internal/dispose`, for example
`filo dispose --empty-directories [DIR]`. Proposed: a fresh walk finds the directories with no files at any depth (the
register does not store directories); the list is shown and Filo asks (or `-y`); each is removed bottom-up with the
call that refuses a non-empty directory; never a root, a mount point, a directory that could not be read, or one
under the ignore rules. Open: whether a directory holding only `.DS_Store`, `Thumbs.db` or `desktop.ini` counts as
empty (today it does not); and that some programs need their empty directories (a maildir's `cur`, `new`, `tmp`;
`.git/refs/tags`; project skeletons), which argues for listing them and letting the person choose, as `filo dispose`
does.

### 15. Where the space goes (V5, C3)
A report section, or `filo find --sort size`, showing the largest directories and files and how much of it is past
retention or in duplicates, so the person knows which directory to date first.

### 16. Undoing an update batch (V5, C6)
Undo a retention CSV applied by mistake. Every batch is already recorded (`review_batches`, `reviews`), so most of
what it needs is there.

### 17a. Suggested directory rules (V3, C5)
Point out directories where most files already share one policy and offer the `filo rules add` that would cover the
rest. A suggestion only, never applied on its own. Worth less since records are filed by date
(`00-records/YYYY/MM/`), where a directory no longer says what kind of file it holds.

### 17b. File rules (V6, C5)
Rules on file names rather than directories: a rule matches a name pattern (`BritishGas-*-YYYYMMDD.pdf` in
`00-inbox`) and pre-fills the export with what it proposes: the `name` (`YYYY-MM-DD British Gas Bill Period.pdf`),
the `directory` (`00-records/YYYY/MM`), the `file_date`, the retention and tags (also from the deferred improvements:
rules that tag by name pattern, `*British Gas*` gives `sender:British Gas`). Nothing moves before the person has seen
it: they read the CSV, correct it, and `filo update` lists every rename and move and asks, as today. Absorbs 34
(received documents, from 2026-11-19), whose convention it serves:
- **Inbox.** One directory where everything received lands. Each file is renamed `YYYY-MM-DD sender
  description.ext` and filed. `file_date` is already read from a date in a name, and directory rules already match
  name globs at any depth.
- **Archive.** `received/YYYY/MM/` (now `00-records/YYYY/MM/`), the directory chosen from the date in the name when
  the file is filed and never changed afterwards, so paths stay stable. A name with no date is not filed and stays
  in the inbox.
- **Inbox ageing.** A report line for files in the inbox longer than N days, from `first_seen_scan`, so the inbox
  does not become a new pile. Needs a root setting that marks a directory as an inbox.
- **Default and required attributes** (added 2026-12-01; needs 49 first). A rule names `key:value` tags with a default
  value (`sender:British Gas`), pre-filled in the export for the person to correct, or keys a file must have
  (`period_from`, `period_to`). A missing required value is a reminder, never a blocker, as "new, needs a date" is:
  the report counts the files that lack one ("12 files need `period_from`"), the export shows each row's missing
  keys, and `filo update` refuses a row that clears one. No prompting file by file: the CSV stays where the work
  is done. Directory rules could carry the same (`club-secretary/` gives `custodian:club`), one mechanism for both.

### 18b. Project notes and packages, notes and tasks (V5, C9)
Pull a project's files together. By the direction above, Filo writes the list and a standard tool does the copying
(`filo find --tag "project:trip" -0 | tar --null -T - -czf trip.tgz`), or Filo writes a copy script (21). Filo itself
never copies files into the scanned trees: the copies would come back as new files and new duplicate groups.
Project notes (proposed 2026-11-19): Filo could also write one markdown note per project, with a link to each
file, never into a scanned tree, where each regeneration would show as a changed file needing a decision. The output is deterministic (sorted, no timestamps, written only when it changed) so two
devices never make conflict copies. A relative link works on a device only if the note and its targets are in the
same synced directory. It is Filo's first write beside the register, so it comes after the delete work. The tag
index pages (built 2026-11-22, `design/tag-index-pages.md`) may make these notes unneeded: a project is a tag, and
its tag page lists its files; to settle when 18b is picked.
Notes and tasks (the former Later d, merged 2026-12-01): notes on a file; tasks, some with files and some without;
possibly a productivity system built on the register (a recurring check on a file, such as an annual look at a
seven-year record, is a task). A change of scope from "Filo owns lifecycle" that needs its own discussion first; by
the direction above it may be a separate tool reading the register. Proposed 2026-11-22, not designed: tasks and
events could live on a CalDAV server (the person's calendar and task lists), each with a link to its files, rather
than in Filo. (Holds were dropped on 2026-11-12: a file that must be kept gets a later retention or `forever`.)
A large item: broken down into smaller ones when it is picked.

### 21. Script mode (V4, C7)
For the cautious: instead of acting, Filo writes a script that does it, for the person to read and run (`filo dispose
--script -o FILE`; later empty directories, a revert (27a), a project package (18b)). A script is an `-o` file, so
it fits the hard rules. The checks at the moment of deleting have to travel with the script (each line re-checks the
hash with standard tools before `rm`); file names are untrusted, so quoting them safely is the hard part; and Filo
records what it planned, so the next scan records a file gone with its hash matching as deleted by the script.

### 23. All of a scan's events (V3, C2)
A scan shows the first 10 events of each kind and `… N more`; the report shows only the latest events overall, so
the rest of a large scan's events (500 missing after a directory was moved outside the root) cannot be listed.
Perhaps `filo report --scan N`.

### 24. A root's last whole scan (V3, C1)
`filo roots` and the report show the last scan, which may have been partial (one directory), so a root can look
recently checked when most of it was not. Showing the last whole-root scan as well needs one store query.

### 25. Paths inside notes and reasons as structured parts (V2, C4)
`Problems` and select-mode results (`delete`, `update`) shorten the paths in their reasons where a path starts (at
the start of the text, or after a space or an opening bracket), so a file name holding ` /data/` is still shortened
against the root `/data`. The fix is to pass paths in notes and reasons as structured parts (a root and a relative
path) rather than rewriting text. Shortening notes (an event's detail, a symlink's target) was tried and taken back
on 2026-11-15: an absolute symlink target read as a relative one, and in a list grouped by root a note was shortened
against the wrong root.

### 26. Telling a terminal from a character device (V2, C1)
The prompt check treats standard input as a terminal if it is any character device, so `filo dispose </dev/null`
asks, reads end of input and deletes nothing (safe, but it should print the no-terminal message instead). A real
check needs `golang.org/x/term` or `golang.org/x/sys` (already an indirect dependency) used directly: a new direct
dependency, which needs the person's agreement.

### 27a. `filo revert`: undo a rearrangement (V5, C7)
A person rearranges files and directories, then after hours or days prefers the old layout: Filo moves things back
to where they were at an earlier scan. Locations only; content recovery is the job of backups. The data is kept
already: paths are stored as intervals of scans, so the tree at any scan is known. Deferred on 2026-11-13 (it was the
earlier iteration 4: a zip of the files taken before a reorganisation covers it, and a revert only works if a scan
ran before the moves, which a timer gives). By the direction above, Filo would write a script of `mv` lines (21)
rather than move files itself. It can only undo moves Filo paired; conflicts (the old path taken, the file gone or
unreadable, another filesystem) are reported and skipped, never resolved.

### 27b. Confirming a possible move (V3, C3)
A scan reports "same name, different content" as a possible move and never pairs it. Confirming it would join the
two, so the file keeps its history; its content changed, so it still needs a new date.

### 28. Setting up scheduled scans (V5, C2)
`design/commands.md` leaves scheduling to a systemd user timer; the README has an example, not yet
tested. Filo could print the unit files ready to install (`Persistent=true`, low CPU and I/O priority); by the
direction above it does not install them itself.
Several items lean on regular scans: 10, 27a, 9.

### 29. Links in exports (V5, C3)
`filo export --links`: a column whose cell opens the file (and, for duplicates, its directory) from the spreadsheet,
so copies can be checked with a click. Mainly for duplicates. Whether a spreadsheet makes such a cell clickable is to
be checked in Calc first; the column is display-only, and file names inside it are untrusted.

### 35. Forgetting deleted files (V6, C4)
Raised 2026-11-19, while designing tags. A file Filo deletes keeps its register row forever (`design/disposal.md`:
"those rows are the history of what Filo deleted"): its name, path, hash, size and retention, its path
history, events, review and export rows, and its tags. Snapshots hold copies for up to 31 days, and the
copies kept before a schema upgrade are never rotated. So a bill deleted because its seven years were up is still
named in the register, which outlives the retention that deleted it.
- What the history is used for: the report's "deleted by filo" counts and sizes, the "same content as a file
  deleted on …" hint, and telling another device that a missing file was deleted by Filo. None of these needs
  names or paths for long.
- Idea: after a grace period (long enough for every device to sync the delete, for example 90 days), forget a
  deleted file entirely (its rows, paths, events, tags, review and export rows), keeping only counts and sizes for
  the report.
- Open: the period, and whether it is a setting; what happens to snapshots and the pre-upgrade copies; whether the
  register's `freelist` needs a `VACUUM` so forgotten names are really gone from the file; how it fits 9's delete
  records, which other devices read.

### 43. Restoring a register snapshot (V5, C3)
Agreed as wanted on 2026-11-27; promoted from the deferred improvements, where it was one line.
Restoring is by hand today (see `design/register-snapshots.md`, "Restoring"): with no filo running, move `filo.db`
and its `-wal` and `-shm` files aside and copy a snapshot in, where forgetting the `-wal` file can let SQLite apply
newer changes to the old copy. Worth more now that one update can clear retentions, remove tags, and rename and move
files: the snapshots are the safety net for a bad CSV, so going back should be one command.
Design agreed on 2026-12-02:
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
  5. A snapshot from before schema 14 has no device identity: restoring it makes this a new device (one line).
  6. Where the current register is kept.
  If the current register cannot be read, one line says so in place of 2 to 4.
- **Keeping the current register.** As `filo-before-restore-<time>Z.db` in the snapshot directory, outside the
  rotation (like the copies made before an upgrade), listed and restorable, removed only by the person. It is made
  with `VACUUM INTO`, which works whatever the register's schema; if that fails (a damaged file), its `.db`, `-wal`
  and `-shm` are moved aside as they are. If neither works, the restore is refused.
- **The swap.** Under the lock: the old `-wal` and `-shm` are dealt with first, so SQLite cannot apply them to the
  restored file, then the prepared copy is renamed over `filo.db` in one step (never a moment with no register) and
  flushed as snapshots are.
- **Restored mark.** The restore records in the restored register's `meta` that it was restored, so the next sync
  takes its own journal's newer lines in without asking "restored or copied?" (a timer does not stall). Copy
  detection stays for every other case.
- **SQLite versions.** The SQLite file format is stable and readable by any newer SQLite; Filo's SQLite is embedded
  through `modernc.org/sqlite`, pinned in `go.mod`. A file this build's SQLite cannot read (an older build meeting a
  newer file) fails the open check before anything changes.
- **Follow-ons.** Since 2026-11-29 a restore is the only way back from `filo roots remove` (item 45), whose warning
  says so; once built, that warning and `design/register-snapshots.md`, "Restoring", name the command.

### 46. Which device made each change (V4, C3)
Raised on 2026-11-29 with per-journal trust (45). Show who made a decision, for example in `filo info`'s history
("retention set to bills by laptop"), and record it for local decisions too. Shared decisions already carry it:
every journal line is signed by the device that wrote it.

### 47. Retention until a trigger (V5, C5)
Keep a file until something happens (until the car is sold), or for a time after it (one year after the car is sold),
instead of until a date. Proposed by the person on 2026-11-29, shaped in the review of 2026-12-01, not designed yet:
a trigger is a fourth kind of retention policy, beside a date, a duration and `forever`. Filo asks regularly whether
each pending trigger has happened (10 could carry the reminder); a trigger may have an expected date. Once the person
confirms it happened, the policy's duration runs from that date. While it is pending the file is kept, never
eligible (fail safe).

### 49. Tag key definitions (V6, C6)
Raised 2026-12-01: `filo tags` gets cluttered by keys whose values differ from file to file (`period_from`,
`invoice`), and the clutter makes the person hesitate over what to tag. A `key:value` tag is an attribute and a bare
tag is a tag; each key gets a definition:
- **Type:** date, number, string, or a list of allowed values; unknown when it cannot be told. **Once or several
  times per file**, once by default.
- **Deduced, never declared first:** a new key takes its type from its first value (a date: date; a number: number;
  otherwise string), once per file. The upgrade sets each existing key the same way from all its values: a mix is
  unknown, for the person to clean up, and a key that some file has more than once is several times per file.
- **What it gives:** `filo tags` shows a date, number or string key as one line (key, type, how many files) and a
  list key in full; `filo tag` and `filo update` refuse a value that does not fit, or a second value of a
  once-per-file key, and say why; `filo find` and the tag index's find page search by range
  (`period_from<=2026-03-31`), with the register's indexes to match.
- **Shared through the journal**, as policies and rules are.
- **To settle when picked:** changing a definition, and what happens to values that no longer fit (listed and
  refused, never guessed); identifiers that look like numbers (`00123`, account numbers) must not lose their zeros
  or be deduced as numbers; booleans are left out (a bare tag is already yes or no).

### 50. macOS support (V4, C5)
Raised 2026-12-01, when the check workflow first ran the tests on macOS (item 22's pull request): they failed, so
releases and checks are Linux only until this is done (see `design/releases.md`). Filo builds for macOS, but:
- **Renaming and moving are refused.** `filo update` renames and moves only with a rename that never replaces a file,
  and only Linux's (`renameat2` with `RENAME_NOREPLACE`) is wired in; macOS has `renamex_np` (or `renameatx_np`)
  with `RENAME_EXCL`, to be called directly as `renameat2` is, without a new dependency. Disposal's move into a
  private directory before deleting (`removeVerified`) is Linux only for the same reason.
- **Bash completion needs bash 4** (`mapfile`); macOS ships bash 3.2. Either a script that works in 3.2 (a `while
  read` loop, keeping the rule of no word splitting or globbing), or bash 4+ documented as a requirement and the test
  skipped on an older bash.
- **Tests that assume Linux:** the temp directory `/var/...` is `/private/var/...` once symlinks are resolved, so
  comparisons with an opened path fail (`TestPeek`, `TestDBDirSymlinkResolved`, `TestOpenCreates`,
  `TestAbsorbCarriesSyncedDirs`); APFS ignores case by default, so `TestIndexesRefusals`' `TAGS.html` exists already
  (the behaviour on a case-insensitive file system wants a look, not only the test); `TestFileGet`'s table is laid
  out differently on macOS (not investigated).
- **What passed:** every other package's tests (the walk, hashing, reconcile, the journal, the tag index and the
  rest); only `internal/cli`, `internal/dispose` and `internal/store` failed. The code marked "Untested: only Linux
  builds are tested" still needs going through.
- **When done:** macOS back in `check.yml` and `release.yml`, the darwin builds back in `.goreleaser.yaml`, and the
  README's Install says macOS again. Only a CI run can check each fix; the dev container cannot run macOS.

### Docs

Improvements to the three documents themselves, suggested on 2026-11-17 after the split.

#### 30. A test that keeps design.md's output examples honest (V6, C3)
The examples in `design.md` are excerpts of the golden files in `internal/cli/testdata`; they drift again as soon
as output changes and the doc is not updated. A test could check that every example block in `design.md` still
appears in a golden file, so a change to the output that is not carried into the doc fails the build. A Go test
reading a document is a small coupling; in return "design.md matches the app" becomes a check, not a habit.

#### 32. history.md append-only (V3, C1)
New entries go at the end, dated, and old ones are never rewritten, so the past cannot drift the way `design.md`
did. A rule for `CLAUDE.md`, no code.

#### 33. Short roadmap items until one is picked (V3, C1)
An item holds its value and complexity and a few lines of what and why; detailed design notes are written only
once it is chosen, so the roadmap stays a list that can be scanned and reordered. Some items above already hold
more (carried over from the old open questions); they are trimmed when reviewed. A rule for `CLAUDE.md`, no code.

### Later a. `filo find`, the query view (V6, C3)
Viewing the register: `filo find [DIR] [--name GLOB] [--larger SIZE] [--smaller SIZE] [--modified-before DATE]
[--modified-after DATE] [--status S] [--empty] [--sort size|modified|keep_until]`, cut at N rows in a terminal with
"… N more", all rows when piped. It filters on what the register holds: size, mtime, `file_date`, `keep_until`,
status, and first seen (`first_seen_scan`, the register's own date, which a copy or restore cannot reset). Not on
creation time (many filesystems do not record it, and a copy, restore or sync resets it) or access time (not stored;
`relatime` and `noatime` mounts make it unreliable, and Filo reads with `O_NOATIME` so as not to disturb it). Empty
files are shown through it (`--empty`); until then a count line in `filo report` would keep them visible. `filo
find` with `--name` is built (see `design/finding-files.md`); this adds the other filters. Also later (proposed 2026-11-21): `--include-missing` and `--include-deleted`, since `filo find` lists
only files present now.

### Later c. A UI in place of the CSV (V8, C10)
Including viewing and editing the register in place. Everything hangs off the stable file ID, so none of it needs the
register to change shape. Open: the technology.

### Later e. A watcher (V3, C8)
Seeing changes as they happen (`inotify`/`fanotify`) instead of on the next scan. Rejected (below, "A daemon")
rejects a daemon unless near-real-time change detection is needed; a scheduled scan does the job, and inotify needs
one watch per directory and drops events when its queue fills.

## Deferred improvements

Smaller improvements to what exists, noted while it was built. Not prioritised.

- **Sharing decisions (from 9):** devices on different Filo versions sharing a synced directory (raised by the
  person, 2026-11-28): a line of a kind an older build does not know is kept but skipped, and nothing applies it
  once that device is upgraded, while its own decisions meanwhile may overwrite what it said unseen. Replay the
  kept lines a newer build understands, after an upgrade, in order; meanwhile report "N decisions from a newer Filo
  not applied: upgrade", and do not write a decision over something those lines touch. Also: compacting a journal (a device dropping its own lines that a later line of its own
  replaces; every device keeps every line, so it needs its own signed "compacted to line N" line); handing a synced
  tag index to another device beyond the one command; offering a tag index at the top of a directory when it is
  marked synced (noted with 44).
- **Register:** skipping a snapshot when a scan changed
  nothing, if registers grow large (every run that writes copies the whole register); an atomic no-replace rename
  for snapshots (needs `golang.org/x/sys`), so a program not taking Filo's lock cannot slip a file in under the
  snapshot's name.
- **Moves:** pairing across roots whichever root is scanned first (today a file moved to another root is linked only
  when the old root is scanned first); statting the old path of same-hash files outside a scan's scope, so a file
  moved in from outside it keeps its history; pairing moves by inode instead of hash, to avoid hashing moved files.
- **Symlinks:** checking them beyond the broken flag.
- **Platforms:** a Windows build (the OS-specific code sits behind small functions; locking is the missing piece:
  non-Unix builds refuse to open the register).
- **Dates:** reading `file_date` from photos' EXIF data (needs a library).
- **Deleting:** opening each directory from the root and unlinking relative to it, so a directory swapped in the
  microseconds after the last look is not followed (today the directories on the path are checked by name).
- **Hashing:** partial hashing of very large files (size plus first and last megabyte, full hash on demand), if first
  scans of large media are too slow; it would need a "partial" marker per hash and a full hash before any disposal.
- **"Last verified":** a file's last verified time, derived as the latest completed scan whose scope covers its
  path, if something needs it.
- **Help and errors:** rewriting the help's words (only their layout was redone), and reviewing the wording of the
  errors.
- **Tiers as review intervals:** tier directories (bronze, silver, gold, platinum) were rejected (see Rejected,
  below); kept as an idea: tiers become default review intervals.

## Rejected

Ideas considered and not taken, with the reasons, so they are not raised again without them. An item above that
contradicts one of them is a discussion when the roadmap is reviewed.

- **Quarantine, the recycle bin, holds and `filo restore`** (rejected 2026-11-12). Deletion is permanent and backups
  make it recoverable; the confirmed list and the re-hash check keep it safe. The bin fills up with large files and is
  missing on network disks. A hold is a later retention or `forever`. A restored file is a new file. Considered
  again on 2026-11-17 (deleting to the trash) and rejected again: a vital file should already be in a backup; a file in
  the trash is not deleted, so its retention is not really carried out; and a file restored from the trash, or moved
  out of it to somewhere else, comes back to Filo as a new file with no history.
- **More checks at the moment of deleting** (rejected 2026-11-12): recently modified, lock and sync companion files,
  open in a process. See Disposal.
- **Relinking a restored file to its deleted record** (rejected 2026-11-12): it would carry the old, passed retention
  onto a file the person just chose to bring back. It comes back as a new row, with a hint.
- **Filling `retention` from a filesystem creation date** (rejected 2026-11-12): many filesystems do not record one,
  and a copy, restore or sync resets it. `file_date` is typed, or read from the file name.

- **Reading a retention from the file itself** (frontmatter, Office or PDF properties, extended attributes;
  rejected 2026-11-13). A date stored in the file can be changed under the register, which then has to decide which
  one wins; the register stays the one source of truth.

- **Tier directories** (bronze, silver, gold, platinum). A good workflow, but moving files breaks links (recent-file
  lists), scatters one subject across tiers, and ties lifetime to location.
- **Review date stored inside each file.** Fragile: many editors drop extended attributes on save, and some formats
  cannot carry properties. Losing it fails safe but causes churn, and it cannot hold floors reliably.
- **A daemon.** A scheduled scan does the job; a daemon adds state, file watching limits and failure modes. Revisit only
  for near-real-time change detection.
- **Device tracking in the database.** Unneeded while the database is per device and never synced. Revisited on
  2026-11-28 for sharing decisions (9): each register gets a device ID, while the register itself stays per device.
- **One database per root** (the first Go design, with the database in `<root>/.filo`). Several roots on one device
  meant several registers to manage; one database with a `roots` table replaced it on 2026-11-11.
- **Themed command and project names** (the earlier "dirge" idea, funeral-style subcommands). Plain names win.
- **Building search: Filo does not index file contents** (narrowed 2026-11-20). Existing indexers and document
  managers (Paperless-ngx for received documents, desktop indexers) already search inside files. Finding files by
  name and tag over what the register holds (`filo find --name` and `--tag`) is a lookup, not search, and is the goal (see Direction).
- **Duplicates: one decision for all copies** (item 6, rejected 2026-12-01). Duplicates are reduced to one copy
  (`filo duplicates`); identical content kept on purpose, such as the same terms and conditions with each yearly
  renewal, has its own file date for each copy, so one decision shared by all copies would be wrong.
- **A dnf or apt repository for the packages** (rejected 2026-12-02, with item 51). Installing from a repository
  would bring updates with the system's, but it has to be hosted, signed in each format's own way and kept up as
  keys rotate, too much for one user today; a release's signed `.rpm` and `SHA256SUMS.sig` are enough. Revisit if
  other people install Filo.
- **The Filo directory** (item 20, rejected 2026-12-01): one synced directory per device that Filo may write into.
  Its uses went elsewhere: the decision journals to `.filo/` of each synced directory (9), project pages to the tag
  index (38), and snapshots off the machine to a sync or backup tool (9d); so Filo needs no extra place to write.
