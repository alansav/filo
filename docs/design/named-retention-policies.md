# Named retention policies
A retention schedule written once and named, so the same rule is typed as a word in the CSV and changed in one
place: if the law moves financial records from 7 to 10 years, `filo retention set bills 10y` changes every file using
`bills`.

- **What a policy is**: a name for a retention: a period (`bills = 7y`, counted from each file's own `file_date`), a
  date (`project-x = 2030-12-31`: every file of it ends that day), or `forever`. Names are letters, digits, `-` and
  `_`, starting with a letter, so a name is never mistaken for a period or a date; any case (`Bills` is `bills`,
  stored lowercase); `forever` is reserved. In the retention cell, `7y`, `2030-12-31` and `forever` keep their
  meaning and anything else that is a valid name is a policy. A file has either a policy or a retention of its own,
  never both.
- **Dates** (said plainly in the README and help): a file kept until 2026-12-31 is a deletion
  candidate on 2026-12-31, since *kept* means the date is still to come; the same for a policy as for a date typed
  per file. Nothing is deleted on that day: the file is listed by the next `filo dispose`, which asks.
- **Creating a policy** (the person's choice over creating them by command only: a policy created ahead may never be
  used): a name in the CSV that is not a policy yet creates one **with no value**. `filo update` lists the policies it
  is about to create, with how many rows name each, in the update's one question (`Apply the update? Nothing is
  recorded otherwise. [y/N/l]`, see [Tags](tags.md), "The combined CSV"). Declined, or no terminal and no `-y`, nothing
  is recorded; `--dry-run` lists them. Its files
  need a retention until the policy gets a value. A policy made in error (`bils`) is fixed with `filo retention rename
  bils bills`, then `remove bils`.
- **`filo retention`**:
  - `filo retention` lists each policy with its value and how many files use it, and flags what needs attention: no
    value (`! needs a retention`), a date that has passed (`! passed: set a new date, or remove it`), files
    without a `file_date` under a period (`! 3 without a file_date`). Nothing is ever cleared up automatically: a
    passed policy may be reused (set to next year's date).
  - `add NAME [VALUE]` creates one (refused if it exists, or the name is `forever` or not a valid name).
  - `set NAME VALUE` gives it a value or changes it (see Changing a policy).
  - `rename OLD NEW` moves every file from OLD to NEW: into a new name it is a rename (the value goes with it), into
    an existing policy a merge (the files take NEW's value), the same word as `filo tags rename`. It asks first, as
    `set` does. (Named `move` until 2026-11-29.)
  - `remove NAME` deletes the policy, refused while files use it ("12 files use bils: rename it into another
    first"). It is `remove`, not `delete`: removing a policy never touches a file.
  - `info NAME` shows its value and every file using it (file_date, until, path), the files that need a `file_date`
    first; cut at 10 in a terminal with "… N more", all when piped.
- **Changing a policy** (`set`, and `rename` into an existing one): each file's `keep_until` is worked out again.
  Longer or later: done, with a count line. Shorter or earlier: if any file ends up past its date, those are listed
  (the first ten, then a count) and it asks once (`Shorten bills for 212 files, putting 6 past their retention?
  [y/N]`); if none does, a count line and no question. To a period, files without a `file_date` are listed and it
  asks; on yes they get the status *needs a file_date*. `-y` answers yes; no terminal, or no answer, changes nothing.
  A change never touches what `filo dispose` checks: a file is deleted only if its content is the content its
  retention was set on, whatever the date.
- **Needs a file_date**: a file whose policy is a period and which has no `file_date` has nothing to count from. It
  can only arise from a policy change (the CSV refuses such a row, and refuses clearing the `file_date` of a file
  whose policy is a period). In a duplicates CSV, such a copy marked `delete` refuses its group ("needs a file_date
  first"): its retention's end is not known, so no copy kept can be shown to outlast it. The same for a copy on a
  policy with no value yet ("its policy payslip has no value yet"). It is a status of its own (below *possible move*, before *undated*), so the fix is
  named: never a deletion candidate; counted in the report's decisions with the directories holding most of them (`! 3
  files need a file_date: their policy counts from it (bills, 7y)`); flagged by `filo retention`; listed first by
  `info`, with `Next: filo export DIR -o FILE, fill in file_date, then filo update FILE`.
- **The combined CSV**: the `retention` cell holds the policy name; `keep_until` shows the date worked out, as
  today. A policy whose value is a period, on a row with no `file_date`, refuses the row ("retention bills (7y) needs
  a file_date"); a policy with no value is accepted. An untouched cell is recognised by what was exported (`bils`),
  so an old CSV does nothing after a `rename` or `set`.
- **Output** (under the Terminal output rules; from `internal/cli/testdata/retention.txt`, plain form):

```
$ filo retention

Policies   3 . 2 need attention

  bills       7y           from each file's file_date   2 files
  bils        no value                                   1 file   [!] needs a retention
  last-year   2025-12-31                                0 files   [!] passed: set a new date, or remove it

Next: filo retention info bils, then filo retention set bils VALUE or filo retention rename bils NAME

$ filo retention info bills

Policy bills   7y from each file's file_date . 2 files . <root>

    file_date    until
    2015-06-30   2022-06-30   bills/2015-06.pdf
    2022-01-31   2029-01-31   bills/2022-01.pdf

Next: filo retention set bills VALUE to change it for all of them

$ filo retention set bills 3y

Shorten bills   7y -> 3y . 2 files . <root>

[!] 1 file would be past its retention:
    file_date    until
    2022-01-31   2025-01-31   bills/2022-01.pdf

Shorten bills for 2 files, putting 1 past its retention? [y/N]
Done   bills is 3y . 2 files updated . 1 past its retention

Nothing has been deleted. Next: filo dispose
```

  Lengthening: `Done   bills is 10y · 2 files updated`. `filo update` naming new policies: a `New policies   2 ·
  bils, payslip` block with a line per policy and its rows, "they have no value yet: their files need a retention
  until filo retention set NAME VALUE", then the update's one question (`testdata/update-policies.txt`). `rename` into an
  existing policy asks `Move 1 file from bils to bills (3y)? [y/N]` and ends `Next: filo retention remove bils, now it has no files`; `add`
  is `Added   bills · 7y`; the report's Retention section ends with `! 4 policies, 1 needs
  attention (filo retention)` when there are policies (`·` when none needs attention), even with no files.
- **Register (schema version 9)**: `policies` (id, name lowercase unique, value: a period, a date, `forever` or NULL,
  added and changed times); `files.policy_id` (NULL for none; `files.retention` is NULL when it is set, and
  `keep_until` stays stored and worked out, so the statuses and `filo dispose` read it as before); `policy_changes`
  (policy, old value, new value, when, how many files changed), since a file's `keep_until` can now change without
  the file or its row in a CSV being touched. `export_rows.retention` and `reviews.retention` keep what was typed
  (`bills`). The upgrade only creates the tables and the column.
- **The scenarios** (the test list):

  | scenario | outcome |
  |---|---|
  | A1 a CSV names a new policy, confirmed | created with no value; its files need a retention |
  | A2 declined, or no terminal | nothing recorded, not even the other rows |
  | A3 `Bills`, `7y`, `forever`, `2030-12-31`, `bills!` in the cell | the policy bills; a period; forever; a date; the row refused |
  | A4 `retention add` an existing name, or `forever` | refused |
  | B1 `bills` (7y) on a row with a file_date | keep_until is file_date plus 7 years |
  | B2 `bills` (7y) on a row without a file_date | the row refused (needs a file_date) |
  | B3 a date policy; a forever policy | the policy's date; never a candidate |
  | B4 a file moved from a policy to its own retention, and back | policy and retention swap |
  | B5 an old CSV with `bils` untouched after `rename bils bills` | nothing happens |
  | C1 lengthen | no question; files updated; a policy_changes row |
  | C2 shorten, no file past its date | no question |
  | C3 shorten, some past: yes, no, no terminal, -y | listed and asked; changed only on yes or -y |
  | C4 set to a period, files without a file_date | listed and asked; they need a file_date |
  | D1 `rename bils bills`, bills new or existing | a rename, or a merge with keep_until worked out again |
  | D2 `remove` a policy in use, or unused | refused, or removed |
  | E1 a policy with no value; a passed date with 0 files | flagged by `filo retention` |
  | E2 files that need a file_date | the report, `filo retention` and `info` say so; a file_date in the CSV fixes it |
  | E3 clearing the file_date of a file on a period policy | the row refused |
  | F1 a file on a date policy reaching its date | a candidate that day; `filo dispose` checks its content as before |
  | G1 the upgrade from schema 8 | tables created, nothing else changes; the pre-upgrade snapshot kept |
