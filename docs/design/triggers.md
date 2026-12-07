# Triggers
Keep a file until something happens ("until the car is sold"), or for a time after it ("one year after the
car is sold"), instead of until a date. Roadmap item 47, proposed by the person on 2026-11-29 and designed with
them on 2026-12-05/06, topic by topic.

- **What a trigger is**: a named event the person confirms has happened, recorded as a trigger, which covers both
  "until X happens" and "until a newer version is distributed" (terms and conditions, a price list). Filo never
  detects that something has happened or that a file was superseded: there is no series key and no guess; the
  person says so, with `filo triggers set NAME --fired DATE`.
- **Separate from retention**: a file has its retention (a period, a date, `forever`, a policy, or blank) and, on
  its own, at most one trigger. A trigger is not a fourth kind of retention, since a file is often kept "five years,
  or until the car is sold, whichever comes first", or "forever, unless the car is sold": the person rejected
  writing that in the retention cell (`RETENTION after TRIGGER`). So a trigger has its own `trigger` column in the
  combined CSV, its own flag on `filo file set`, and its own commands, `filo triggers`.
- **The trigger cell**: `NAME`, kept until the trigger fires, or `PERIOD after NAME`, kept for that period after it
  (`1y after car-sold`). The period is a retention period (`Ny`, `Nm`, `Nw`, `Nd`, any case, stored without
  leading zeros, never converted; see [Retention CSV columns](retention-csv-columns.md)), and `after` any case.
  A trigger's name follows a policy's rules (letters, digits, `-` and `_`, starting with a letter; any case, stored
  lowercase), so a name is never mistaken for a period. Trigger and policy names are apart: one column each.
- **The rule**: a file is a candidate at the earlier of its retention's date and its trigger's date, the date the
  trigger fired plus the cell's period. A waiting trigger ends nothing: until it fires, the file is kept by its
  retention alone, and a file with a blank retention (or `forever`) is kept, with nothing to decide. Once it fires,
  the file has a date whatever its retention says, since the person decided it ends then at the latest. A trigger
  fired before the file existed, or long enough ago, puts the file past its date at once, as a past retention date
  does: listed by the command that fired it, and deleted only by `filo dispose`, which asks.
- **A blank retention with a trigger is a decision** (kept until the trigger), not *undated*. `forever` with a
  trigger is "forever, unless": the file is *waiting* until the trigger fires, then has its date. A policy with no
  value is still no decision: while the trigger waits, such a file is *undated* until the policy has a value.
- **Status *waiting***: a present file whose trigger is waiting and whose retention is blank or `forever` (its own,
  or its policy's value). It needs no decision and is never a candidate; `filo report` counts it beside *forever*.
  In the statuses (see [Lifespan](lifespan.md)) it comes after *needs a file_date* and before *undated*, so the
  statuses above it are checked first as before: a file that needs a `file_date` is flagged so, trigger or not. A
  file with a waiting trigger and a retention date is *kept*, *changed* or *expired* by that date, as without the
  trigger. In the CSV, its `keep_until` cell is `after NAME` (display only, like the rest of `keep_until`).
- **What a trigger holds**: its name, a description (as long as needed: "when the sale of the car is
  confirmed"), how often to review it (its frequency: a period, default `3m`), the date of its next review, and,
  once it has fired, the date it fired. Two states only: **waiting** (no fired date) and **fired**. There is no
  "called off": removing the trigger is that (below), and there is no expected date: the next review is the date to
  be asked on.
- **Reviewing a waiting trigger** (the reminder; item 10 will later only count the triggers due). A waiting trigger
  is **due** from its next-review date, and stays due until the person answers; it never moves on by itself. The
  answers are: it fired (`set NAME --fired DATE`), not yet (`set NAME --next-review DATE|PERIOD`, a period counted
  from the day answered: "ask me then"), or remove it. A due trigger is flagged in `filo report` (the Retention
  section's triggers line), at the end of `filo dispose`, and in `filo triggers`; no other command mentions it. The
  flag's `Next:` spells out the "not yet" with the trigger's own frequency (`filo triggers set car-sold
  --next-review 3m`).
- **`filo triggers`** (a group of its own: a trigger is not a retention policy; see [Commands and
  scheduling](commands.md)):
  - `filo triggers` lists each trigger: its name, state (waiting, with its next review, or fired, with the date),
    how many files use it, and flags what needs attention: due for review (`! due: has it happened?`), and no
    description (`! no description`, a trigger created from a CSV). Asks nothing. Three flags narrow the list (asked
    for by the person on 2026-12-06): `--waiting`, every waiting trigger, due or not; `--due`, only the waiting
    triggers due for review; `--fired`, only the fired triggers, each with how many files are left to dispose of.
    Given together they list the triggers matching any of them (`--due --fired` is everything needing action); with
    none, every trigger. A trigger with no description is flagged in any list, filtered or not; it is not a state,
    so it has no flag of its own.
  - `add NAME [--description TEXT] [--frequency PERIOD] [--next-review DATE|PERIOD]` creates a waiting trigger:
    reviewed every `3m` unless given, next review the date given, or today plus the period given, or today plus the
    frequency.
    Refused if it exists or the name is not valid. Only adds, so it does not ask.
  - `set NAME --fired DATE` (`today` accepted; a past date is accepted, a future one refused): the trigger fires.
    Every file using it is worked out again; it lists the files that get a date (the first ten, then a count) and
    those put past their date, and asks. On a fired trigger it changes the date, asked the same way.
  - `set NAME --next-review DATE|PERIOD`: "not yet, ask me then", the period counted from today. On a waiting
    trigger it only moves its next review, so it does not ask. On a fired trigger it un-fires it (a fire recorded in
    error): its files lose the date the fire gave them, listed, and it asks.
  - `set NAME --description TEXT` and `set NAME --frequency PERIOD` change those, with an `old -> new` line and no
    question: neither changes a file's date. A new frequency does not move the next review.
  - `--description`, `--frequency` and `--next-review` may be given together, in any combination; `--fired` only
    alone, refused with any of them. Each changes only its own value, with an `old -> new` line for each that changes
    (one already at the value given is not shown; none: Unchanged). It asks only when `--next-review` takes back a
    fire, and then the other changes are part of that question. The whole change is one transaction, so one snapshot
    and one publish, each field still its own trigger change and its own journal setting.
  - The frequency is labelled `frequency` where it has a label (`set`'s `old -> new` line, `info`'s line for
    devices that disagree), and worded `every 3m` beside the next review (`add`'s outcome, `info`), but keeps its
    name inside: the `review` column and change kind, and the journal settings `:review` and `:next` (a journal
    another build reads too).
  - `info NAME` shows its fields and every file using it (cell, retention, until, path), cut at 10 in a terminal with
    "… N more", all when piped, as `filo retention info` does.
  - `rename OLD NEW`: into a new name a rename (everything goes with it); into an existing trigger a merge, for a
    typo (`car-sodl`): the files take NEW's state, worked out again, listed when any gets a date, and it asks;
    OLD is removed (unlike a merged policy, which stays with no files: a trigger left behind would be flagged for
    review).
  - `remove NAME`: the files using it forget it and fall back to their retention (blank: *undated* again), listed,
    and it asks; waiting and fired alike. This is how a trigger that will never happen is called off.
  - Every one that asks takes `-y` and `--dry-run`; no terminal and no `-y` changes nothing.
- **Setting a file's trigger**: the combined CSV's `trigger` cell, or `filo file set FILE... --trigger CELL |
  --no-trigger` (see [Showing and setting a file's details](showing-and-setting.md)); `filo file get --trigger`
  prints the cell. Not through directory rules: a trigger is about particular files, not about where they are.
  - **In the CSV** the `trigger` column comes after `retention`, before `keep_until`, which is worked out from both.
    A cell as exported is no decision; a new cell replaces the file's trigger and works its `keep_until` out again;
    a blank cell where one is stored removes it, behind the update's one question, as clearing a retention is (see
    [Tags](tags.md), "The combined CSV"). A name that is not a trigger yet creates a waiting trigger with the
    defaults, listed in the update's one question with how many rows name it, as a new policy is; it is then flagged
    `! no description` until it gets one. An untouched cell is recognised by what was exported, so an old CSV does
    nothing after a `rename`. A cell that does not parse refuses the row. A combined CSV that has lost its
    `trigger` column is refused as a whole, naming the column, as for `retention` and `tags` (a CSV exported before
    the column existed is one: export again).
  - **A row or a `file set` that ends a file**, through a fired trigger, is listed with the files left past their
    retention, as a past retention date is.
- **A fired trigger is removed when its last file goes**: at the end of a `filo dispose` or `filo duplicates
  apply` run that deleted the last present file using a fired trigger, the trigger is removed, with a line saying
  so (`car-sold fired on 2026-03-01 and its last file is gone: removed`). A waiting trigger with no files stays:
  it may be set up ahead of its files.
- **Duplicates** (see [Duplicates](duplicates.md), "Retention across copies"): a copy can be deleted only if a kept
  copy lasts at least as long. A waiting trigger's end is not known, so a copy to delete that is *waiting* lasts as
  long as `forever`, and one with a waiting trigger and a retention date lasts until that date (the latest it can
  end). A kept copy with a waiting trigger lasts only as long as its retention says, unless the copy to delete has
  the same trigger with a period no longer than the kept copy's: then the trigger ends them in step and only the
  retentions are compared. The duplicates CSV shows the `trigger` cell, display only.
- **Sharing** (see [Sharing decisions between devices](sharing.md)): a trigger is shared like a policy, with a
  global effect, and a file's trigger cell like its retention:
  - A trigger is known by a shared ID, so a rename is a change of name. Every field is shared, the next review too,
    so a "not yet" is answered once for all devices. Fired on one device, it fires on every device, its files in
    unsynced directories included; the output of `set --fired` says where else it applies. A trigger is written to
    a synced directory's journal only once a file in that directory uses it.
  - A file's trigger cell is a file decision, matched by content hash, as a retention is.
  - Removing a trigger is shared, and takes effect on a device only where no file uses it; the files in the synced
    directory forget it through their own decisions. The removal after the last file went is each device's own,
    never written to a journal.
  - **A conflict never makes anything sooner**: fired against waiting is waiting; two fired dates, the later; two
    cells on one file, the one whose date comes later (waiting is latest); two next reviews, the earlier (a review
    asked early costs a question, one asked late may cost a file). A description or a review period has no safe
    side: each device keeps using its own and `filo triggers info` shows both. A conflict is counted by `filo report` and
    marked `trigger` in the combined CSV's `conflict` column, and any new decision resolves it. A file whose
    trigger cell is in conflict is never a delete candidate, as one whose date or retention is.
  - A build from before triggers skips these lines, as any unknown kind; that is safe, since a trigger only ever
    brings a file's end forward.
- **Register (schema version 27)**:
  - `triggers`: id, name (lowercase, unique), description, review period, next review date, fired date (NULL while
    waiting), added and changed times.
  - `trigger_changes`, like `policy_changes`: the trigger, the kind (`add`, `description`, `review`, `fired`
    (a fired date set, changed or taken back), `next`, `rename`, `move` (a merge), `remove`, `auto-removed`), old and
    new values, when, how many files changed, and the command (`journal` for a change taken in from another
    device); indexed by trigger, since a trigger's last change is read for each trigger in a journal.
  - `files.trigger_id` and `files.trigger_after` (the cell's period; NULL when the file ends when the trigger
    fires), indexed by trigger. `export_rows.trigger` and `reviews.trigger` keep the cell as typed.
  - `keep_until` stays stored and worked out, so the statuses and `filo dispose` read it as before: while the
    trigger waits it is the retention's date (NULL for a blank retention, `forever` for forever; the status
    *waiting* is read from the trigger, checked just before *undated*); once it fires, the earlier of the
    retention's date and the fired date plus the period. No new stored word.
  - Journal: no new tables. A trigger's fields are settings (`trigger:NAME:fired`, `:next`, `:review`,
    `:description`; a blank `fired` is waiting, a blank `description` none) and a rename is a `trigger-move` fact,
    as a policy's are; a file's cell is the file decision `trigger`. A trigger always has a next review, so its
    removal is written as a blank `:next` alone. A setting for a trigger a device does not have creates it, with
    the defaults for the fields not given yet. A move is written to the journals the trigger is written to.
  - The upgrade only creates the tables and the columns, and the publish cursor of the trigger changes (as the
    policy changes have one), set past every change so far.
- **The scenarios** (the test list):

  | scenario | outcome |
  |---|---|
  | A1 a CSV names a new trigger, confirmed; declined or no terminal | a waiting trigger with the defaults, flagged `no description`; nothing recorded |
  | A2 `car-sold`, `1y after Car-Sold`, `1y after`, `after x`, `7y` in the cell | the trigger; one year after it; the row refused three times |
  | A3 `triggers add` an existing or invalid name | refused |
  | B1 blank retention, waiting trigger | *waiting*, no decision needed, `after NAME` in the CSV |
  | B2 a retention date, waiting trigger | kept until the date, as without the trigger |
  | B3 `forever`, waiting trigger | *waiting*; fired: the trigger's date |
  | B4 a policy with no value, waiting trigger | *undated* |
  | C1 fire a trigger: blank retention, a later and an earlier retention date | the fire's date (plus the period); the earlier of the two |
  | C2 fire with a date long past | the files past their date are listed and asked about; `-y`; no terminal changes nothing |
  | C3 change the fired date; un-fire with `--next-review` | worked out again, asked |
  | D1 due trigger | flagged by `filo report`, `filo dispose` and `filo triggers`; `--next-review 3m` clears it |
  | D2 `filo triggers --waiting`, `--due`, `--fired`, `--due --fired` | the waiting; the due; the fired; due or fired |
  | D3 `set` with `--description`, `--frequency` and `--next-review` together; on a fired trigger; with `--fired` | each changed, one transaction, not asked; asked, as one; refused |
  | E1 `rename` into a new and into an existing trigger | a rename; a merge, asked, OLD removed |
  | E2 `remove` a waiting and a fired trigger in use | its files fall back to their retention, asked |
  | E3 dispose deletes the last file of a fired trigger; of a waiting one | removed, with a line; kept |
  | F1 a blank trigger cell; an untouched old cell after a rename | asked as a removal; nothing happens |
  | F2 `file set --trigger`, `--no-trigger`; `file get --trigger` | set and worked out; removed, asked; the cell |
  | G1 duplicates: delete a *waiting* copy, keep a dated one; keep one with the same trigger | refused; allowed |
  | H1 fired on one device, waiting on another; two fired dates; two cells | fired everywhere; conflicts take the later end |
  | H2 the upgrade from schema 26 | tables and columns created, nothing else changes |
