# The dates a file covers
The dates a document is about, beyond the one date it was issued: a bill for October, a tax year, an insurance
policy in force from 2026-12-14 to 2027-12-13. Roadmap item 52, "Searching by period", proposed by the person on
2026-12-03 as a typed `period:` tag and designed with them on 2026-12-06, topic by topic, when it became a field of
the file, `covers`: it feeds retention as well as search. An insurance policy issued today, in force for a year and
kept `1y`, must not become a candidate before the policy has even ended. "Period" is already Filo's word for a
retention period (`7y`), hence the name `covers`.

Finding the covers with no end is roadmap item 55, proposed by the person on 2026-12-06 as a periodic "still
current?" review of such files and agreed with them on 2026-12-10 as a search instead: forgetting to close an open
cover is safe (the file is only kept longer, never a candidate sooner), so a list looked at when the person chooses
is enough, with no review dates, nothing due and nothing new in the journal. The status those files have was
renamed then from *in force*, which reads as "in force today" whether the cover ends or not, to *no end*.

- **What it is**: one range of dates per file, or none, set by the person (the combined CSV, `filo file set`).
  Never read from the file name, never set by a rule (a cover is about one document, not where it is), never
  guessed: a file with no `covers` is as before.
- **The spelling, `WHEN`**: a day `2026-10-03`, a month `2026-10`, a year `2026`, or two of those joined by `..`, a
  start and an end. A month or a year as the start begins on its first day, as the end stops on its last. Either end
  may be left open, not both: `2026-12-06..` is in force from that day with no end known yet (the latest terms and
  conditions, a policy that renews until cancelled), `..2026-12-06` up to that day. The same spelling is used
  wherever a cover is typed or searched for.

  | typed | covers | shown as |
  |---|---|---|
  | `2026-10-03` | that day | `2026-10-03` |
  | `2026-10` | 2026-10-01 to 2026-10-31 | `2026-10` |
  | `2026` | 2026-01-01 to 2026-12-31 | `2026` |
  | `2026-04-06..2027-04-05` | a tax year | `2026-04-06..2027-04-05` |
  | `2026-10-01..2026-12-31` | three months | `2026-10..2026-12` |
  | `2026-01-01..2026-12-31` | a year | `2026` |
  | `2026-12-06..` | from that day, no end | `2026-12-06..` |
  | `..2026-12-06` | up to that day | `..2026-12-06` |
  | `..`, `2026-12-31..2026-01-01`, `2026-02-30` | refused: no end at all; the end before the start; not a date | |
  | `2026-10-01-2026-10-31`, `10/2026` | refused: `..` joins two dates (a spreadsheet's rewrite gets the "format the column as text" hint) | |

  Stored as two dates and **shown in the shortest spelling for the same dates** (a whole year as the year, whole
  months as months, one day as the day), so what is shown is never a different cover from what was typed.
- **Retention counts from the end of the cover**: a retention period (`1y`, or a policy whose value is one) counts
  from the later of `file_date` and the last day of `covers`; with `covers` set, no `file_date` is needed, so such
  a file is never *needs a file_date*. A fixed date, `forever` and a trigger are not affected (a fired trigger still
  ends the file at the earlier of its two dates, see [Triggers](triggers.md)).

  | file_date | covers | retention | keep_until |
  |---|---|---|---|
  | 2026-12-06 | `2026-12-14..2027-12-13` | `1y` | 2028-12-13 |
  | 2026-11-02 | `2026-10` | `7y` | 2033-11-02 (the file_date is later) |
  | none | `2025-04-06..2026-04-05` | `6y` | 2032-04-05 |
  | 2026-12-06 | `2026-12-06..` | `1y` | none yet: *no end* |
  | 2026-12-06 | `2026-12-06..` | `2030-01-01` | 2030-01-01 |
- **Status *no end***: a present file whose retention is a period and whose cover has no end, so that it has no
  `keep_until` yet. It needs no decision and is never a candidate: it ends when the person closes the cover (types
  its end, usually when a newer version arrives). A fired trigger still gives it a date, and then that date's
  status applies. In the statuses (see [Lifespan](lifespan.md)) it comes after *needs a file_date* and before
  *waiting*; `filo report` counts it beside *forever* and *waiting* (`3 with no end`, as `1 kept forever`), so the
  pile stays visible, with `Next: filo find --covers open` under it to list them. `filo info` names the status
  *no end* too. In the CSV its `keep_until` cell is `no end` (display only); a CSV exported before the
  rename, with `in force` in that cell, has that row refused as a `keep_until` that is not a date is, with no
  special handling (export again).
- **Changing a cover** works `keep_until` out again in the same transaction, as a new `file_date` does, and is
  recorded in the review history (`reviews.covers`) like `file_date`. Closing an open cover can put a file past its
  date at once: listed with the files left past their retention, as a past retention date is.
- **`filo find --covers WHEN`** finds the files whose cover overlaps WHEN: shares at least one day with it, open ends
  reaching as far as they go. So `--covers 2026-03-15` is "in force on that day", `--covers 2026-03` "anything for
  March". Not repeatable (an OR is two runs, as for every condition), and it combines with `--name` and `--tag`
  (AND). A file with no `covers` never matches. Beside a WHEN, `--covers` takes three words (item 55), so every
  search by cover is one flag:

  | `filo find --covers` | finds |
  |---|---|
  | `2026-03` (any WHEN) | the covers that overlap it |
  | `today` | the covers that include today (the local date), whether they end or not |
  | `open` | the covers with no end, whatever the retention (with a period, status *no end*): the "still current?" list; an open start (`..2026-03-01`) has an end |
  | `none` | the files with no cover (the to-do list, as `--no-tag sender:` is) |

  The words are search words only: a cover is always typed as dates, so `filo file set --covers today` (or `open`,
  `none`) is refused as any spelling that is not a cover is, and `--no-covers` stays there to clear one. `filo
  find` has no `--no-covers` (`--covers none` replaced it, with no hint). Tags keep `--no-tag`: `--tag` is
  repeatable, combined with AND, so "no tag with this key" needs a flag of its own, where a file has one cover. A
  file's hard links are one file, as for tags: found if one link's cover matches, and by `--covers none` only if
  no link has one. In a terminal, a row
  shows the file's cover among Filo's own notes, first, in its shortest spelling (`sender:Acme Energy; type:bill
  (covers 2026-10)`; with no tag, `covers 2026-10`), so a search by date shows what each file covers; a file whose
  links have different covers shows each (`covers 2026-10, 2026-11`). See [Finding files](finding-files.md).

  | file's covers | `--covers 2026-03` | `--covers 2026-03-31..2026-04-02` | `--covers open` | `--covers today` (2026-12-10) | `--covers none` |
  |---|---|---|---|---|---|
  | `2026-03` | found | found | | | |
  | `2026-04` | | found | | | |
  | `2026-01..2026-12` | found | found | | found | |
  | `2026-02-01..2026-02-28` | | | | | |
  | `2026-03-20..` | found | found | found | found | |
  | `..2026-03-01` | | | | | |
  | `2026-01..2031-01` | found | found | | found | |
  | none | | | | | found |
- **The find page** (see [Tag index pages](tag-index-pages.md), "The find page"): one "Covers" text box, under
  "Directory", the same spelling and the same overlap; what is entered (Enter, or leaving the box) becomes a chip
  (`covers 2026-03 ×`), is kept in the address (`#covers=2026-03`), and narrows the counts as a tag does; what does
  not read as a cover says how to spell it. It takes the three words too (`today`, the phone's local date; `open`;
  `none`), as a chip (`covers open ×`) and in the address (`#covers=open`), with the page's data unchanged. A result row with a cover shows it after its date (`covers 2026-10`). The page's data carries each file's two dates; the static pages are unchanged. The script's parser and
  overlap are plain functions tested with `node --test`, as the rest of its logic.
- **The combined CSV**: a `covers` column after `file_date`. A cell as exported is no decision; a new cell sets the
  cover and works `keep_until` out again; a blank cell where one is stored clears it, behind the update's one
  question, as clearing a retention is. A cell that does not parse refuses the row; one a spreadsheet rewrote
  (`Oct-26`, `10/3/2026`) is refused with the "format the column as text" hint (`internal/sheet`). A combined CSV
  that has lost its `covers` column is refused as a whole, naming the column, as for `trigger` (a CSV exported before
  the column existed is one: export again).
- **`filo file set FILE... --covers WHEN | --no-covers`**, with the other flags, all or nothing as before; clearing
  one asks (or `-y`). The search words (`today`, `open`, `none`) are refused here: a cover is set
  as dates. `filo file get --covers` prints it in its shortest spelling (empty for none). `filo info` shows a
  `covers` line, and its `keep until` says where the date came from (`2028-12-13 (1y after covers ends)`).
  See [Showing and setting a file's details](showing-and-setting.md).
- **Duplicates** (see [Duplicates](duplicates.md), "Retention across copies"): a copy with *no end* (its cover has
  none) has no known end, so it counts as `forever` when it would be deleted, and a kept one as lasting only until
  the earliest its end can be, its period counted from the later of its `file_date` and its cover's start (as a waiting trigger is
  compared: as late as it can be when deleted, as early when kept). The duplicates CSV is unchanged.
- **Sharing** (see [Sharing decisions between devices](sharing.md)): a file's cover is a file decision, kind
  `covers`, matched by content hash as `file_date` is; its value is the cover in the shortest spelling (`""`:
  cleared).
  - **A conflict takes the later end**: of two covers on one file, the one that ends later applies, an open end
    beating any date, and a cover beating none, so a conflict never makes a file's end sooner. It is counted by `filo
    report` and marked `covers` in the combined CSV's `conflict` column; any new decision resolves it. A file whose
    cover is in conflict is never a delete candidate, as one whose date or retention is.
  - **Other conflicts count the cover**: the safe side of a conflict of dates, retentions or triggers compares the
    ends each would give with the file's cover, and a file with *no end* has the latest end, as `forever` has.
  - **A `covers` line is written as journal format version 2**, every other line still as version 1. A build from
    before `covers` would skip an unknown kind, and so count a period from `file_date` alone: an end sooner than
    the cover allows, which a delete in a synced directory would carry to every device. Version 2 makes such a
    build stop reading that journal at the line ("made by a newer Filo") instead, as for any newer version: the
    device's later decisions wait until that device is upgraded, and nothing is shortened. A journal with no
    `covers` line is read by an older build as before. This build reads both versions.
- **Register (schema version 28)**:
  - `files.covers_from` and `files.covers_to` (`YYYY-MM-DD`), both set or both NULL, with a `CHECK` that the start
    is not after the end. An open end is stored as `0001-01-01` or `9999-12-31`, so a search is one comparison of
    plain dates; it is never shown as a date (the spelling leaves the end out). No index: `filo find` selects by
    cover after reading its rows, as it does by tags (a cover overlaps WHEN when its end is not before WHEN's start
    and its start not after WHEN's end; `open` is an end of `9999-12-31`, `today` the WHEN of that day), so no
    query looks a file up by its cover.
  - `export_rows.covers` and `reviews.covers` keep the cell as exported and as set.
  - `keep_until` stays stored and worked out, so the statuses and `filo dispose` read it as before: NULL while it has
    *no end*, the status read from the open end, checked just before *waiting*. No new stored word.
  - The upgrade only adds the columns: no file has a cover, nothing is written to a journal.
- **The scenarios** (the test list):

  | scenario | outcome |
  |---|---|
  | A1 each spelling in the table above | its two dates and its shortest spelling; the refusals with why |
  | A2 a cell rewritten by a spreadsheet (`Oct-26`) | the row refused with the "format the column as text" hint |
  | B1 `1y` with a cover ending after `file_date`; before it; no `file_date` | counted from the cover's end; from `file_date`; from the cover's end |
  | B2 a period with an open end; a fixed date with one; `forever` with one | *no end*, no `keep_until`; the date; *forever* |
  | B3 close an open cover in the past | `keep_until` worked out, past: listed as past its retention |
  | B4 a fired trigger and a cover | the earlier of the trigger's date and the cover-counted date |
  | C1 `find --covers 2026-03`, `--covers 2026-03-15`, the overlap table | the files that overlap, open ends included |
  | C2 `find --covers none` | the files with none (a file only if none of its links has one) |
  | C3 `find --covers open`, `--covers today`, the overlap table | the covers with no end, open starts left out; the covers that include today, open or not |
  | C4 `find --no-covers`; `file set --covers today`, `open`, `none` | an unknown flag; refused, a cover is dates |
  | C5 `report` with a file with no end; `info` on it | `1 with no end` and `Next: filo find --covers open`; the status *no end* |
  | C6 an update of a CSV with `no end` in `keep_until`; with `in force` (exported before the rename) | no change; the row refused as a cell that is not a date |
  | D1 a blank `covers` cell where one is stored; an untouched cell | asked as a clearing; nothing happens |
  | D2 `file set --covers`, `--no-covers`; `file get --covers`; `info` | set and worked out; cleared, asked; the shortest spelling; the line and the keep until's reason |
  | E1 two devices set different covers | the later end applies, counted as a conflict, not a candidate |
  | E2 a `covers` line read by a build that knows only version 1 | that journal stops there, "made by a newer Filo" |
  | F1 the find page: the box, the chip, the address, the counts | the files that overlap; `#covers=` restores it; `today`, `open`, `none` as on the command line |
  | G1 the upgrade from schema 27 | columns added, nothing else changes |
