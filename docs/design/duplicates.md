# Duplicates
The report finds duplicate groups. The duplicates CSV lets the
person act on them: export the groups, decide per copy in a spreadsheet, then run `filo duplicates apply` on the CSV, which
checks every group against the disk, lists what it will and will not do, asks, and does it. It brushes against the
rule that a delete column in a spreadsheet is unsafe (a sort or a fill-down puts it on the wrong rows), hence the group
rules, the listing before the question and the check at the moment of deleting below.

- **The principle** (2026-11-16). The duplicates process decides which copy to keep, never whether the content goes.
  A duplicates decision never removes a content or shortens its life; only a retention does.
- **No stored decisions to delete** (2026-11-16). There is no `filo update` for duplicates. The CSV is the person's
  saved work: they keep editing it and run `filo duplicates apply FILE.csv` when ready. Nothing waits in the register between
  deciding and deleting, so a second export never disagrees with a first, and an old CSV is safe to run: a group is
  acted on only if its files are still exactly as exported. The only duplicates state stored is what is meant to
  exist: excluded directories, contents *always*, and sets of *records* (below). Setting a retention stays a separate
  step (`filo update` on a combined CSV), since it never deletes: deletes happen later.
- **A group** is a content (hash) held by two or more *copies*: present regular files, size above zero, not deleted,
  not under an excluded directory, the content not *always*, and not all members of one set of records. Hard links
  (same inode in the same root; a root never leaves its filesystem) are one copy: two paths to one file are not a
  duplicate, and deleting one frees nothing. So a group needs two distinct copies, and the report's reclaimable space
  counts copies, not paths. A copy with more than one link can be kept but not deleted.
- **Why identical files exist, and the four kinds of keep** (2026-11-16):

  | reason | example | the decision is about | a new copy found later |
  |---|---|---|---|
  | a copy made by accident | a download saved twice | which copy to keep (`keep` one, `delete` the rest) | a new duplicate to decide |
  | copies that are each a record | insurance terms received in 2020 and again in 2021, each with its own retention | these copies (`keep` on two or more): *records* | a new duplicate to decide |
  | a content that belongs everywhere | `LICENSE`, `__init__.py`, a template in each project | the content (`always`) | not a duplicate |
  | a deliberate copy of a directory | a backup, an old laptop's files | a directory (`filo duplicates exclude`) | not a duplicate |

- **Excluded directories.** `filo duplicates` lists everything not counted as duplicates; `filo duplicates exclude DIR`
  makes files under DIR (its whole subtree) never count as duplicates, of each other or of files elsewhere;
  `filo duplicates include DIR` removes the exclusion. Directories are included by default, so `include` only removes
  an entry: if DIR is not excluded itself but a parent is, it says so ("~/Backup/Documents is not excluded itself;
  ~/Backup is"). `exclude` replaces the exclusions under DIR and says which ("excluded ~/Backup (replaces
  ~/Backup/Documents)"). DIR must be inside a root; exclusions are stored in the register. Retention is unaffected. A
  file with two copies in `~/Documents` and one in an excluded `~/Backup` is still a group, of the two. Filo does not
  try to spot such directories (any threshold would miss odd cases); `filo duplicates export` counts what is not
  counted, and while there is no excluded directory ends with "directories that are copies on purpose (backups) can be
  left out entirely: filo duplicates exclude DIR" (see Output, below). Expected to be used rarely, mainly for backups.
- **`filo duplicates export [DIR] -o FILE [--no-scan] [--workers N]`** writes every group with at least one copy under DIR, and all of that
  group's copies, also those outside DIR (the copy to keep may live elsewhere), so exports of different directories
  can overlap. One row per copy, groups numbered in order of their first path. Same CSV rules as the combined CSV
  (byte order mark, formula guard, `-o` required, mode 0600, an existing file replaced only after asking). Columns: `group, copies, action, link,
  directory, name, keep_until, modified, size, export, id`. `copies` is the group's size, so a
  filtered view shows when copies are hidden. Every column but `action` is display only; `link` opens
  the copy (see [Retention CSV columns](retention-csv-columns.md)). **The order is for choosing a copy** (decided
  with the person, 2026-12-07): the group first, since a group is decided as one; `action`, the one cell typed,
  before the long paths; then what tells copies apart, `directory` before `name` (copies often share a name, and
  where a copy lives is what is chosen between); `keep_until`, which shows which copy lasts longest, so a group the
  retention rule (below) would refuse is seen before it is run, and a copy with none is the natural one to delete;
  then `modified`, and `size`, the same on every row of a group (worth sorting by, to do the big groups first);
  `export` and `id` last, as in the combined CSV. Left out: `file_date`, `retention` and `trigger`, which
  `keep_until` sums up (it is worked out from them, `forever` or `after NAME` included), and `tags`, which this CSV
  cannot change, so a copy's tags go to the copy kept instead (see "Tags of a deleted copy" below). The name stays a
  column of its own, never the link's label: a name is untrusted text, and the link cell is a formula Filo writes
  whole; a spreadsheet that shows the formula as text would hide the name; and a long name may pass what a
  spreadsheet takes in a formula. `export_rows` records each
  row's hash, group and path. **A scan first**, of every root, not only DIR, since a group's copies can be anywhere;
  `--no-scan` skips it (see [Lifespan](lifespan.md), "A scan first"). The `action` cell is blank, except `keep` on a
  copy that is one of a set of records (a new copy of records is exported with them: `delete` it, or `keep` it to join
  the set).
- **Why the export reads the register, not the disk alone** (considered 2026-11-16: an export that only walks DIR
  and hashes it, with no root or scan, so the CSV is never stale and no setup is needed; rejected, and the scan first
  above fixes staleness instead):
  - The check in `filo duplicates apply FILE.csv` compares each copy with what the export recorded (`export_rows`' hash, and
    the register's inode, size and modification time). That is how it knows a file is still exactly the content
    decided on without reading every file again. An export with no register would have to keep that state
    somewhere else: a second register.
  - Files are deleted only inside a root (`internal/dispose` checks it). A no-root export would break that rule or
    need a second, weaker safety model.
  - Excluded directories, contents always, sets of records and the retention rule across copies all come from the
    register. A plain walk of a directory would bring back groups the person has already decided.
  - Scans only hash new or changed files. An export that walks the disk alone would hash every file every time,
    which is slow on a home directory.
- **The `action` cell**: `delete` (`d`), `keep` (`k`) or `always` (`a`): the full word or its single letter, any case,
  spaces around it ignored. Anything else (`del`, `delete this`) refuses the group. Blank is no decision.
- **Group rules.** Each group is decided on its own; a group whose rows are all blank is not decided and is skipped,
  so a CSV can be worked through and run several times.

  | rows of a group | result |
  |---|---|
  | all blank | not decided: skipped |
  | some blank, some filled | refused: every copy needs a value |
  | one `keep`, the rest `delete` | the `delete` copies are deleted |
  | two or more `keep`, the rest `delete` or none | the `delete` copies are deleted; the kept copies are stored as a set of records |
  | every row `always` | the content is stored as always; nothing is deleted |
  | `always` with anything else | refused: `always` is about the content, so it goes on every row |
  | every row `delete` | refused: "no copy would be left; to remove this content entirely, give it a past retention" |

  To remove every copy of a content: `keep` one and `delete` the rest, run `filo duplicates apply`, then remove the last one by
  hand or with a retention. There is no `DELETE` word for every row: it adds risk, and a fill-down of it is as easy as
  of `delete`.
- **Retention across copies** (2026-11-14, kept on 2026-11-16): a copy can be deleted only if a kept copy lasts at
  least as long: the same or a later `keep_until`, or `forever` (a copy with no retention lasts no time, so it may go
  whatever is kept). A retention belongs to a copy (counted from its own `file_date`), so a content must exist until
  the latest `keep_until` of its copies. Insurance terms from 2020 and 2021, each `7y`: keeping 2020 and deleting
  2021 is refused ("keep the 2021 copy instead, or keep both"); keeping 2021 and deleting 2020 is allowed and shortens
  nothing, so such copies stay duplicates (hiding them would hide a safe saving). Filo never changes a retention to
  make a group pass. (Considered on 2026-11-16: allowing it with a warning; rejected, since it would let a decision
  cut a retention short.) It also means a kept copy that reaches its own date needs no rule: it outlasts every copy
  deleted, so by then every copy's retention has passed. A copy with a waiting trigger is compared as
  [Triggers](triggers.md), "Duplicates", says: its end is not known, so it counts as late as it can be when it is
  deleted, and as early as its retention when it is kept, unless both copies wait for the same trigger. A copy with
  *no end* (its cover has none) is compared the same way, as [The dates a file covers](covers.md), "Duplicates", says.
- **`filo duplicates apply FILE.csv [-y] [--dry-run]`** (`--dry-run`: the checks and the overview, then nothing deleted or recorded), in order:
  1. Read the CSV: a CSV from the first design (a `delete` column) is refused ("this CSV is from an older export;
     export again"); a combined CSV is refused; one exported on another device is refused (see [Lifespan](lifespan.md),
     "An export ID names its device"); each group's values and structure are checked. A row not in its
     export, or whose `group` is not the export's group for that file (its `group` edited, pasted from another
     export, added or duplicated), refuses both groups it touches; the other groups are still processed, and the
     output advises a new export. Sorting is fine: groups are found by each row's `group` cell, not by row order. A file in groups of two exports (overlapping
     exports, B3) with different actions refuses each of those groups ("give it one action"; agreed 2026-11-16), so
     the outcome never depends on which group runs first; the same action, or a blank group, is fine.
  2. Check every decided group against the disk, not the last scan. A file whose directory can be read and that is not
     in it is gone: its row is reported and ignored, and the rest of the group is decided as usual (also when the row
     was deleted from the CSV). A row deleted from the CSV whose file is still there: the group is skipped.
     A file filo cannot check (drive not mounted, directory unreadable) is never "gone": its group is skipped
     ("can't check …: is the drive mounted?"). Each copy must still be at its path and the content the export recorded
     (strict: a group any of whose files changed or moved since the export is skipped whole, even if its copies still
     match each other, so a file is deleted only if it is still exactly the content decided on). Then the retention
     rule. This check reads no content (built 2026-11-16): each copy is looked at (`lstat`) and compared with the
     register (the export's hash still the register's, the same inode, size and modification time, no other current
     path), and a copy to keep is opened to see it can be read; the content is re-hashed once, at the moment of
     deleting. A copy moved without a scan since is not at its path, so it reads as gone, as above; one whose move
     a scan saw skips its group ("moved since the export"). A copy to delete with another hard link skips its group.
  3. List, under the Terminal output rules: "Will delete" (per group, `keep` and `delete` lines, symlinks that would
     break, and under a kept copy the tags it will take from the copies deleted, below), "Will record" (contents always, sets of records), "Won't touch" (each refused or skipped group with its
     line and reason; groups not decided as a count), and ask once: `Delete 9 copies and record 2 decisions: yes,
     select group by group, or no? [y/s/N]`, or, when the list was cut, `…, list every group, or no? [y/s/l/N]` (the
     keys underlined, and `l` only for a cut list, as for `filo dispose`; item 62). `s` goes group by group (`d do it · s skip · q
     quit`); `-y` does all of it without asking; without a terminal nothing is done and one line says so.
  4. Carry it out a group at a time, each with the check at the moment of deleting (below); records and always are
     stored as their group is reached.
  5. The result: the "Done" summary, then anything skipped at the last moment, with its reason.

  Files gone by then: all of a group's copies gone, or the copies to delete gone and the kept one there, is reported
  (removed outside filo). One copy to delete gone and the kept one there: the others are deleted. The kept copy gone:
  the group is skipped, since no copy would be left. A group already carried out by an earlier run is reported as
  gone and skipped. An interrupted run keeps what it did.
- **Never the last copy: the check at the moment of deleting.** The register is not trusted for this; the disk is.
  Before a group's first deletion, Filo looks for a kept copy: a copy marked `keep` that is at its path as the same
  file, readable, and re-hashed to the same content, tried in order of the longest retention. A copy that is, on
  disk, the same file as a copy to delete never counts (same device and inode, looked at live: a directory bind-mounted
  into a second root shows the same file as two copies, and the register keeps no device numbers; found in the code
  review of 2026-11-14). The export merges such paths into one copy, and the device and inode are compared again at
  the last look before each unlink. If none passes, nothing in the group is deleted and the list says why for each
  copy tried. The retention rule is then checked against that copy; if it fails, the group is skipped. Each copy to
  delete then goes through the usual check (path, inode, re-hash against the content exported), and right before its
  unlink the kept copy is looked at again (same inode, size and modification time). A copy deleted earlier in the run
  never counts as kept. No scan is needed beforehand: a stale register means skips with "run filo scan", never a wrong
  deletion. The `deleted` event says which copy was kept, and a symlink in the register that points at a copy deleted
  is named in the list, since it would break.
- **Tags of a deleted copy** (decided with the person, 2026-12-07). The duplicates CSV shows no tags and cannot
  change them, so a copy chosen for deletion could otherwise take tags put on it with it, while the copy kept never
  had them. So each copy `filo duplicates apply` deletes gives its tags to every copy kept in its group (one, or each
  of a set of records, since any of them may be the one looked for later): the union, as a new copy takes its
  copies' tags (see [Tags](tags.md), "A copy keeps the tags"), each tag a kept copy does not have yet added to it.
  - **Shown before it is asked:** in "Will delete", under each kept copy, `-> takes the tags urgent; type:bill from
    the copies deleted` (only the tags it does not have; the line left out when there are none), the same with
    `--dry-run`; and in the result, how many kept copies took tags.
  - **Only from a copy deleted**, at the moment it is: the tags are added in the same register transaction that
    records the deletion, so a copy skipped at the last moment gives nothing, and a kept copy only ever gains tags.
    Each tag added is a file decision like one from `filo tag`: an event on the kept copy (`took tags`, with the tags
    and the copy they came from) and, in a synced directory, a journal line (see [Sharing decisions between
    devices](sharing.md)).
  - **Never refused for a tag:** two values of a once-per-file key, or a value that does not fit a list key, are
    added all the same and reported by `filo tags` as values that do not fit, for the person to resolve, as for a new
    copy (see [Tags](tags.md), "Tag key definitions"). The person's call: a key's definition is checked when a tag is
    typed, and a merge or another process may break it, to be reported, not blocked.
- **`filo duplicates`: what is not counted, and undoing it.** It lists the excluded directories, the contents always
  (with their copies and a few paths) and the sets of records. `filo duplicates include PATH` undoes whichever applies
  ("count this as a duplicate again"): an excluded directory loses its exclusion; a copy of an always content makes
  the content a duplicate again ("LICENSE is a duplicate again (5 copies)"); a copy that is one of a set of records
  removes the whole set ("terms.pdf: the 2 records are duplicates again"); anything else says PATH is none of them.
  Records are stored per copy and its content, so a record that is edited leaves its set by itself.
- **Output** (under the Terminal output rules; the examples are from `internal/cli/testdata/duplicates.txt` and
  `export.txt`, plain form).
  - `filo duplicates` lists the whole register (no DIR): excluded directories with the files and size under each
    (so one far wider than meant shows), contents always as duplicate groups (`DupGroup`) with at most 3 paths and
    `… N more copies` (they are often everywhere), and sets of records with every copy and its keep-until date (a
    set is about those exact files). Nothing stored: `Not counted as duplicates   none` and a next step to
    `exclude`.
  - `filo duplicates exclude DIR`: `Excluded` with what it means, "still scanned, retentions unchanged" (unlike
    `roots ignore`), the exclusions under DIR it replaces, and the change in duplicate groups (`41 duplicate
    groups fewer: 256 left`, a sanity check worth computing the groups twice); `Next:` the `include` that undoes it.
    No question first: nothing is deleted and it is undone in one command. DIR may be a whole root; outside every
    root it is refused. Already covered (DIR or a parent excluded): `Already excluded`, nothing written.
  - `filo duplicates include PATH`: a directory is about exclusions, a file about always or records; a file that is
    both (a record under an excluded directory) has its own kind undone and a line saying the directory is still
    excluded, so one command never undoes two things. A set of records goes as a whole, and the heading names it.
    The change in groups is shown. Nothing to undo (`Not excluded itself`, with the parent that is; `Nothing to
    include`) is exit 0, nothing written. `Next:` (export to decide them) only after including a directory.
  - `filo duplicates export`: the rules as `·` lines in the action words; a line when `keep` is filled in for a new copy
    of a set of records (F3), since the group otherwise looks half decided; the "not counted" count, as the report's
    line; the backups line only while nothing is excluded; `Next: edit the action column, then filo duplicates apply FILE`.

```
$ filo duplicates

Not counted as duplicates   1 excluded directory . 1 content marked always . 1 set of identical files kept as separate files . <root>

Excluded directories
  <root>/Backup   3 files . 16 B

Contents marked always
    LICENSE . 3 B each . 5 copies
      projects/a/LICENSE
      projects/b/LICENSE
      projects/c/LICENSE
    ... 2 more copies

Kept as separate files
    terms.pdf . 5 B each . 2 separate files
      2020/terms.pdf   until 2027-12-31
      2021/terms.pdf   until 2028-12-31

Next: filo duplicates include PATH to count one as a duplicate again
```

```
$ filo duplicates exclude <root>/Backup

Excluded   <root>/Backup
  - 3 files under it no longer count as duplicates (still scanned, retentions unchanged)
  - replaces 1 exclusion under it: Documents
  - duplicate groups unchanged: 1

Next: filo duplicates include <root>/Backup to undo it

$ filo duplicates exclude <root>/Backup/Documents

Already excluded   <root>/Backup/Documents
  - through <root>/Backup
```

```
$ filo duplicates include <root>/Backup/Documents

Not excluded itself   <root>/Backup/Documents
  - <root>/Backup is: filo duplicates include <root>/Backup counts all of it again

$ filo duplicates include <root>/Backup

Included again   <root>/Backup
  - 3 files under it count as duplicates again
  - 2 duplicate groups more: 3

Next: filo duplicates export -o FILE to decide them

$ filo duplicates include <root>/projects/a/LICENSE

Duplicate again   LICENSE . 3 B each . 5 copies
  - no longer marked always: 1 duplicate group more: 4

$ filo duplicates include <root>/2020/terms.pdf

Duplicates again   terms.pdf . 5 B each . 2 separate files
  - no longer kept as separate files: 1 duplicate group more: 5

$ filo duplicates include <root>/Documents/notes.txt

Nothing to include   <root>/Documents/notes.txt
  - not excluded, marked always or kept as a separate file: it already counts as a duplicate
```

```
$ filo duplicates export
Scan #4   4 files seen . under 0.1 s . <root>
  [ok] no changes

Export #2 (duplicates)   1 group . 2 copies . <root>

  - in each group: keep for the copy to keep, delete for the rest; always on every row if the content belongs everywhere
  - keep on two or more copies: they are kept as separate files, each with its own retention
  - directories that are copies on purpose (backups) can be left out entirely: filo duplicates exclude DIR

Next: edit the action column, then filo duplicates apply '<work>/my d.csv'
```

- **The report** leaves out excluded directories, contents always and sets of records from its duplicate groups and
  reclaimable space, with one line: "1 excluded directory, 2 contents marked always and 1 set of identical files
  kept as separate files, these are not counted as duplicates (use "filo duplicates" to view)". Only the kinds there
  are are named.
- **The words people see** (2026-11-16). This design calls them *records* and *always*; the output, help and README say
  "identical files kept as separate files" (a set's copies: "2 separate files") and "marked always", since "records"
  alone is never explained. The CSV's action words (`keep`, `delete`, `always`) and the code's names (`RecordSets`,
  `duplicate_records`) are unchanged.
- **The scenarios** (the test list): A a CSV run twice, B several CSVs, C editing the CSV, D files changing before the
  run, E inside one run, F new copies.

  | scenario | outcome |
  |---|---|
  | A1 a CSV run, edited further, run again | the groups done are gone (reported); the new decisions are carried out |
  | A2 a group changed between two runs of the same CSV | the second run does what the CSV now says, if the files are as exported |
  | B1 1.csv run after 2.csv | each run does what its CSV says, for the files still as exported |
  | B2 a CSV run after another run deleted some of its copies | their rows reported and ignored |
  | B3 exports of overlapping directories | fine: a group always comes with all its copies; one file given different actions in two exports refuses both groups |
  | C1 a row deleted from the CSV | the group skipped, unless that row's file is gone (B2) |
  | C2 a row moved to another group, added or duplicated | both groups refused; the rest processed; export again |
  | C3 partly filled, every row `delete`, `always` mixed, an unknown value | the group refused, with the reason |
  | C4 a copy deleted with a longer retention than every kept copy | the group refused: keep the longer copy |
  | C5 the spreadsheet sorted | fine |
  | D1 a copy edited after the export | the group skipped; export again to decide it |
  | D2 every copy edited the same way | skipped all the same |
  | D3 a copy moved or renamed | skipped; run `filo scan` and export again |
  | D4 a copy unreadable, or its drive not mounted | never counts as kept; the group skipped |
  | E1 A kept, B and C to delete: B gone | C deleted |
  | E2 A kept, B and C to delete: B and C gone | reported (removed outside filo) |
  | E3 A kept, B and C to delete: A gone | the group skipped: no copy would be left |
  | E4 the run interrupted | what was done stays done; the next run reports those groups as gone |
  | F1 a new copy of a content decided before (now one copy left) | a new group to decide |
  | F2 a new copy of an always content, or under an excluded directory | not a duplicate |
  | F3 a new copy of a set of records | exported with the records as `keep`, itself blank |

- **Register (schema version 8)**: drops `duplicate_marks` and `duplicate_reviews` (and the review batches
  only they used); renames `separate_hashes` to `always_hashes` (existing separate contents become always); adds
  `duplicate_records` (file, hash, set) and `excluded_dirs` (root, path). `exports.kind` `separate` is no longer
  written. The upgrade drops the first design's marks and decision history (the real register's were all carried out
  already); each file's `deleted` events stay, as the history of what was deleted and which copy was kept. Marks not
  yet carried out are dropped too, and the run that upgrades says so once (agreed 2026-11-15): `filo: warning: the
  upgrade dropped 3 duplicate decisions not carried out (kept in the pre-upgrade snapshot); export duplicates again to
  decide them`, in the same line how many contents marked separate are now always. Dropping a mark never deletes
  anything, only forgets a decision, and the pre-upgrade snapshot keeps it; refusing to upgrade would need the old
  build to carry the marks out.
