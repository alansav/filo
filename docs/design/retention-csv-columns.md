# Retention CSV columns
Retention is usually counted from a document's own date ("keep tax records for seven years"), not from today or from
when the file reached the disk. So the combined CSV has a date to count from and a retention that can be a period.
(Until 2026-11-27 these columns were also a CSV of their own, from `filo export retention`; see [Tags](tags.md), "The
combined CSV".)

- **Columns**, in order: `conflict, link, file_date, name, retention, tags, covers, trigger, directory, modified,
  size, keep_until, export, id` (why this order: see [Lifespan](lifespan.md), "Columns"; `covers`: see [The dates a
  file covers](covers.md); `trigger`: see [Triggers](triggers.md)).
  - `link`: **display only**, in every export that lists files (this CSV and the duplicates CSV, see
    [Duplicates](duplicates.md)), always there, with no flag (a column not wanted is easy to delete): one click in
    the spreadsheet opens the file, which makes filling in the rows, and checking copies, easier. The cell is
    `=HYPERLINK("file://PATH","open")`: PATH the file's absolute path, each `/`-separated part percent-encoded (every
    byte but the unreserved letters, digits and `-._~`), so a file name, which is untrusted, cannot end the string
    or the formula; the label is a fixed word, never the name. The paths are this device's, which is right: a CSV is
    read back only on the device that exported it. The path is absolute, not relative to the CSV, which is usually
    saved elsewhere and moved; a very long path (percent-encoding makes a non-ASCII name three times longer or more)
    may be past what some spreadsheets open. The update never reads it: a spreadsheet saving it back as text (Calc
    saves only the label, `open`, so the saved CSV has no links left; a new export has them again), or the column
    deleted, is fine. Calc evaluates the cell only with "Evaluate formulas" ticked in the Text Import dialog
    (otherwise it shows the formula as text, which is harmless), and Ctrl+click then opens the file without a
    question. `,` separates the arguments: Calc takes it as well as `;`, and it is the other spreadsheets' separator
    in their default locale (in a locale whose decimal separator is `,` they may want `;`).
    - **A file that could run is not opened.** An export lists untrusted files (a Downloads directory), and the click
      hands the file to the desktop, which runs a program, a script or a `.desktop` launcher that has an execute
      bit. So the export looks at each file's permissions (it only reads them): a file with any execute bit set,
      or whose permissions cannot be read, gets `=HYPERLINK("file://DIRECTORY/","directory")`, which opens the
      directory it is in, so it is still found in one click and nothing runs.
    - This is the one cell the formula guard leaves a formula, since Filo writes all of it.
  - `file_date`: the date the file is about or was issued, the date a retention period counts from. Typed by the
    person, or suggested by the export from the file name, marked `!` (below). Not the filesystem's creation date, which is not
    reliable. Kept in the register even when no retention uses it.
  - `retention`, one cell for the decision, whose value says what kind it is:
    - a period, `Ny`, `Nm`, `Nw` or `Nd` (years, months, weeks, days; any case, stored without leading zeros, so
      `07Y` is `7y`): keep until `file_date` plus that period (or the end of `covers` plus it, when that is later: see
      [The dates a file covers](covers.md)). A
      month step that lands past a month's end stops on its last day. Unlike the dropped `+1y`, a period counts from
      a date written in the same row, so the same row means the same date whichever day it is applied. Stored as
      typed, apart from case and leading zeros: units are never converted (`7d` stays `7d`, `12m` stays `12m`);
    - `forever` (any case);
    - a date, `YYYY-MM-DD`: a fixed end date;
    - a policy name (see [Named retention policies](named-retention-policies.md)): the file takes that policy's value,
      whatever it is now or later becomes. `forever` is a reserved word, not a policy.
  - `keep_until`: **display only**. The export fills in the end date Filo worked out (or `forever`, `after
    NAME` for a file kept until a trigger fires, or `no end` for a file whose cover has no end), so the
    spreadsheet can sort and filter by it. The update only checks it was left alone, comparing it as a date (so
    surrounding spaces or `FOREVER` do not count as a change): a row whose `keep_until` holds another date is refused,
    "keep_until is worked out; change retention instead", and one holding a value that is not a date at all (a
    spreadsheet rewrote it as `3/14/2030`) is refused with the same "format the column as text" hint as the other
    date columns.
  - Of these, the update reads `id`, `export`, `file_date`, `covers` and `retention`.
- **Past dates are accepted**, whether typed
  or worked out from a period: a 2015 invoice with `7y` ends in 2022, which means it is already past its retention.
  The file simply becomes a deletion candidate. Since that also lets a typo through (`7d` for `7y`, 2016 for 2026),
  the update's summary **lists** the files it left past their retention (the first ten, then a count), with their
  retention and end date, and suggests checking for a typo; nothing is deleted until `filo dispose` is run.
- **A period without a `file_date`** (or a `covers` to count from) cannot be worked out: that row is refused with one line ("retention 7y needs a
  file_date") and nothing is set for that file. The other rows still apply.
- **Changing `file_date`** on a file whose retention is a period works its `keep_until` out again; a fixed date or
  `forever` does not depend on it.
- **A blank `retention`** where one is stored clears it, behind the update's question described above.
- **Dates read from file names**, to fill in `file_date` on export where it is blank. Accepted, with non-digit
  characters (or the start or end of the name) on both sides:
  - `YYYY-MM-DD`, also with `_` or `.` as the separator;
  - `YYYYMMDD`, as in camera names (`IMG_20230714_1032.jpg`);
  - `YYYY-MM` (also `_`, `.`): the last day of that month, so a file is never kept for less time than meant.

  The result must be a real date between 1900-01-01 and 30 days after today (one day for the whole export, even if
  it runs past midnight); anything else is not a date
  (`1245-06`, `2099-01-01`). A lone year (`2019 report.pdf`) is not read: it may be a model number or part of a title.
  A name with two different dates (`2023-01-01 to 2023-12-31 statement.pdf`) gets none: the person types it.
- **A date read from a file name is marked** (decided 2026-11-24): it is written `!2023-07-14`, so the rows to check
  can be found (filter or search on `!`), and it counts only once the `!` is removed. A spreadsheet treats the
  marked cell as text, so marked dates also sort apart. `!` and not `?`, which is a wildcard in Excel's find and
  replace, so removing every `!` in the column accepts them all in one deliberate step. Format the `file_date`
  column as text first: a spreadsheet may read the cell left after the replace as a date and save it in the
  locale's format (`14/03/2023`), which the update refuses (LibreOffice Calc keeps `YYYY-MM-DD`, checked
  2026-11-24; Excel not checked). On update:

  | `file_date` cell | Result |
  |---|---|
  | marked, as exported, and a retention that is not a period | nothing is stored for the date |
  | marked, as exported, and a period (or a policy whose value is one) | row refused: "file_date !2023-07-14 was read from the file name: remove the ! to accept it" |
  | marked, but not as exported | row refused with the same hint |
  | the `!` removed | an ordinary date, as if typed |

  So a guess nobody looked at never reaches the register, not even when a period is filled down a whole directory.
  (Before 2026-11-24 the date was written unmarked and stored, untouched, when the row's retention was a period.
  Found in a code review on 2026-11-12: `scan 20190101 id.pdf` would otherwise keep 2019-01-01 as its file_date.)
- **Register (schema version 5)**: `files.file_date` (YYYY-MM-DD, NULL = none), `files.retention` (the value as
  given: a period, `forever` or a date; NULL = none), and `files.keep_until`, now always worked out from those two
  (YYYY-MM-DD or `forever`). Statuses and `filo dispose` keep using `keep_until` only. Migration: an existing
  `keep_until` becomes `retention` (its date, or `forever`) with the same `keep_until`. `export_rows` and `reviews`
  gain the same two columns, so an untouched cell is still recognised and the history shows what was typed.
