# Showing and setting a file's details
`filo info`, `filo file set` and `filo file get` (roadmap item 37; named `show`, `set` and `get` until 2026-11-29, when
`info` became the one word for a file or a directory, and setting and getting one detail moved under `file`). The notes first say how each command was built where it
differs from, or adds to, the design agreed on 2026-11-20 that follows them. `filo help info` and `filo help file`
describe it for the person.

**`filo info`, as built** (`internal/cli/info.go`, `internal/info`, `store.ShowFile` and `ShowDir`; the output is in
`internal/cli/testdata/info.txt` and `info-dir.txt`). A directory gone from the disk is shown from
the files the register still holds under it. Under `-r`, a directory holding no file of its own but one below it
gets a block of its own ("no files"), as `ls -R` lists it; a rule set below the shown directory is a line under its
block ("rule * -> bills (7y)"). Sizes are in binary units (`184 KiB`), as everywhere. A path that cannot be shown is
an error line naming it and why (not in the register yet: run filo scan; outside every root; its root's settings
skip it); the other paths are still shown, and the exit status is 1, as for `get`. Read-only: no snapshot.

**`filo file set`, as built** (`store.SetFiles`, `internal/cli/fileset.go`; `internal/cli/testdata/file-set.txt`): a policy name that is not a policy yet creates it with no
value, without asking (the person's decision, 2026-11-21; the CSV asks first), and says so: "policy tax was created
with no value: its files need a retention until it has one", then `Next: filo retention set tax VALUE`; a dry run says
it would be. The usage line is `filo file set FILE... [flags]`, the flags listed under it. A directory or a path
not in the register is refused with the other files, all or nothing. Each change is a review of a batch of command
`set` on the file's current content, so `filo info` says "by filo file set". `filo info` ends with
`Next: filo file set FILE --retention R or --file-date DATE (filo help file for more)` (for a run of directories only,
`Next: filo info FILE for one file, filo file set FILE... to change files (filo help file for more)`).

**`filo file set --duplicates`, as built** (`SetValues.Duplicates`; `internal/cli/testdata/file-set-duplicates.txt`), in the same
transaction as the other flags. A decision is the content's as a
whole, read as the duplicate groups read it (hard links one copy; a copy is a record if any of its paths is), whichever
copies are named: it was `always`, or records if any copy is one, or counted. `always` replaces the content's sets of
records (asked, "was: a separate record"); `records` leaves the content exactly one set, the copies named (any other
set of it goes, so no set of one is left behind), and the content no longer always; `counted` undoes both, so it is
counted as a duplicate again. Refused, all
or nothing: a symlink, an empty file, a file never read or unreadable, and for `records` a lone copy or a file under
an excluded directory (not counted as a copy). The heading's fact is the decision ("always", "records", "counted as
duplicates"), with how many contents and copies. `filo info`'s Next line names `--duplicates always|records`.

**`filo file get`, as built** (`internal/cli/fileget.go`, `info.Fields` and `File.Value`; `view.Line`, `Pairs`, `Record`). The values are for scripts: as stored ("" for none), `status` by its register name (`kept`,
`needs_file_date` …, or `missing`, `deleted`), `duplicates` the content's decision, `size` in bytes, `modified` in RFC
3339 local time, `first_seen` a local date. Nothing is read from the disk. The layout follows what was asked (how
many files and fields), not what was found, so a script sees one format when a path fails. Piped, a value or name is
escaped as everywhere (a tab in a name shows as `\t`, a trailing space as `\x20`, so the tabs between fields are
always Filo's). `duplicates` is empty for a file with no content to decide on (a symlink, an empty file, one never
read), and records when any copy of the content is one; `modified` is empty when not known. **No `-0`** (decided
2026-11-21): `get`'s rows carry values as well as the path, so they are no list of names for `xargs -0`, and a raw
name would have been the one exception to escaping. Everything `get` prints is escaped; NUL-separated names belong
to `filo find -0` (see [Finding files](finding-files.md)), whose output is the list of files.

Agreed with the person on 2026-11-20. Everything Filo holds about a file, from the command line, and every decision
it shows can be changed by a command: quicker than an export, edit and update round for a few files (the CSV stays
the tool for many). Replaces "Later b, setting dates in place".
- **`filo info PATH...`**, not a bare `filo FILE`: a file named like a command (`scan`, `delete`) would be guessed
  at. Paths are looked up in the register, not on the disk: a missing file works, and a file deleted by Filo is
  found by its last path. This lookup (a typed path to a root and a register path) is shared later by 36 and 18a.
- **Observed and decided.** What Filo observed is shown and never edited, since a scan corrects it: paths now and
  before (moves), root, status, size, modified time, hash, first seen, the copies with the same content. What the
  person decided is all editable by command: `file_date`, the dates it covers (see [The dates a file covers](covers.md)), the retention (a date, a period, `forever` or a policy),
  the duplicate decisions (always, records), with 18a, tags, and its trigger (its cell, and whether the trigger waits
  or fired on which date; a file waiting for it alone has status and keep_until "waiting for NAME" and "after NAME"). Shown but not edited: `keep_until` (worked out),
  the review record (history), and "policy set by rule X" (changed through `filo rules`; setting a retention by
  hand replaces it, as the CSV does).
- **A directory** shows a summary: its root and whether it is reachable; files and size by status; retention by
  state (dated, needs a date, candidates, `forever`) and by policy; the rules that apply and any ties; whether it is
  excluded from duplicates and how many files have copies; later, tags. Only its own files unless `-r` or
  `--recursive` is given, with one line per subdirectory and its count. A directory's decisions are its rules and
  its exclusion, which have their commands already; `set` does not take a directory (a rule also covers files that
  arrive later; two ways of doing it would blur which one set a file's retention).
- **`filo file set FILE... [--file-date DATE | --no-file-date] [--covers WHEN | --no-covers] [--retention R |
  --no-retention] [--trigger CELL | --no-trigger] [--duplicates always|records|counted]`.** (`--covers` takes a
  day, a month, a year or a range; see [The dates a file covers](covers.md).) (`--trigger` takes a trigger cell, `NAME` or `PERIOD after
  NAME`; see [Triggers](triggers.md).) Several flags at once, in any order. A contradiction (`--file-date` with
  `--no-file-date`) or no flag at all is refused before anything is checked. All or nothing: if any file is
  refused, nothing is written and every refusal is listed. The combined CSV's retention rules apply unchanged: a
  period needs a `file_date` or a `covers` (stored, or given in the same command), so clearing the last of them on a
  file whose retention is a period is refused; a new `file_date` works a period out again; past dates are accepted and listed with the hint to check for
  a typo; clearing asks first (or `-y`); no date is read from the file name (the CSV only suggests one where the
  person sees it). Recorded as a review batch, like an update. `--duplicates` is about the content, not the one
  file, and the output says so: `always` covers every copy ("applies to 3 copies"), `records` needs two or more
  files with the same content, all named, and `counted` undoes either, as `filo duplicates include FILE` does. There
  are no separate `filo duplicates always` or `records` commands (one way to do each thing).
- **`filo file get FILE... --retention --file-date --keep-until ...`**: the read-only pair of `set`, for scripts and
  quick checks, with the same flag names plus read-only fields (`--keep-until`, `--hash`, `--size`). One flag on one
  file prints the bare value. The layout for several files and fields (file names are untrusted when piped) is
  settled with the mockups.
- **`filo info FILE`, the agreed output** (2026-11-20). Each file starts with a title line: the name,
  then a summary (status, size, directory); several files are shown in full one after another, each title with a
  bold `[n/total]` in front (as `filo dispose` numbers its files; no counter for one file), and the sections indented
  under it, so only titles start at the left edge. Order: File, Retention, Copies. One `Next:` line at the end.

  ```
  [1/3] 2022-01 Acme Energy.pdf   kept until 2029-01-31 . 8 B . <root>/bills
    File
      path        <root>/bills/2022-01 Acme Energy.pdf
      root        <root>
      size        8 B
      modified    <time>   unchanged since the last scan (<today>)
      sha256      766c1dc754128cd5c2dc5ae2c3e850bb78b97dfb1200e8f938ae6bf5be443f16
      first seen  <today> (scan #1)
    Retention
      status      kept
      retention   bills (7y)
      file_date   2022-01-31
      keep_until  2029-01-31   in 2 years 2 months
      reviewed    2026-11-20, by filo update, on this content
    Tags   none
    Copies   1 other file with the same content . counted as a duplicate
      <root>/backup/2022-01.pdf   no retention

  …
      moved from  <root>/inbox/water.pdf   <today> to <today>
  …
      status      [!] undated: no retention
  …
  [3/3] notes.txt   [!] missing since <today> (scan #3) . 5 B . <root>
  …
      status      [!] missing: run filo scan, if it was moved
  …
  Next: filo file set FILE --retention R, --file-date DATE or --duplicates always|records (filo help file for more)
  ```
  - **The disk check** is on the `modified` line: an `lstat` compared with the register's size, modified time and
    inode, reading no content ("unchanged since the last scan (DATE)", or "[!] changed on disk since the last scan:
    run filo scan"); a file not there says "[!] not on disk" on the `path` line. **`--verify`** re-hashes the file
    and says on the `sha256` line "content matches the register (read now)" or "[!] differs from the register"
    (the one-file form of 7a; show still records nothing). Sidecar hash files are 7b's, which adds a line here.
  - The full SHA-256, as `sha256sum` prints it. `keep_until` with the time left: years and months, days under a
    month, "today", and "[!] … ago" once past. `file_date` only when one is stored (no date read from the name).
  - **Earlier paths:** the latest, with the dates Filo saw the file there, then "… N more: --history"; `--history`
    lists every path newest first, each with its from and to dates.
  - A missing file and a file deleted by Filo are shown from the register, with their status in the title. A path
    the register does not know is an error: "not in the register yet: run filo scan", or "outside every root".
- **`filo info DIR`, the agreed output** (2026-11-20). The same shape: a title line with a summary,
  sections indented under it, one `Next:` line. No retention or copies counts: the contents are listed instead.

  ```
  $ filo info <root>/bills

  bills   directory . 1 directory . 2 files . 18 B . <root>
    Directory
      path   <root>/bills
      root   <root>   reachable . last scan <today>
      files  2 present
    Rules   none
    Directories   1
      2023/   1 file . 8 B   [!] 1 needs a decision
    Files   2
      2022-01 Acme Energy.pdf    8 B   kept until 2029-01-31 . has copies
      2025-03 Water.pdf         10 B   [!] undated

  Next: filo info FILE for one file, filo file set FILE... to change files (filo help file for more)
  ```
  - **Rules:** every rule that decides files here, in the order tried, with the directory it is set on (a parent's
    rules included).
  - **Directories** first, as `ls` lists them, with a trailing `/`: each with its whole subtree's file count and
    size, and how many need a decision.
  - **Files:** all of them (no cut at 10), sorted by name: the name, the size, then the status with its date
    ("kept until", "expired", "missing since"), then the duplicate state ("has copies", "a separate record",
    "copies on purpose"). Files deleted by Filo are counted on the Directory line, not listed.
  - **With `-r`:** the title says "and below" and the counts cover the whole subtree; the Directories and Files
    sections become a block per directory, as `ls -R` (the same directories-then-files order at each level), each
    under a header with the directory's path from the shown one, its file count and how many need a decision. The
    Rules section lists the shown directory's rules as without `-r`; a rule set on a directory below it is listed
    under that directory's block header (agreed 2026-11-20):

    ```
    $ filo info -r <root>

    home and below   directory . 3 directories . 5 files . 39 B . <work>
      Directory
        path   <root>
        root   <root>   reachable . last scan <today>
        files  4 present . 1 missing
      Rules   none
      home/   1 file . [!] 1 needs a decision
        notes.txt   5 B   [!] missing since <today>
      home/backup/   1 file . [!] 1 needs a decision
        2022-01.pdf   8 B   [!] undated . has copies
      home/bills/   2 files . [!] 1 needs a decision
        2022-01 Acme Energy.pdf    8 B   kept until 2029-01-31 . has copies
        2025-03 Water.pdf         10 B   [!] undated
      home/bills/2023/   1 file . [!] 1 needs a decision
        rule * -> bills (7y)
        2023-01 Gas.pdf   8 B   [!] needs a file_date
    ```
- **`filo file set`, the agreed output** (2026-11-20). It asks **only when it would replace a value
  already stored** (a different `file_date` or retention, a clear, or a content's existing duplicates decision),
  showing was and now for each field given, with `until` to show the effect on `keep_until`; giving a value to a
  file that has none is not asked. `-y` answers yes; no terminal and no `-y` changes nothing. All or nothing: no
  changes no file, not even those that had no value. `l` lists every file with its was and now values, as `filo
  update` does. `--dry-run` prints the same title and tables and ends "Dry run: nothing was changed.", without
  asking. Replacing a rule's policy is noted on the row ("set by rule *.pdf").

  ```
  $ filo file set <root>/receipts/coffee.pdf <root>/receipts/lunch.pdf <root>/receipts/taxi.pdf --file-date 2024-03-31 --retention 7y

  Set   file_date 2024-03-31 . retention 7y . 3 files . <root>

  [!] 1 file has values that would be replaced:
      file_date           retention          until
      was    now          was          now   was    now
      none   2024-03-31   bills (7y)   7y    none   2031-03-31
        receipts/lunch.pdf   (set by rule receipts/*lunch*)

    - 1 file gets them for the first time: coffee.pdf
    - 1 file has them already: taxi.pdf

  Replace the values of 1 file and set 2? [y/N/l]

  Done   file_date 2024-03-31 . retention 7y . 2 files changed . 1 unchanged
  ```

  Nothing replaced, so no question:

  ```
  $ filo file set <root>/receipts/taxi.pdf --file-date 2024-03-31 --retention 7y

  Done   file_date 2024-03-31 . retention 7y . 1 file changed . <root>
      file_date           retention    until
      was    now          was    now   was    now
      none   2024-03-31   none   7y    none   2031-03-31   receipts/taxi.pdf
  ```

  A refusal writes nothing and lists every refused file:

  ```
  $ filo file set <root>/receipts/coffee.pdf <root>/receipts/lunch.pdf <root>/receipts/taxi.pdf --retention 7y

  [refused] Nothing was changed: 2 of 3 files were refused
    [refused] <root>/receipts/coffee.pdf   retention 7y needs a file_date to count from: add --file-date DATE
    [refused] <root>/receipts/lunch.pdf   retention 7y needs a file_date to count from: add --file-date DATE

  Next: fix the files above, or leave them out, and run filo file set again
  ```

  A file left past its retention is listed after `Done` with the update's typo hint ("Check for a typo, such as 7d
  for 7y"), every one of them (the update, from a CSV, shows the first ten in a terminal; `filo file set` is a command
  naming its files, so it shows every file it affected), then "Nothing has been deleted. Next: filo dispose".
  Clearing (`--no-retention`) asks in the same shape, adding "they will need a retention again". `--duplicates`
  names the content and every copy it covers:

  ```
  $ filo file set <root>/projects/a/LICENSE --duplicates always

  Done   always . 1 content . applies to 3 copies . <root>
      projects/a/LICENSE   (named)
      projects/b/LICENSE
      projects/c/LICENSE
    - these copies no longer count as duplicates; filo file set FILE --duplicates counted undoes it
  ```
- **`filo file get`, the agreed output** (2026-11-20). Read-only, for scripts and quick checks. Fields are
  `set`'s plus the read-only ones (`--file-date`, `--covers`, `--retention`, `--trigger`, `--keep-until`, `--status`, `--duplicates`, `--size`,
  `--modified`, `--sha256`, `--root`, `--first-seen`), printed in the order given; no `--all` (that is `show`). A
  field with no value prints as empty, never "none" (a policy may be named `none`; a script tests for empty).
  - One file, one field: the bare value, terminal or piped (`filo file get tax.pdf --retention` prints `7y`).
  - One file, several fields: name and value lines (`retention    7y`); piped, a tab between them.
  - Several files: one row per file, values in the order given and the path last; in a terminal with a header
    and `~`, piped with no header, tab-separated, the path absolute, last. (A `-0` was planned here and dropped when
    built: see `filo file get`, as built, above.)

    ```
    $ filo file get ~/receipts/*.pdf --retention --keep-until
        retention    keep_until
        7y           2031-03-31   ~/receipts/coffee.pdf
        2030-02-28   2030-02-28   ~/receipts/lunch.pdf
        forever      forever      ~/receipts/taxi.pdf
    ```
  - A path the register does not know: the error line on stderr, the other files still printed, exit status 1.
