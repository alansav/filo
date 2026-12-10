# Lifespan
The combined CSV (`filo export [DIR] -o FILE`, see [Tags](tags.md), "The combined CSV") is where retentions are set in
bulk: its `file_date`, `retention` and `keep_until` columns are described here and in [Retention CSV
columns](retention-csv-columns.md), its `tags` column under [Tags](tags.md). `filo export` and `filo update` write only
the register and the CSV file the user names; they never touch the files, except for the renames and moves an edited
`name` or `directory` cell asks for (see [Tags](tags.md)).

- **Forever** (decided 2026-11-12): the retention (and so `keep_until`) may be the word `forever` instead of a date, for files kept
  indefinitely. It is stored as that word, never as a far-off date such as 9999-12-31 (which would look like a
  chosen date in the CSV, sort among real dates, and need special-casing everywhere), and checked explicitly, not by
  comparing it with dates. A `forever` file is never a deletion candidate, however old it is or however often it
  changes; `filo report` counts them so the pile stays visible, and typing a date over it later is how it ends. One
  word only, in any case (`Forever`): no aliases such as `indefinitely` or `never`.
- **One date per file: `keep_until`**, worked out from the file's retention (see [Retention CSV
  columns](retention-csv-columns.md)) and its trigger, the earlier of the two once the trigger has fired (see
  [Triggers](triggers.md)); a retention period counts from the later of `file_date` and the end of the dates the
  file covers (see [The dates a file covers](covers.md)). Keep the file until then. On that date it becomes a deletion candidate, never
  deleted automatically: `filo dispose` lists the candidates, and deleting each is the person's call (see
  [Disposal](disposal.md)). Filo tracks lifespan only. Hard legal retention is a later retention or `forever`; there are
  no holds.
- **Status of a present file** (regular files and symlinks), the first that applies:
  1. *unreadable*: flagged unreadable and its date not set since the scan that flagged it; or flagged and past its
     date (its content cannot be checked);
  2. *possible move*: the new side of a possible move recorded after its date was last set. The event names the old
     file; the new one is the file whose path opened at the event's path in that scan;
  3. *needs a file_date* (schema 9, see [Named retention policies](named-retention-policies.md)): its policy is a period
     and it has no `file_date` (and no `covers`);
  4. *no end* (schema 28, named *in force* until item 55, see [The dates a file covers](covers.md)): no
     `keep_until`, since its retention is a period and its `covers` has no end (a fired trigger gives it a date);
  5. *waiting* (schema 27, see [Triggers](triggers.md)): its trigger has not fired and its retention is blank or
     `forever`;
  6. *undated*: no `keep_until` (a policy with no value included);
  7. *forever*: `keep_until` is `forever`;
  8. *kept*: `keep_until` after today (local date);
  9. *changed*: past its date, but a regular file whose hash is not the one the date was set on (or the date was set
     without a hash, or it has none now). A change before the date does not matter; at the date it needs a new one;
  10. *expired*: past its date and unchanged: a deletion candidate.
  *Unreadable*, *possible move*, *needs a file_date*, *undated* and *changed* need a decision; `filo report` counts
  them and shows the directories holding most of them.
- **"Since" is measured in scans**, not clock times. Each export records the latest finished scan
  (`exports.after_scan`); a date set from it is stamped with that scan (`files.reviewed_after_scan`), the content it
  was exported with (`reviewed_hash`) and when (`reviewed_utc`). A file flagged unreadable, or recorded as a possible
  move, in a scan after the export keeps that status after the update.
- **The CSV has one purpose**: take the files into a spreadsheet, filter, sort, edit the retention, update back. So it
  holds **every present file** under DIR (or every root), with its current date, not a queue: dated files are
  reviewed too, and filtering on a blank `retention` gives the undated ones. Missing and moved files are not in it;
  they are in `filo report`. On a large system, export one directory at a time so a spreadsheet can open it.
- **A scan first**: every export scans before it reads the
  register, so the CSV holds the files as they are now, not as of the last scan, and a file saved since is in it.
  `--no-scan` skips it (nothing changed, or the scan is slow); `--workers N` is passed to the scan, as for `filo scan`,
  and refused with `--no-scan` (so is `roots add --no-scan --workers N`, since 2026-11-16). What it scans:

  | Export | Scans first |
  |---|---|
  | `export DIR` | DIR only (a scan of part of a root is safe, see [Scan](scan.md)) |
  | `export`, no DIR | every root |
  | `duplicates export [DIR]` | every root: a group's copies can be anywhere |

  It is the ordinary scan, with its block on stdout before the export's (see [Terminal output](terminal-output.md), Scan
  and roots), so the export's `after_scan` is that scan. An export therefore writes the register: it takes the lock and
  leaves a snapshot. A root that fails to scan is reported in its place, as `filo scan` does, and the export stops
  without writing the CSV, so a wrong or missing disk never produces a CSV that looks complete; `--no-scan` exports from
  the register as it is. Ctrl-C during the scan writes nothing, neither scan nor CSV. A directory that cannot be read
  leaves its files as they were (see [Scan](scan.md)) and the export goes on. With `--no-scan` the export block says so
  with a `·` line naming when the last scan of the place finished.
  - **No "is a scan needed?" check** (considered 2026-11-16, rejected): the incremental scan is that check. Its cost
    is hashing, and it hashes only files whose size, mtime, ctime or inode changed; with nothing changed it walks and
    lstats, and hashes nothing. Every cheaper test misses something: a directory's mtime changes when a file in it is
    added, removed or renamed, but not when a file is edited in place; "scanned a few minutes ago" is a guess that
    leaves out a file saved since, unnoticed; watching the disk needs a process running all the time.
- **Columns**, in order: `conflict` (what devices sharing the file disagree on: `date`, `covers`, `retention`,
  `trigger`, `tags`; blank for nothing; never read back: see [Sharing decisions between devices](sharing.md)), `link`
  (opens the file; display only, see [Retention CSV columns](retention-csv-columns.md)), `file_date`, `name`,
  `retention`, `tags` (see [Tags](tags.md)), `covers` (see [The dates a file covers](covers.md)), `trigger` (see
  [Triggers](triggers.md)), `directory` (absolute), `modified` (local time; a cue to when the file was last worked
  on), `size` (bytes), `keep_until` (see [Retention CSV columns](retention-csv-columns.md)), `export` (export ID, see
  "An export ID names its device" below), `id` (file row ID). The name is a column of
  its own because file names often carry dates. **The order is for filling the rows in** (decided with the person,
  2026-12-07): a conflict first, rare and the thing to fix on its row (words, not a mark: `!` already means a
  suggested `file_date`); the link, to open the file; then the cells typed on almost every row in the order they are
  decided, `file_date` (next to the name it is often read from), `retention` (counted from it) and `tags`; then the
  ones typed now and then, `covers`, `trigger` and `directory` (changed only to move the file, and long); then what
  is only read, `modified`, `size` and `keep_until` (the end the retention gives, and when the file is next looked
  at); and last the two cells nobody touches, `export` and `id`. Left out on
  purpose: a reason (one purpose only), an action (a delete column in a spreadsheet is unsafe: a one-column sort or a
  fill-down puts it on the wrong rows), and creation or first-seen dates (not reliable: many filesystems do not record a
  birth time, and a copy, restore or sync resets it). `filo update` finds columns by header name and reads `id`,
  `export`, `file_date`, `covers`, `retention`, `trigger` and `tags` (and checks `keep_until` was left alone, and whether `name` or
  `directory` changed), so a spreadsheet may reorder columns or add its own. Rows are keyed on (export, id). Each
  export's rows, hashes and dates are stored in the register (`export_rows`).
- **An export ID names its device** (decided with the person, 2026-11-28): the `export` cell is
  `<device-id>.<export-number>`, such as `k2xq…7m.18`, the device's ID (see [Sharing decisions between
  devices](sharing.md)) then the register's own export number; the same in every CSV Filo exports (combined and
  duplicates). Export numbers are local to one register, so a CSV exported on the laptop and updated on the desktop
  would otherwise be read against the desktop's export #18, and only the hash check stood in its way, row by row. No
  schema change: `exports.id` stays the local number, and the device part is checked against `meta`'s `device_id`. A
  restored register is the same device, so its CSVs still apply. The terminal keeps the short number (`Export #18`): it
  only ever shows this device's exports. The cell starts with a letter or a digit of the ID, never a formula character,
  and is written as it is.
  - **A CSV from another device is refused as a whole**, before a row is read (`--dry-run` the same), exit 1,
    nothing recorded, by `filo update` and `filo duplicates apply FILE.csv` alike: never guess, and a CSV that is partly
    another export is not one export. Every row whose `export` cell has the form `<device-id>.<n>` counts:
    - one device, another one: `filo: notes.csv was exported on desktop (k2xq…7m), not on this device: update it
      there` (`delete it there` for a duplicates CSV), the name from `devices` when this register met the device in
      a synced directory's journal (escaped like every text; it comes from another device), always followed by its
      ID, so two devices of one name, or a name another device's journal made up, never mislead (the person's
      decision, 2026-11-28, from the review); `was exported on another device (k2xq…7m), not on this device` for one
      it never met;
    - more than one device: `filo: notes.csv mixes rows exported on different devices; export again`;
    - no row in that form (a CSV exported before export IDs named their device, or one whose `export` column was
      overwritten): `filo: notes.csv is not an export of this device; export again`. No transition: only the person
      has used Filo, and exporting again costs seconds (the person's decision, 2026-11-28).
  - A row whose cell is not in that form, in a CSV whose other rows are, is refused on its own line (`export "18"
    is not an export ID`), as a cell that does not parse.
- **Encoding.** UTF-8 with a byte order mark (so spreadsheets detect UTF-8), standard quoting. File names are written
  as they are, emoji and all; bytes that are not valid UTF-8 are shown as U+FFFD, which is harmless because the update
  never reads the name. A display cell that starts with `= + - @`, tab or CR gets a leading `'` so a spreadsheet does
  not run it as a formula. The update accepts a byte order mark, CRLF, `;` or tab separators, and empty rows.
- **Limits on a CSV read back** (security review, issue #18), for the combined and duplicates CSVs alike, all in
  package `sheet`: at most 256 MB (no more than that is ever read), 1,048,576 rows (header and empty rows included)
  and 16,384 fields in a row, the most a spreadsheet keeps, and 1 MB in one row. A CSV over any of them is refused
  whole, before a row is read, saying which limit and on which line; the limits follow the quotes, so a separator or
  line end inside a quoted cell does not count. `filo update` and `filo duplicates apply FILE.csv` read the file once (issue
  #16): a file whose size is over the limit is refused before it is read.
- **Dates**: `YYYY-MM-DD` only, and a real date (`2027-02-29` is refused). Anything else, such as `06/07/2027`, is
  refused, never guessed; the message suggests formatting the column as text, since spreadsheets may rewrite dates in
  the locale's format. Past dates are accepted (see [Retention CSV columns](retention-csv-columns.md)). Periods counted
  from today (`+1y`) were dropped from the CSV on 2026-11-12: the same cell meant different dates on different days. A
  period counted from the row's `file_date` (`7y`) replaced them. Dates only: a time (`2026-12-31 15:00`) is refused,
  not cut off.
- **`-o FILE` is required**: the CSV is never written to the terminal. FILE is created with mode 0600.
- **Never inside a git repository or a synced directory, unless asked for** (decided with the person,
  2026-11-28): the CSV lists file names, paths, retentions and tags. One in a git working tree can be committed and
  pushed by mistake (a `git add .`); one in a synced directory is copied to every device the sync service shares it
  with, and to its cloud. An export refuses `-o FILE` when FILE's directory, or any directory above it, holds `.git`
  (a directory, or a file, as a worktree or a submodule has), or a synced directory's mark (`.filo/mark`, joined here
  or not; or it is inside a synced directory this device has joined, its mark lost meanwhile), before the scan and before the replace question below, so a refusal costs nothing:
  `filo: /home/u/code/proj/files.csv is inside a git repository (/home/u/code/proj): a CSV there could be committed
  by mistake; write it outside, or pass --in-git` (for a synced directory: `... is inside a synced directory
  (/home/u/Sync): a CSV there is copied to every device that shares it; write it outside, or pass --in-synced`). Nothing is
  written or recorded, exit 1. `--in-git` and `--in-synced` each allow their own place, one at a time, so writing
  there is a deliberate step, as moving the CSV there afterwards is. The directory is resolved first (symlinks
  followed), so a symlink into either is no way round it; a part of the path that cannot be resolved, or a `.git` or
  mark that cannot be looked at, refuses too (fail safe). Filo reads no `git` and no `.gitignore`: an ignored path is
  refused all the same. Accepted: a home directory that is itself a repository (`~/.git`) refuses every export
  under `~` without `--in-git`; and a directory a sync service shares that nobody marked for Filo is not known as a
  synced directory (Filo reads nothing of a sync service's own). Tag index pages are not covered: they belong in the person's directories, and are
  Filo's own files.
- **An existing FILE is replaced only after asking**. Refusing would make people delete the old CSV or invent
  `files2.csv`. Filo asks `Replace files.csv? [y/N]`; with no terminal it refuses. `-y` does not answer it: a
  timer or script never replaces a file silently. Only a regular file is replaced, never a directory, symlink or device.
  The new CSV is written to a temporary file next to it (mode 0600) and renamed over it, so a crash never leaves half a
  CSV. The question is asked first, before the scan, so a no costs nothing (`Nothing exported.`); if the file is no
  longer the one asked about when the CSV is ready (replaced, edited, or no longer a regular file), the export stops and
  the file is left as it is. Two exports of the same register cannot race for one file: each holds the register's lock
  from start to end. What is left is two exports of different registers (`--db`) writing one file, or another program
  writing it in the instant between Filo's last check and the rename; then that write is lost, or, if it lands just
  before the last check, the export is recorded with no CSV (an export number is skipped). The same for every `-o` file
  Filo writes. Checking whether a spreadsheet has the file open (LibreOffice's `.~lock.NAME#`) was considered and left
  out (2026-11-16): an edge case, and a stale marker would block exports.
  - **No "rows not yet applied" in the question** (considered 2026-11-16, dropped the same day): whether to replace
    is the person's call, and a clean slate is a fair reason. Warning about unapplied rows steers people to a second
    file and then to merging two CSVs by hand, which causes the problems the warning meant to prevent; and `filo
    update` already refuses a row edited after a later export of its file. For a duplicates CSV it could not even be
    counted: nothing records which rows `filo duplicates apply` carried out.
- **What the update does with each row**:
  - `file_date` and `retention` as exported: nothing, whatever happened since. Without a `file_date` column, the
    `file_date` exported is kept;
  - the values already stored: nothing;
  - a new `file_date` or `retention`: replaces the stored ones and works `keep_until` out again. Editing the same CSV
    again and updating again replaces them again;
  - a blank `retention` where one is stored: clears it, so the file is undated again. Clearing a retention does not
    clear `file_date`; blanking the `file_date` cell as well is a separate change and clears it too. Before
    clearing, the update lists those files and asks, in the update's one question (see [Tags](tags.md), "The combined
    CSV"): no, or no terminal and no `-y`, records nothing. `--dry-run` lists them without asking.
- **The update refuses a row**, with one line naming the CSV line and the file, and still applies the others, when:
  a value does not parse, or is typed past the last column; the export is not in the register, or the file is not in
  that export (a row added in the spreadsheet); the file is no longer present; the file's hash differs from the
  export's (changed since the export); its date was changed from a later export since (an old CSV never overwrites a
  newer decision); a retention period has no `file_date`; `keep_until` was changed; the same (export, id) appears
  more than once (every copy is refused). A deleted row changes nothing. The applied rows go in one transaction;
  `--dry-run` checks everything and writes nothing. The exit code is 1 if any row was refused.
- **The update refuses a CSV as a whole** when it is not a combined CSV, before a row is applied, or was exported
  on another device (see "An export ID names its device" above): a duplicates CSV points to `filo duplicates apply
  FILE`, a combined CSV that lost a column is named so (see [Tags](tags.md), "The combined CSV"), and anything else is
  not a filo CSV. The retention and tags exports were removed on 2026-11-27 (roadmap 40); their CSVs get no pointer of
  their own, since only the person had used them: one without a `tags` or `retention` column is not a filo CSV, and a
  row of one under both headers is from another kind of export.
- **Bulk dates**: set in the spreadsheet (filter on `directory`, fill down). There is no command for them.
- The hash at export is stored; it is **re-checked at action time** (`filo dispose`) against `files.reviewed_hash`.
