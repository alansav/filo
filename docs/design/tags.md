# Tags
Roadmap item 18a, designed with the person on 2026-11-19/20 (see `roadmap.md`, Direction, the goal: finding files by
tags, not by directories); the details below were settled when work started, on 2026-11-22. Tags describe files,
so files can be found by tag; a project is a tag (`project:house sale`).

- **One mechanism.** Tags and projects are one thing. **A tag is not a retention:** a file has one retention (a
  date, a period or a policy) and any number of tags, and a tag never carries a retention. A project note (18b) is
  not a tag either: notes and tags are separate (2026-11-22).
- **A tag is `key:value`, or a bare value**, and the key is first-class: files are found by key, by key and value,
  or by a key they lack (`--no-tag sender:`, the tagging to-do list). A file can have several values for one key
  (two projects), unless its key is once per file. Keys are created on the fly, never declared first: a key's first
  value gives it a definition (a type, and once or several values per file; see "Tag key definitions", below), which
  the person can change. `filo tags` lists the tags, and a tag exists only while some file not deleted by Filo has
  it. A typo is fixed by renaming the tag (`filo tags rename`), or by hand:
  list its files, add the right tag, remove the wrong one.
- **Spelling.** One rule: the first colon separates the key when what is before it is a valid key; otherwise the
  whole tag is a bare value.
  - A key is lower case whatever is typed, has no spaces, holds only letters, digits, `-` and `_`, and at least one
    letter. A value may hold spaces: trimmed at the ends, a run of spaces (or tabs) is one space. It keeps the case
    first typed, and matches ignoring case (Unicode case folding, as `--name` does).
  - **The spelling first typed is the tag's**, for every file: once a file has `sender:Acme Energy`, tagging
    another with `sender:acme energy` gives it `sender:Acme Energy`, and `filo tag` says so. `filo tags rename`
    changes it, the case alone included.
  - A tag cannot hold `;` (the CSV's separator) or `*` (the one wildcard in a search, as in `filo find --name`),
    nor a control character; `filo tag` refuses them and says why. `?` and `[` are ordinary characters.
  - A tag needs a value: `filo tag FILE sender:` is refused ("give a value"), since `key:` alone is only a search,
    or, for `untag`, every value of the key.

  | typed | key | value |
  |---|---|---|
  | `Sender: Acme  Energy ` | `sender` | `Acme Energy` |
  | `project:trip: Paris 2027` | `project` | `trip: Paris 2027` |
  | `10:30 call` | (bare) | `10:30 call` |
  | `re: invoice` | `re` | `invoice` (odd but logical) |
  | `urgent?` | (bare) | `urgent?` |
  | `sender:` | refused: give a value | |
  | `type:bill;receipt` | refused: `;` | |
- **`filo tag FILE... TAG...`** and **`filo untag FILE... TAG...`**. The files come first: the arguments that are
  on the disk are FILEs, and the first that is not starts the TAGs, so a tag that is also the name of something in
  the current directory is read as a FILE (run from another directory, or give the tag after one that is not a
  path). A path after a tag is a usage error ("give the files first, then the tags"). Each FILE is a regular file in
  a root, looked up as `filo file set` looks one up (a directory, a symlink or a file at a path it has moved from is
  refused, with why). **All or nothing**, as `filo file set`: if any file is refused, nothing changes, and the refusals are
  listed. `filo tag` also checks every value against its key's definition before changing anything, and refuses
  them all if any does not fit, listing each with why (see "Tag key definitions"). Neither asks: they change no
  file, and a tag removed is put back with `filo tag`. `untag` takes `key:` for
  every value of the key, and refuses `*`. A file that has the tags already (or, for `untag`, lacks them) is counted
  and left alone.

  ```
  $ filo tag SEP OCT 'sender:Acme Energy' type:bill
  Tagged   2 files . sender:Acme Energy . type:bill . <root>

      received/2026/09/2026-09-02 Acme Energy Bill.pdf   sender:Acme Energy; type:bill
      received/2026/10/2026-10-03 Acme Energy Bill.pdf   sender:Acme Energy; type:bill

  $ filo tag NOTE 'sender:acme energy' urgent
  Tagged   1 file . sender:Acme Energy . urgent . <root>

      notes/ideas.txt   urgent; sender:Acme Energy
    - sender:acme energy is written sender:Acme Energy, as first typed (filo tags rename changes it)
  ```

  Each file is listed with all its tags afterwards, and the heading counts the files left alone (`1 had them
  already`). With nothing to change, one line: `Unchanged   type:bill · 2 files have this tag already` (`do not have
  this tag`, `have none of these tags` for `untag`).
- **A file Filo has not seen yet** (dropped in the inbox, tagged at once): `filo tag` registers only that file, not
  its directory, for speed: a scan of that one file, recorded as a scan whose scope is the file, so the next scan
  treats it as known. The same inode as a file the register has at another path now: refused, "looks moved from X;
  run filo scan" (never guess; a scan pairs it). Outside every root, or where the root's settings skip it (hidden,
  ignored): refused, saying why. Otherwise it is registered as a new file (hashed; its copies' tags taken, below;
  directory rules apply, as in any scan), and the output says `· registered 1 new file`; it counts among the files
  tagged even when its copies gave it the tags already. Each file is registered in its own transaction before the
  tags are written: should the run fail after that (interrupted), the file stays registered, untagged, as a scan
  would have left it. One file given by two paths (through a symlinked directory) is one file. `untag` registers
  nothing: a file not in the register has no tags to remove.
- **Tags follow the file**, as the register tracks it, not its path or content: kept through a move or rename (the
  inbox routine), an edit (unlike retention, which asks again), and while missing. A file deleted by Filo keeps its
  rows in the register but drops out of every listing, count and search. **A copy keeps the tags:** a new file
  with the same content as files present (any root, not empty, not deleted by Filo) takes the union of their tags,
  once, when first seen; after that each copy's tags are its own. A tag taken so is kept even when it does not fit
  its key's definition (two values of a once-per-file key, from copies that differed), and reported by `filo tags`. The scan says so only when those copies had
  different tags (`· 1 new file took the tags of copies that differed: check with filo info`, and the file
  among the events, `took tags`, with the tags it took), since a copy
  that matches its original needs no look. Deleted files pass on nothing (a restored file is new, as for retention),
  except a copy deleted by `filo duplicates apply`, whose tags go to the copies kept (see [Duplicates](duplicates.md),
  "Tags of a deleted copy").
  A file saved by writing a new file and renaming it into place (new inode, new content) stays a reported possible
  move, never paired; its event says the old file had tags (`same name, different content; the old file had tags`).
- **`filo tags`**: every tag with how many files have it (files not deleted by Filo: present or missing), bare tags
  first, then by key and value ignoring case; the heading counts the tags, the files tagged and the present files
  with no tag. A key whose values differ from file to file (an invoice number, a date) would fill the list with one
  line a file, so only a bare tag and a list key are shown value by value; a date, string or unknown key is one line,
  and `filo tags info KEY:` lists its values (see "Tag key definitions", with an example). Laid out as `filo
  retention` is. No tag at all: `Tags   none · 12 untagged`, and `Next: filo tag FILE... TAG...
  tags files`.
- **`filo tags rename OLD NEW`**, across every file that has OLD, which fixes a typo in the key or the value, or
  changes only the case (`acme energy` to `Acme Energy`). OLD matches ignoring case, never with `*`. `OLD` and `NEW`
  may both be `key:`, renaming the key of every value it has (the same key twice is a usage error). A file that has
  NEW already keeps one: the two merge, and the output counts them (`2 files had sender:Acme Energy already`; for a
  key, `had the same value under sender: already`). NEW is spelled as typed on every file that has it, so a file
  that had it in another spelling is respelled, and counted apart (`2 other files respelled`). OLD that no file has is an error ("no file
  has the tag X (filo tags lists them)"). **A merge asks first** (decided 2026-11-29): when NEW is a tag some file
  has already, other than OLD in another spelling, the two become one and cannot be told apart again, so it lists
  the counts in its heading (`Merge type:invoice into type:bill   1 file has type:invoice · 1 file has type:bill
  already`) and asks `Merge type:invoice into type:bill? They cannot be told apart again. [y/N]`; `-y` answers, `--dry-run` shows it and stops, no terminal and no `-y` changes nothing. A rename to a tag no
  file has goes ahead and says what it did.

  ```
  $ filo tags rename 'sender:acme energy' 'sender:Acme Energy'
  Done   renamed sender:acme energy to sender:Acme Energy . 2 files
  ```

  A rename that changes nothing (`urgent` to `urgent`) says `Unchanged   urgent is spelled so already`.
- **Tag key definitions** (roadmap 49: raised 2026-12-01, designed with the person on 2026-12-03). `filo tags` was
  cluttered by keys whose values differ from file to file (`invoice`, `period_from`), and the clutter made the person
  hesitate over what to tag. A `key:value` tag is an attribute of the file, and a bare tag is a tag; so each key has
  a definition, and a bare tag has none.
  - **Types: date, string, list, unknown.** A **date** is a real calendar date written `YYYY-MM-DD` (`2026-02-30`
    is not one); a **string** is any value; a **list** has allowed values, set by the person; **unknown** is a key
    Filo cannot tell (values of both kinds found by the upgrade, or devices that disagree; below), and accepts any
    value. No number type: Filo does no computations, and a value is what it is, so an identifier such as `00123`
    is a string and keeps its zeros. No yes-or-no type: a bare tag is one already. **A type only checks a value,
    never changes its spelling.**
  - **Once or several values per file**, once by default. A once key is never replaced silently: a second value is
    refused, so the person removes the first (`filo untag`, or the CSV's `tags` cell) or makes the key several.
  - **Deduced, never declared first.** A new key's first values decide: all real dates make it a date, anything
    else a string (a list is never deduced, unknown never comes from a command), once per file; a new key given two
    values on one file in its first command (`filo tag F project:a project:b`, or a `tags` cell) starts as several.
    A deduced definition goes with the key's last value (a key comes and goes with its tags); one the person set
    stays with no file (`0 files`) until removed.
  - **Refused where typed.** A value that does not fit its key's definition (`paid:31/01/2026 is not a date
    (YYYY-MM-DD)`, `status:closed is not one of status:'s values: open, waiting`, `sender: is once per file and the
    file has sender:ZAP`) is refused with why, by every command where the person types tags: `filo tag` checks every
    value first and changes nothing if any fails, listing every problem (before it registers a file new to the
    register, so a refusal leaves the register as it was: what was typed for such a file is checked against the
    definitions alone, and two values of a once key typed together are refused; its copies' tags are not checked,
    and a once key they give a value already still takes the typed one: both are kept, and `filo tag` flags the
    file, as below); `filo update` refuses the row (a cell
    replaces the file's tags, so a cell changing a once key's value fits; one holding two values of it does not);
    `filo tags rename` refuses a NEW value that does not fit, or a merge that would give a file two values of a once
    key, and a key renamed to a key no file has takes its definition with it. Any value of an unknown key is
    accepted. **A value that arrives untyped is kept, never dropped**: one taken from the journal, or from copies by
    a new file; it is reported as not fitting by `filo tags` and `filo tags info`, for the person to fix (and by
    `filo tag`, for a file it registered: `! sender: is once per file and the file has sender:ZAP, sender:Volta`,
    with the file's path).
  - **`filo tags`** shows each date, string and unknown key as one line (its type, `several` if so, how many values
    and files, a date key's first and last value, and for unknown why), a list key value by value with its allowed
    values no file has (`0 files`), and a count of the values that do not fit their key:

    ```
    $ filo tags
    Tags   9 . 6 files tagged . 0 untagged

      urgent                                                   1 file
      invoice   string . 2 values                             2 files
      paid      date . 2026-01-31 ... 2026-10-21 . 4 values   5 files   [!] 1 does not fit
      project   string . several . 2 values                    1 file
      [!] 1 value does not fit its key: filo tags info KEY: lists them
    ```

    and with a list key (from `testdata/tags-define.txt`):

    ```
    $ filo tags
    Tags   6 . 2 files tagged . 1 untagged

      project            string . several . 2 values    1 file
      ref                string . 2 values             2 files
      status             list
      type               list
        type:bill                                       1 file
        type:Receipt                                    1 file
        type:statement                                 0 files
    ```

  - **Changing a definition**, with the group's verbs. None asks, since none changes a tag: a change that some value
    the files have now would not fit is refused, listing those values, so nothing is lost.
    - `filo tags info KEY:` shows the key's definition (type, once or several, set or deduced, a list's allowed
      values), every value with how many files have it, and the values that do not fit, with their files.
    - `filo tags set KEY: date|string|list` sets the type: `date` is refused while some value is not one; `string`
      always fits, which is how an unknown key is settled; `list` takes the values the key has now as its allowed
      values, and shows them. `filo tags set KEY: once|several`: `once` is refused while some file has two values;
      `several` always fits. Setting a key no file has yet defines it ahead (a list then gets its values with
      `add`).
    - `filo tags add KEY:VALUE` adds an allowed value to a list key; `filo tags remove KEY:VALUE` removes one, refused
      while a file has it. Allowed values are matched ignoring case and keep their spelling, as tags do.
    - `filo tags remove KEY:` removes a definition the person set, or one held from another device's journal (see
      below), refused while files have the key; one deduced here needs no removing.
  - **Shared through the journal**, every definition, deduced or set, so a synced directory ends up the same on
    every device: devices that disagree on a key's type make it unknown, once against several gives several, and
    the same file given two values of a once key on two devices is a conflict on the file (see [Sharing decisions
    between devices](sharing.md)). From the journal, a change of definition never touches a tag. A definition
    deduced on another device is held on a device where no file has the key yet: kept with no file until the
    journal removes it, so values typed there are checked against it.
  - **The upgrade (schema 25)** deduces each existing key from all its values on this device (files not deleted by
    Filo): all real dates make a date, none a string, a mix unknown; a key some file has twice is several. The
    deductions are written to the journals. A list is never deduced, so after the upgrade a key browsed by value
    (`type`, `sender`) is a string, one line in `filo tags` and a search box on the find page, until the person runs
    `filo tags set KEY: list` once, a decision shared through the journal (accepted by the person, 2026-12-03).
- **Finding by tag**: `filo find --tag TAG` and `--no-tag TAG`, each repeatable; every condition must hold (AND,
  with `--name` too). A search is `key:value`, where `*` in the value matches any run of characters; `key:` (any
  value of the key; `--no-tag sender:` lists the files with no sender); or a bare value, which finds bare tags only
  (`*` allowed). Values match ignoring case; the key is lower-cased as when tagging. The heading names the search
  (`tagged sender:Acme Energy`, `not tagged type:`). In a terminal, a file's tags follow its path, and Filo's own
  notes come after them in brackets, so no tag reads as one (`could not be read`); piped and with `-0`, the list is
  paths only, as before. A file with hard links is one file to `find` (see [Finding files](finding-files.md)), and the
  register keeps each link as a file of its own, each with its own tags: `find` takes the tags of all its links
  together, so a file tagged through one link is tagged. `filo info FILE` has a Tags part: how many, then one tag a line
  (or `none`), so a tag named `none` cannot be mistaken; a file deleted by Filo shows the tags it had, `as when it was
  deleted`.
- **The combined CSV** (decided 2026-11-27): `filo export [DIR] -o FILE [--no-scan] [--workers N]`, with no word
  after `export`, writes every column a person edits in one CSV, so a tag seen while dating files, or a date seen
  while tagging, is set in the same pass: `conflict, link, file_date, name, retention, tags, covers, trigger,
  directory, modified, size, keep_until, export, id` (see [Lifespan](lifespan.md), "Columns"; `trigger`: see
  [Triggers](triggers.md)). A scan of DIR (or every root) first, every present file (see [Lifespan](lifespan.md)), the `!` mark
  on a `file_date` read from the name, the formula guard, `-o` asked about if it exists. The export is recorded as kind
  `files`; each row keeps the hash, `file_date`, `retention`, the trigger cell, `keep_until` and the tags cell as exported (no schema
  change: `exports.kind` is text). It replaced the retention CSV (`filo export retention`) and the tags CSV (`filo
  export tags`), each with half its columns, which were removed on 2026-11-27 (roadmap 40) once it had been used.
  - **The `tags` cell** holds the file's tags, separated by `; `, in the order `filo tags` lists them. **The cell
    replaces the file's tags:** a tag not in it is removed, so an untouched cell changes nothing and an emptied one
    removes all. Cells are read with the spelling rules, so `type:Bill` on a file tagged `type:bill` changes nothing
    (the first spelling stays: `filo tags rename` changes it), and a tag typed twice is one. A cell left as exported
    is no decision, whatever happened to the file since, and a cell with the tags the file has already changes
    nothing (a CSV applied twice). A row whose file's tags changed since the export (by `tag`, `untag` or `tags
    rename`) to others than the cell's is refused, as a changed file is for retention, and so are a row with a tag
    that breaks the spelling rules or does not fit its key's definition (see "Tag key definitions") and a file
    deleted by Filo since. A cell that starts with a character a
    spreadsheet would read as a formula (`=`, `+`, `-`, `@`), or with an apostrophe, is written after an apostrophe,
    which the update drops. A symlink's row has an empty `tags` cell, and tags typed in it are refused, as `filo
    tag` refuses a symlink ("give the file it points to").
  - **Read back by `filo update FILE [--dry-run] [-y]`**, which takes a CSV with `id`, `export`, `retention` and
    `tags` columns. Each row is checked with the rules of both halves: the retention half as described under
    [Lifespan](lifespan.md) and [Retention CSV columns](retention-csv-columns.md) (file_date, retention, the `!` mark,
    keep_until left alone, the file unchanged since the export, a newer decision not overwritten), the tags half as
    above. **A row refused by either half is refused whole**, with each reason, so a file never ends up half updated;
    the other rows still apply. A file listed twice (even under two exports) is refused every time it appears. A row
    from another kind of export is refused. A CSV whose rows name `files` exports but which has lost its `retention`, its
    `trigger` or its `tags` column (deleted or renamed in the spreadsheet) is refused as a whole, naming the column, since a lost
    `tags` column would otherwise read as every tag removed.
  - **One question, before anything is written.** If any row clears a stored retention, removes a tag or a trigger, or
    names a policy or a trigger that does not exist yet, the update first lists them (the first ones of each, `l` lists all) and asks
    once, `Apply the update? Nothing is recorded otherwise. [y/N/l]`, since an emptied column (a spreadsheet that
    lost it on a save) would clear or remove everything at once. Yes records every row that was not refused,
    in one transaction. **No, end of input, Ctrl-C, or no terminal: nothing is recorded**, not even the rows that
    needed no question, and one line says why and how to go on; so an emptied column never half applies. With no
    terminal (and no `-y`) the exit code is 1, so a script or timer can tell nothing was done (the person's
    decision, 2026-11-27); a no typed at the question is the person's choice, exit 0. `-y`
    answers yes, for a script (the person's decision, 2026-11-27: the same `-y` for clearing, removing and new
    policies). An update with none of these asks nothing. `--dry-run` shows the same lists, asks nothing and
    writes nothing.
  - The output: `Update   FILE . export #N . R rows . <root>`, then the counts (files given a retention, files put
    on a policy with no value yet, retentions cleared, files given a trigger, files whose trigger was removed,
    files whose tags changed, rows unchanged, rows refused, and the policies and triggers created), the files whose
    tags changed, the refused rows, and the files left past their retention with the hint to check for a typo (with
    a trigger column when a trigger is part of why).
- **Renaming a file by its `name` cell** (decided 2026-11-27, roadmap 39; schema version 13). In the combined CSV, a
  `name` cell changed from what was exported asks for the file to be renamed in its own directory; no second column.
  This is part of the export and bulk update, not a clone of `mv`: Filo has no command that moves or copies files. It
  is one of the two ways Filo changes the person's files, beside `filo dispose` and `filo duplicates apply` (a move by the `directory` cell is the
  same way), and is done by
  `internal/dispose` with the same machinery (inside its root, through the opened directories, never by path).
  - **A change is the cell compared with the cell as exported** (`export_rows.name`; the row also keeps the path
    shown, `path_id`, so a file moved since is told), so the formula guard
    (`'=odd.txt`) left alone is no change. As in the tags cell, a name that starts with `'` itself is written after
    another `'` in the combined CSV, so on a change one `'` before `=`, `+`, `-`, `@`, tab, CR or `'` is dropped from
    the new cell and the name is always read back as typed. A row of an export made before schema 13 has no
    exported name: a changed cell is refused, "export again". A changed `directory` cell is a move (below).
  - **The new name must be one plain name the next scan sees as the same file in the same place.** A changed cell is
    refused, with one line saying why, when:

    | `name` cell, edited | Result |
    |---|---|
    | `Acme Enrgy bill.pdf` → `Acme Energy bill.pdf`; `bill.pdf` → `Bill.pdf` | renamed |
    | `notes.txt ` → `notes.txt` (a space at the start or end added or removed) | renamed, noted in the summary |
    | a name holding `/`, or empty, `.` or `..` | refused: one name in the same directory |
    | `.notes` → `notes`, or `.bashrc.bak` → `.bashrc.old` (a hidden file, in a root that includes hidden files) | refused: a hidden file is never renamed or moved |
    | `bill.pdf` → `.bill.pdf` | refused: a rename never hides a file |
    | a name starting `.filo-delete-`, or the path of one of Filo's own files there (a tag index's `NAME.html` or `.NAME`, the database and its companions), which no scan records | refused: Filo's own |
    | a name or path in the root's ignore list (`filo roots ignore`) | refused: the next scan would lose it |
    | a control character (tab, newline, escape) in it | refused |
    | more than 255 bytes | refused (the filesystem's limit) |
    | an old name that is not valid UTF-8 (exported with U+FFFD), its cell changed | refused: its real name cannot be written back |
    | two rows giving one directory the same new name | both refused |
    | a new name another row's file has now (a chain or a swap, `a`→`b` and `b`→`c`) | both refused: "rename one at a time" |
    | a new name a registered file in that directory has | refused |

  - **A hidden file is never renamed or moved by the CSV**, nor a file under a hidden directory: in a root that
    includes hidden files, those are configuration (`.ssh/`, `.config/`), not files being sorted, and a CSV changed
    between the export and the update (one saved in a synced or shared directory) could otherwise move a private key
    from `.ssh/` into a synced directory, or a key a synced directory received into `.ssh/`. A changed `name` or
    `directory` cell of such a file is refused, "rename or move it by hand"; its retention and tags are set as for any
    file. A new path with a hidden name or directory on it is refused too, so the CSV never hides a file either.
  - **The check at the rename** is that the file at the old name is still the very file the register knows, at the
    name exported: through the opened directory, the same kind, inode, size and modification time as the last scan
    recorded (for a symlink, its own). No re-hash: a rename keeps the content, and renaming a large file should not
    read it; a changed file's typo is still a typo. A file whose register path changed since the export (moved,
    renamed) is refused, "moved since export #N; export again"; one no longer present is refused. A file edited,
    replaced or gone on disk since the last scan is skipped, "changed since the last scan; run filo scan and export
    again". The rename is `renameat2(RENAME_NOREPLACE)` through the open directory, so a name taken on disk (by a file
    not registered yet) is never replaced: skipped, "a file named X already exists". On a filesystem that ignores
    case, a case-only rename can be seen as taken: skipped, "this filesystem ignores case; rename it by hand" (not
    tested). On other platforms than Linux, which have no no-replace rename, renames are refused with one line
    rather than risk replacing a file (untested). A directory Filo cannot write, or a root not mounted: skipped with
    the reason. A hard link is renamed alone (its other names stay), as `mv` does; a symlink itself, never its target.
    In a Syncthing folder it is an ordinary rename, which Syncthing passes on.
  - **In the update.** Renames are checked, against the register and on disk, with the other rows before the one
    question, and listed in its summary, so every rename asks (or needs `-y`); a fill-down on `name` shows there. After
    yes, the register's changes (retentions, tags, policies) are recorded first, in one transaction, as without
    renames; then each rename is checked again and done, and recorded straight after, so Ctrl-C between them leaves
    an accurate record (it stops after the current one). A rename skipped then leaves its row's retention and tags
    as recorded: they belong to the file, whatever its name. The exit code is 1 if any rename was refused or skipped.
  - **Recording**, as a delete is: each root with a rename gets one `scans` row of kind `rename`; the old path
    closes at it and the new one opens on the same file row, so retention, tags and history stay with the file; a
    `moved` event says "renamed by filo update". The next scan finds the file at its new path, re-hashes it once
    (a rename changes its ctime) and records no change.
  - **Output.** The summary's renames part lists old and new names side by side under each directory, the first
    ones (`l` lists all), with a note on a rename that may be an accident: one that changes only spaces at the start
    or end; the extension (`2023 return.pdf` → `2023 return.pd`); or a
    name a spreadsheet may have reformatted on saving, "looks reformatted by a spreadsheet", when the old name is all
    digits (`0012` saved as `12`), a number (`1E5`, `1.50`) or a short date (`1-2`, `3.4.25`; a name cannot hold `/`). No note refuses
    anything: a real rename of such a name stays possible (the person's decision, 2026-11-27). In that list a name that starts or ends
    with a space is shown in double quotes (`"notes.txt "`), a `"` in a quoted name as `\"`; other lists keep
    `\x20`. After the run: `N files renamed`, and the renames skipped, each with its reason, under "Skipped: run
    filo scan, then export again" (the disk changed), and those that could not be made for a reason a scan does not
    change (no permission, a filesystem that ignores case) under "Not renamed". A dry run says "would be renamed". If
    the register cannot be written part-way, the run still shows what it did before the error, and how many renames
    it did not try.
- **Moving a file by its `directory` cell** (decided 2026-11-27, roadmap 42, in seven topics with the person). In the
  combined CSV, a `directory` cell changed from what was exported moves the file there, within its own root; with
  its `name` cell changed too, under its new name, in one move. It builds on the rename above (the same check, the
  same no-replace `renameat2`, now between two opened directories, the same summary, question and recording), and is
  done by `internal/dispose`.
  - **Within the file's own root only.** Another root, and another filesystem (a copy then a delete, which would need
    `filo dispose`'s care), are not moves.
  - **The cell** is an absolute path, as the export writes it: compared with the cell as exported (worked out again
    from the path the export showed; for an export that recorded none, with the file's directory now, so a cell left
    alone is still no change), as the name cell is; tidied of a doubled or trailing `/`; then it must be the file's root or a directory inside it. The root itself
    moves the file to its top.

    | `directory` cell | Result |
    |---|---|
    | as exported | no move |
    | `/home/u/Documents/received/2026/11`, inside the root `/home/u/Documents` | moved (directories made as needed) |
    | `/home/u/Documents//received/2026/11/` | tidied to `/home/u/Documents/received/2026/11`: moved |
    | relative (`received/2026/11`), outside the root, or starting `~` | refused: "give the full path of a directory inside the root" |
    | with `..` or `.` as a part | refused: never guessed at |
    | a changed `directory` and `name` in one row | one move, to the new directory under the new name |

  - **What the next scan must still see**, checked with the scan's own rule (`walk.SkipsPath`) for the new path and
    with `OwnPaths` (only what changes is judged: the name only if it changes, and only the directories not on the old
    path, so a file under a directory with an odd name can still move below it): no directory on it that the root ignores, or noise (`node_modules`, `__pycache__`); not inside
    one of Filo's own paths (a tag index's `.NAME/`, the snapshot directory, a `.filo-delete-*` directory); a move
    never hides a file (no hidden directory on the new path); each new directory's name as a new file name would be (no control
    character, at most 255 bytes); not into a directory on another filesystem mounted inside the root (refused before
    the question: no scan walks it, and no rename crosses filesystems).
  - **Directories that do not exist yet** are made, inside the root: each listed in the summary as new before the
    question (`received/2026/11/ (new)`), so a typo shows as a directory nobody expected; made just before the first
    move into it, each step down from the root through the opened directory above it and checked to be a real
    directory (never through a symlink); with the permissions `mkdir` gives (the umask). One the update made that no
    move filled is removed again while empty.
  - **What follows the file**: its row, so retention, tags, history and policy, as for a rename. Nothing is re-done
    for the directory: a file with its own retention keeps it (no directory rule overrides it); one whose policy a
    rule set keeps it, and does not switch to the new directory's rule; one with neither gets the new directory's
    rule on the next scan, as any file arriving there. A tag index lists it wherever it is on its next refresh.
  - **What it leaves behind**: nothing is removed. A directory the moves empty stays, unlike one `filo dispose`
    empties: a move is sorting, and the directory it empties is usually one files are dropped into again, such as an
    `inbox/` cleared through the CSV (the person's decision). Only a directory the update made for a move that then failed is removed again (see above).
  - **Collisions**, as for renames, by the new path: two rows moving files to one name in one directory, and a name
    another registered file has there, are refused together; a chain is refused whole.
  - **Edge cases**: a hard link moves only its own path; a symlink with a relative target is refused (it would point
    elsewhere); a file that registered symlinks point to is moved (or renamed) with a note in the summary that they
    would break; a file on another filesystem than its root's is refused before the question; on a filesystem that
    ignores case, a directory cell spelled otherwise than the directory on disk is refused (the register would record a
    path the disk does not have; not tested); a directory that cannot be written is listed under "Not renamed or
    moved", exit 1.
    Syncthing: a move inside one synced folder reaches the other devices as a rename; a move out of one into an
    unsynced part of the root is a delete there, noted by the summary in a synced directory (see
    [Sharing decisions between devices](sharing.md)).
  - **Output**: the summary's moves part lists each move by destination, from where, under its new name if that
    changed (with the rename's notes), each new directory marked, and "only spaces in the directory changed" for a
    cell that differs from the file's directory only by spaces at the start or end of a part; the result counts files moved and directories made;
    a move not made is listed with why, as a rename is. A move that is also a rename counts as a move.
  - **Recording**, as a rename's: the old path closes and the new opens on the same file row at the run's scan of
    kind `rename`; the `moved` event says "moved by filo update".
- **Register (schema version 11)**: a `tags` table on file ids (the key, the value as spelled and its folded form),
  and `tag_changes`, the history of every tag added or removed and by which command, so each change can be written
  to the journal (see [Sharing decisions between
  devices](sharing.md)) without rework. `export_rows` gain `tags`, the cell as exported.
- **Register (schema version 25)**: each key's definition (type, once or several, set or deduced), a list key's
  allowed values, and the history of every change to them, so each can be written to the journal as tag changes
  are (see [Data model](data-model.md) once built).
