# Filo: roadmap

**The future.** Of three documents, this is the future: `roadmap.md` (what Filo is not yet), `design.md` (the
present: what it is) and `history.md` (the past: how it got here).

Everything Filo does not do: the work planned, ideas, open questions, deferred improvements, and ideas rejected. What
Filo does today is in `design.md` and the subject files under `design/`; how it was built is in `history.md`. An item
stays here while it is discussed and designed. When work on it starts, its design moves into its subject's file under
`design/` (the first commit of its branch); when it is complete, nothing of it is left here. Items keep their numbers,
so gaps in the numbering are work already done, or ideas rejected (see Rejected, at the end: 14 is deleting to the
trash; 6 and 20 were rejected in the review of 2026-12-01). Last updated: 2026-12-06.

## Contents

Kept in step with the headings: an item added, renamed or removed changes its line here too.

- [Direction](#direction)
  - [The goal: finding files by tags, not by directories](#the-goal-finding-files-by-tags-not-by-directories)
  - [The next problem: the initial import](#the-next-problem-the-initial-import)
- [Next three](#next-three)
- [Items](#items)
  - [New features](#new-features)
    - [10. A summary for scheduled scans (V3, C2)](#10-a-summary-for-scheduled-scans-v3-c2)
    - [28. Setting up scheduled scans (V5, C2)](#28-setting-up-scheduled-scans-v5-c2)
    - [55. Reviewing files in force (V4, C4)](#55-reviewing-files-in-force-v4-c4)
    - [17a. Suggested directory rules (V3, C5)](#17a-suggested-directory-rules-v3-c5)
    - [17b. File rules (V6, C5)](#17b-file-rules-v6-c5)
    - [60. Expected files (V5, C3)](#60-expected-files-v5-c3)
    - [18b. Project notes and packages, notes and tasks (V5, C9)](#18b-project-notes-and-packages-notes-and-tasks-v5-c9)
    - [21. Script mode (V4, C7)](#21-script-mode-v4-c7)
    - [27a. `filo revert`: undo a rearrangement (V5, C7)](#27a-filo-revert-undo-a-rearrangement-v5-c7)
    - [46. Which device made each change (V4, C3)](#46-which-device-made-each-change-v4-c3)
    - [61. Pruning old exports (V3, C2)](#61-pruning-old-exports-v3-c2)
    - [35. Forgetting deleted files (V6, C4)](#35-forgetting-deleted-files-v6-c4)
    - [15. Where the space goes (V5, C3)](#15-where-the-space-goes-v5-c3)
    - [54. Files that change (V4, C3)](#54-files-that-change-v4-c3)
    - [7a. `filo scan --verify` (V5, C3)](#7a-filo-scan---verify-v5-c3)
    - [7b. Checking sidecar hash files (V3, C3)](#7b-checking-sidecar-hash-files-v3-c3)
    - [7c. Vital files and `filo export checksums -o FILE` (V4, C4)](#7c-vital-files-and-filo-export-checksums--o-file-v4-c4)
    - [8. Backup awareness (V6, C8)](#8-backup-awareness-v6-c8)
    - [Later c. A UI in place of the CSV (V8, C10)](#later-c-a-ui-in-place-of-the-csv-v8-c10)
    - [Later e. A watcher (V3, C8)](#later-e-a-watcher-v3-c8)
  - [Improvements to existing features](#improvements-to-existing-features)
    - [5a. Progress line in the report (V6, C2)](#5a-progress-line-in-the-report-v6-c2)
    - [5b. `filo export --needing-retention` (V6, C2)](#5b-filo-export---needing-retention-v6-c2)
    - [16. Undoing an update batch (V5, C6)](#16-undoing-an-update-batch-v5-c6)
    - [27b. Confirming a possible move (V3, C3)](#27b-confirming-a-possible-move-v3-c3)
    - [13. Removing empty directories (V5, C4)](#13-removing-empty-directories-v5-c4)
    - [23. All of a scan's events (V3, C2)](#23-all-of-a-scans-events-v3-c2)
    - [24. A root's last whole scan (V3, C1)](#24-a-roots-last-whole-scan-v3-c1)
    - [Later a. `filo find`, the query view (V6, C3)](#later-a-filo-find-the-query-view-v6-c3)
  - [Bugs](#bugs)
  - [Documentation](#documentation)
  - [Development](#development)
    - [57. Package tests for the logic moved out of the CLI (V3, C2)](#57-package-tests-for-the-logic-moved-out-of-the-cli-v3-c2)
    - [50. macOS support (V4, C5)](#50-macos-support-v4-c5)
- [Deferred improvements](#deferred-improvements)
- [Rejected](#rejected)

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
land in one simple, stable structure (`received/YYYY/MM/YYYY-MM-DD Acme Energy Bill for October 2026.pdf`, 17b). The
person tags files in Filo (`sender:Acme Energy`, `type:bill`, `project:house sale`) and finds them by tag rather
than by a directory tree, from the command line or through a list piped to standard tools. A project is a tag, and
Filo can write a markdown note linking to its files. Tagging happens on any device: after a first pass that tags
everything, the routine is to drop a file in the inbox, tag it, and move it to `received/YYYY/MM/`. **Everything
about a file that is not in the file itself is shared between devices** (tags, retentions, file dates, rules,
policies, deletes by Filo) **for files in synced directories** (built: `design/sharing.md`), the only files that are on several devices;
what each device observes (roots, inodes, scan history) stays its own. Tags and retentions are matched differently
on the other device: a retention by content hash (an edited file needs a new decision), a tag by hash and then path
(an edit keeps it; see 9, and `design/tags.md`).

### The next problem: the initial import
Named on 2026-12-06: the first big pass over the files already there (5,236 files, 4,853 with no retention), many
without a `file_date`, covers, tags or a retention. The daily inbox is lighter and gains from the same work. The plan:
a working session with the export's `link` column (item 29) first, to see what comes up, before building anything.

- **Not the friction:** the size of the CSV (filtered in the spreadsheet), repeated decisions (fill-down), progress
  (the count falls). Two screens make it easy; on one it is fiddly, which only a UI would fix (Later c). A target
  date or a daily number was judged overkill.
- **The friction:** choosing tag keys (`issuer` or `sender`, `about` or `subject`) and whether reference numbers are
  tags, which makes the work easy to put off. A rule of thumb (not a Filo rule): a tag is for finding several files,
  so a recurring account number is a tag (`account:`) and a one-off invoice number goes in the name or nowhere. Keys
  can be renamed later with `filo tags rename`.
- **Parked until after that session:** notes on each key (a tagging guide shown in `filo tags`, shared through the
  journal), and a warning, never a refusal, when `update` or `tag` brings in a key no file has yet, listing the keys
  in use (about C3). Checks for near-duplicate values and closed lists of values rank lower: the doubts are about
  keys.

## Next three

Agreed in the review of 2026-12-01. A single priority order kept going stale (a need found in use rightly goes ahead
of the queue, and each feature built changes what is left), so the roadmap holds only the next three; the rest is
grouped by kind (see Items), in no order, and the next three are picked again when one is done.

Picked on 2026-12-06, in this order: 57 (package tests for the logic moved out of the CLI) and 55 (reviewing files
in force). The third is still to pick.

Agreed in the review of 2026-12-06, not done yet (a change of its own): group the items by goal, the problem they
solve, with the kind (feature, improvement, bug, docs, development) as a tag, since grouping by kind did not help pick
the next three. Next three becomes a short numbered list, one line each with V and C (its reasoning moves to
Direction); a "Quick wins" line lists items of V5 or more and C3 or less; the contents list keeps only the group
headings; the Later items are numbered. A first guess at the groups, to go over one at a time:
- **Getting through the files, the initial import:** 5a, 5b, 17b, 17a, 16, 13, 27b, 15.
- **Trusting the files are intact:** 7a, 7b, 7c, 8, 54.
- **Running without the person:** 10, 28, 60, Later e.
- **Finding things:** Later a, 18b, 55.
- **The register itself:** 35, 61, 23, 24, 46 (15 could go here instead).
- **Development:** 57, 50, 21. Bugs stay a group of their own.

## Items

Each item: what it is, then its value (V) and complexity (C), rough estimates on a scale of 1 to 10, then any notes
from earlier discussions. Notes are starting points for the design, not decisions, unless they say so. Items are
grouped by kind (agreed 2026-12-05), related items next to each other within a group, in no order of priority.

### New features

What Filo cannot do at all yet.

#### 10. A summary for scheduled scans (V3, C2)
A short line ("4 files past retention, 2 need a decision") a timer can pass to a desktop notification, so candidates
do not sit unnoticed, and the triggers due for review (`design/triggers.md`) counted with them. Filo still never deletes on its own.
Perhaps with it, a finer split of exit codes.

#### 28. Setting up scheduled scans (V5, C2)
`design/commands.md` leaves scheduling to a systemd user timer; the README has an example, not yet
tested. Filo could print the unit files ready to install (`Persistent=true`, low CPU and I/O priority); by the
direction above it does not install them itself.
Several items lean on regular scans: 10, 27a, 9.

#### 55. Reviewing files in force (V4, C4)
Proposed by the person on 2026-12-06, with item 52: a file whose cover has no end (`2026-12-06..`, terms and
conditions, a current policy schedule) stays correct only if the person notices when it is replaced, and nothing
prompts them; `filo report` only counts such files (`design/covers.md`). A periodic "still current?" for them,
oldest first: each confirmed (asked again later) or closed. Probably reuses the triggers' review pattern (a review
period, due items counted in the report; `design/triggers.md`) rather than a new one.

#### 17a. Suggested directory rules (V3, C5)
Point out directories where most files already share one policy and offer the `filo rules add` that would cover the
rest. A suggestion only, never applied on its own. Worth less since records are filed by date
(`00-records/YYYY/MM/`), where a directory no longer says what kind of file it holds.

#### 17b. File rules (V6, C5)
Rules on file names rather than directories: a rule matches a name pattern (`AcmeEnergy-*-YYYYMMDD.pdf` in
`00-inbox`) and pre-fills the export with what it proposes: the `name` (`YYYY-MM-DD Acme Energy Bill Period.pdf`),
the `directory` (`00-records/YYYY/MM`), the `file_date`, the retention and tags (also from the deferred improvements:
rules that tag by name pattern, `*Acme Energy*` gives `sender:Acme Energy`). Nothing moves before the person has seen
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
- **Default and required attributes** (added 2026-12-01; builds on the tag key definitions, `design/tags.md`). A rule
  names `key:value` tags with a default value (`sender:Acme Energy`), pre-filled in the export for the person to
  correct, or keys a file must have (`period_from`, `period_to`). A missing required value is a reminder, never a
  blocker, as "new, needs a date" is: the report counts the files that lack one ("12 files need `period_from`"), the
  export shows each row's missing keys, and `filo update` refuses a row that clears one. No prompting file by file: the
  CSV stays where the work is done. Directory rules could carry the same (`club-secretary/` gives `custodian:club`), one
  mechanism for both.
- **A rule learned from an update** (raised by the person, 2026-12-09). Rather than writing the pattern by hand, the
  person files one file through the CSV and Filo offers the rule it shows: `acme_statement-1234567-20261130` renamed
  to `2026-11-30 Acme Bank Statement for Nov 2026`, with `file_date` 2026-11-30, covers 2026-11,
  `issuer:Acme;type:Statement` and its directory, gives `acme_statement-1234567-YYYYMMDD` and a name, covers and
  directory built from the date. Next month's `acme_statement-1234567-20261231` then arrives pre-filled. Offered and
  confirmed, never made on its own (never guess). Working out which parts of the new name come from the date
  (`Nov 2026`, `2026-11`) is the hard part; it may raise this item to about C6–7.

#### 60. Expected files (V5, C3)
Raised by the person on 2026-12-09; builds on 17b. A file rule for something that arrives on a schedule (a monthly
bank statement) also says how often, and Filo reports when one has not arrived ("Acme statement for December 2026
not seen yet"), catching a statement lost to a spam filter or an account that stopped sending. Probably the
triggers' review pattern again (a period, due items counted in the report; `design/triggers.md`), as for 55. Shared
through the journal like the rule itself.

#### 18b. Project notes and packages, notes and tasks (V5, C9)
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

#### 21. Script mode (V4, C7)
For the cautious: instead of acting, Filo writes a script that does it, for the person to read and run (`filo dispose
--script -o FILE`; later empty directories, a revert (27a), a project package (18b)). A script is an `-o` file, so
it fits the hard rules. The checks at the moment of deleting have to travel with the script (each line re-checks the
hash with standard tools before `rm`); file names are untrusted, so quoting them safely is the hard part; and Filo
records what it planned, so the next scan records a file gone with its hash matching as deleted by the script.

#### 27a. `filo revert`: undo a rearrangement (V5, C7)
A person rearranges files and directories, then after hours or days prefers the old layout: Filo moves things back
to where they were at an earlier scan. Locations only; content recovery is the job of backups. The data is kept
already: paths are stored as intervals of scans, so the tree at any scan is known. Deferred on 2026-11-13 (it was the
earlier iteration 4: a zip of the files taken before a reorganisation covers it, and a revert only works if a scan
ran before the moves, which a timer gives). By the direction above, Filo would write a script of `mv` lines (21)
rather than move files itself. It can only undo moves Filo paired; conflicts (the old path taken, the file gone or
unreadable, another filesystem) are reported and skipped, never resolved.

#### 46. Which device made each change (V4, C3)
Raised on 2026-11-29 with per-journal trust (45). Show who made a decision, for example in `filo info`'s history
("retention set to bills by laptop"), and record it for local decisions too. Shared decisions already carry it:
every journal line is signed by the device that wrote it.

#### 61. Pruning old exports (V3, C2)
Raised by the person on 2026-12-09: with an export at every sitting, every export keeps its rows in `export_rows`
forever (only `filo roots remove` deletes them), estimated, not measured, at 1–1.5 MB per full export. Removing old
exports is safe: an old CSV whose export is gone is refused by `filo update`. To decide: which to keep (the last N,
those younger than an age, those not yet given back to `update`), and whether it is a command or done on its own.

#### 35. Forgetting deleted files (V6, C4)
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

#### 15. Where the space goes (V5, C3)
A report section, or `filo find --sort size`, showing the largest directories and files and how much of it is past
retention or in duplicates, so the person knows which directory to date first.

#### 54. Files that change (V4, C3)
Proposed by the person on 2026-12-06: which files change, and how often ("hot" files). Each scan already records a
`changed` event (indexed by file), so it is a query and a view: a report section ("changed most in the last 90
days"), a count in `filo info`, or `filo find --changed-since DATE`. Uses: a record that changes at all is
suspicious (an accidental save, a sync tool overwriting it, corruption; with 7a); a file that changes often is a
working file, better given a policy or a trigger than a date that keeps lapsing; backups (8). It counts scans that
saw a change, not edits, and its wording must say so. No schema change; each device's own observation, so not
shared.

#### 7a. `filo scan --verify` (V5, C3)
A scan re-hashes only files whose size, mtime, ctime or inode changed, so bytes that rot in place go unnoticed until
backups have pruned the good copy. `--verify` re-hashes everything and reports content that changed with nothing
else changing. The register's hash is the reference, so it finds rot that happened after Filo first hashed a file
(an edit not yet scanned shows by its mtime, so it is told apart), not corruption from before.

#### 7b. Checking sidecar hash files (V3, C3)
Sidecar files (`file.sha256`, `SHA256SUMS`) give a reference from outside, which finds corruption from before the
first hash. They can be checked against the register's SHA-256 at no extra read (MD5 or SHA-1 sidecars would need
another read); a mismatch (corruption, or a sidecar left from before an edit) is reported, never resolved. Perhaps a
separate `filo verify [DIR]`.

#### 7c. Vital files and `filo export checksums -o FILE` (V4, C4)
Making references easy for files that are vital: a "vital" flag on files and one standard `SHA256SUMS` file
(checkable with `sha256sum -c`) written where the person chooses. Writing a sidecar next to each file was considered
and is not proposed: it would be a new kind of write into the scanned trees, and each sidecar would arrive at the
next scan as a new file needing a retention.

#### 8. Backup awareness (V6, C8)
Principle 2 says backups make deletion recoverable; Filo cannot check it. Being in a directory Vorta backs up is a
weak signal (the backup may not have run, may have failed, or may predate the current content). The strong one is
"this content is in archive X from date Y": match Borg archive listings (path, size, mtime, perhaps a content hash;
Borg's listing options to be checked against its documentation) against the register, giving each file a "last seen
in a backup" date. It may only ever add warnings to `filo dispose` ("in no backup"), never make deleting easier.
Open: reading Borg directly or through Vorta's settings, the cost of listing a large archive, the repository
passphrase, and that Borg runs on another machine.

#### Later c. A UI in place of the CSV (V8, C10)
Including viewing and editing the register in place. Everything hangs off the stable file ID, so none of it needs the
register to change shape. Open: the technology; the current preference (2026-12-02) is a
TUI.

#### Later e. A watcher (V3, C8)
Seeing changes as they happen (`inotify`/`fanotify`) instead of on the next scan. Rejected (below, "A daemon")
rejects a daemon unless near-real-time change detection is needed; a scheduled scan does the job, and inotify needs
one watch per directory and drops events when its queue fills.

### Improvements to existing features

What extends or completes something Filo already does.

#### 5a. Progress line in the report (V6, C2)
A line in `filo report` showing how far dating has got: files with a `file_date`, files with a retention, and per
directory what is left. The report's "Where most need one" list already covers part of the last.

#### 5b. `filo export --needing-retention` (V6, C2)
Writes only the files the report counts as needing a retention, so each CSV is shorter and holds only work still to
do.

#### 16. Undoing an update batch (V5, C6)
Undo a retention CSV applied by mistake. Every batch is already recorded (`review_batches`, `reviews`), so most of
what it needs is there.

#### 27b. Confirming a possible move (V3, C3)
A scan reports "same name, different content" as a possible move and never pairs it. Confirming it would join the
two, so the file keeps its history; its content changed, so it still needs a new date.

#### 13. Removing empty directories (V5, C4)
Removing directories that hold no files and were already there (`filo dispose` already removes the directories its own
run empties, see `design/disposal.md`). Destructive, so through `filo dispose` and `internal/dispose`, for example
`filo dispose --empty-directories [DIR]`. Proposed: a fresh walk finds the directories with no files at any depth (the
register does not store directories); the list is shown and Filo asks (or `-y`); each is removed bottom-up with the
call that refuses a non-empty directory; never a root, a mount point, a directory that could not be read, or one
under the ignore rules. Open: whether a directory holding only `.DS_Store`, `Thumbs.db` or `desktop.ini` counts as
empty (today it does not); and that some programs need their empty directories (a maildir's `cur`, `new`, `tmp`;
`.git/refs/tags`; project skeletons), which argues for listing them and letting the person choose, as `filo dispose`
does.

#### 23. All of a scan's events (V3, C2)
A scan shows the first 10 events of each kind and `… N more`; the report shows only the latest events overall, so
the rest of a large scan's events (500 missing after a directory was moved outside the root) cannot be listed.
Perhaps `filo report --scan N`.

#### 24. A root's last whole scan (V3, C1)
`filo roots` and the report show the last scan, which may have been partial (one directory), so a root can look
recently checked when most of it was not. Showing the last whole-root scan as well needs one store query.

#### Later a. `filo find`, the query view (V6, C3)
Viewing the register: `filo find [DIR] [--name GLOB] [--larger SIZE] [--smaller SIZE] [--modified-before DATE]
[--modified-after DATE] [--status S] [--empty] [--sort size|modified|keep_until]`, cut at N rows in a terminal with
"… N more", all rows when piped. It filters on what the register holds: size, mtime, `file_date`, `keep_until`,
status, and first seen (`first_seen_scan`, the register's own date, which a copy or restore cannot reset). Not on
creation time (many filesystems do not record it, and a copy, restore or sync resets it) or access time (not stored;
`relatime` and `noatime` mounts make it unreliable, and Filo reads with `O_NOATIME` so as not to disturb it). Empty
files are shown through it (`--empty`); until then a count line in `filo report` would keep them visible. `filo
find` with `--name` is built (see `design/finding-files.md`); this adds the other filters. Also later (proposed 2026-11-21): `--include-missing` and `--include-deleted`, since `filo find` lists
only files present now.

### Bugs

What Filo does wrong today. None known.

### Documentation

Work on the documents alone, no code.

None planned.

### Development

How Filo is built, tested and shipped, rather than what it does.

#### 57. Package tests for the logic moved out of the CLI (V3, C2)
Found on 2026-12-06. Item 53 moved decisions out of `internal/cli` into internal packages, but some of their tests
stayed end to end in the CLI, so the packages' own tests leave them uncovered: `internal/report` 31.8% (`Build`,
`PolicyAttention`, `StatusLabel`, `EventParts`), `internal/info` 50.8% (`Index`, `Subdirs`, `EntryStatus`, `Parent`,
`Summary`, `SharedOf`), `internal/export` 56.5% (`Files`, `Duplicates`, `LastScan`, `FilesExport`, `LostColumn`).
A thick client or web server would call these directly, so their contract needs its own tests: table-driven unit
tests in each package, no change in behaviour.

#### 50. macOS support (V4, C5)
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
- **The `link` cell of an export** (`sheet.Link`) is checked only in Calc on Linux: to check in Numbers (and Excel
  for Mac), and whether a file that could run is still told apart there (the execute bit, as on Linux).
- **When done:** macOS back in `check.yml` and `release.yml`, the darwin builds back in `.goreleaser.yaml`, and the
  README's Install says macOS again. Only a CI run can check each fix; the dev container cannot run macOS.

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
  The `filo dispose` question (raised by the person, 2026-12-02, after answering *a* to see the list, which deleted
  the one file at once): offer *l* only when the list was cut (everything is on screen otherwise: `Delete all 3,
  select one by one, or none? [a/s/N]`); when offered, word it `list every file`, so "all" is not in two choices;
  and for one file, `Delete it, give it a new retention, or neither? [d/r/N]` instead of "Delete all 1" (*d* as in
  the one-by-one step's `d delete`; *r* asks for the retention at once, as that step does, which adds nothing else
  for one file). Every key is the first letter of its word. To discuss when picked up: the person's suggestion
  of the keys bracketed in the sentence instead of listed at the end (`[d]elete it, give it a new [r]etention, or
  [N]either?`), which shows the key even where it is not the phrase's first letter; the default stays the one
  capitalised (never `[D]elete`), and it would be one style for every question (`Delete [a]ll 25, [s]elect one by
  one, [l]ist every file, or [N]one?`, `[y/N]`, the duplicates questions, the one-by-one step's keys), so a
  change to `internal/view`'s prompt and to `design/terminal-output.md`, not to this question alone.
- **Hashing:** partial hashing of very large files (size plus first and last megabyte, full hash on demand), if first
  scans of large media are too slow; it would need a "partial" marker per hash and a full hash before any disposal.
- **"Last verified":** a file's last verified time, derived as the latest completed scan whose scope covers its
  path, if something needs it.
- **Help and errors:** rewriting the help's words (only their layout was redone), and reviewing the wording of the
  errors.
- **Exports:** `.ods` export and update (raised by the person, 2026-12-06): an `-o NAME.ods` gives text-typed
  columns (no dates rewritten by the spreadsheet), drop-down lists for `retention` and `trigger`, real hyperlinks,
  a frozen header with filtering on, and the display columns protected. Deferred because `update` would then read a
  second, richer untrusted format written by other programs (a zip of XML), while the CSV stays for scripts and
  text tools. `.ods` only (Calc's own format; the standard library's `archive/zip` and `encoding/xml` are enough);
  `.xlsx` would want a library such as excelize, which needs asking. To revisit if the `link` column and a
  spreadsheet's own filtering do not cover the friction.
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
  index (38), and snapshots off the machine to a sync or backup tool (9d, see
  `design/register-snapshots.md`); so Filo needs no extra place to write.
