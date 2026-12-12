# File rules
Files that arrive in an inbox are renamed, moved and tagged by rules Filo learns from how the person filed earlier
ones: offered and confirmed, never made on its own (principle 6, never guess). A bill saved to `inbox/` as
`Acme Energy Bill 03.10.2026.pdf` ends up as `received/2026/10/2026-10-03 Acme Energy Bill.pdf`, with its date, its
retention and its tags, the way the person filed the last one by hand. Roadmap item 17b, designed with the person on
2026-12-11 and 2026-12-12; it absorbed item 34 (received documents), and 17a (suggested directory rules) was
rejected in its favour: a file rule carries the retention, and date-filed directories say nothing about a file's
kind.

There are two kinds of rule, both listed and managed by `filo rules`: a **directory rule** (see [Directory
rules](directory-rules.md)) gives a policy to the files under a directory; a **filing rule**, this subject, files
the files that arrive in an inbox.

- **The export CSV and `filo update` stay as they are.** Filing runs in a command of its own, `filo rules apply`.
- **Inboxes are found, not declared.** An inbox is a directory where a file *appeared* (new on a scan after its
  root's first scan, not moved in from elsewhere) and was later moved or renamed out. Once such a directory is found,
  every file that left it is an example, the backlog too. It becomes an inbox when its first rule is accepted, and
  stays one while it has rules. Only the files directly in it count, not those in its subdirectories (a zip is not
  extracted).
- **Learning.** From history only: the moves and renames the register keeps, on this device (an offer is never
  shared, only a rule accepted). `file_date` is the anchor proving which part of a name is a date; the date's format
  is learned per rule (separators, a 2- or 4-digit year, month names), and a reading that stays ambiguous
  (`03.04.2026`, day first or month first, in every example) files a file only while its readings agree. The parts of
  a name are literal by default; the person marks a part "changes each time", and names it, when accepting (see
  Editing), and a file filed by hand that a rule of its inbox nearly matches offers to amend that rule (see A similar
  rule). Templates are shown, never a regular expression.
  - **An example** is a file whose first path was directly in a directory (first seen after its root's first scan,
    there, not moved in) and that later had another path. What it was filed as is its first path outside that
    directory, or its last name if it never left it. A file of a shape a rule of the inbox already matches (enabled
    or disabled), or an offer declined matches (whatever its case), is no example for an offer.
  - **Its shape.** The date in the name is the one place that reads as the file's `file_date` (three numbers or
    month names between separators, or six or eight digits); a name with no such place, or more than one, has no
    date, and its shape is the name itself. Examples are grouped by their shape, the literal text in any case; the
    date's formats are those every example of the group reads its date by. A month or a day in digits is learned as
    `M` or `D`, one or two digits, so `03.10.2026` and `3.11.2026` are one shape (`{date:D.M.YYYY}`).
  - **When an offer is made.** A shape with a date offers a rule from one example; a shape without one only from two
    (the same name arriving again, `statement.pdf`), since one file filed by hand says nothing about the next.
  - **Its fields**, from the examples: `rename to` and `move to` are what they were filed as, with the date written
    as fields (`2026-10-03` as `{YYYY}-{MM}-{DD}`, when the rule has a date), not set when no example changed it, `?`
    when the examples give no one template. A date field that could be written more than one way (the day the same as
    the month, `10` as `MM` or `M`) is offered with two digits and in the order year, month, day; the person sees the
    offer before accepting it. `file_date` is from the name when the shape has a date, else `?` if an example has
    one. `covers` is `?` if every example has one. The retention is the policy every example has, `?` if they differ
    (or one has a retention of its own), not set if none has one. Each tag every example has is the rule's; a key
    every example has with no value common to all is `key: ?`; a key only some have is left out.
  - **A similar rule.** An offer whose examples differ from an enabled rule of the same inbox in one stretch of words
    only, a rule that would have filed them as they were filed once that stretch is a part, is offered as an
    amendment of that rule instead, or as a new rule for its name, the person's choice:

    ```
    [1/1]  Similar rule . a file arriving in inbox/ . British-Gas-Invoice_2026-12-15.pdf
      You have a similar rule for this file:
        c27   EDF-Invoice_{date}.pdf
          - rename to {YYYY}-{MM}-{DD} EDF Invoice.pdf
          - move to invoices/{YYYY}/
          - file_date from the date in the name
          - retention statements (7y)
          - tags sender:EDF, type:invoice
      Amended to take this file too:
        c27   {1...}-Invoice_{date}.pdf
          - rename to {YYYY}-{MM}-{DD} {1} Invoice.pdf
          - move to invoices/{YYYY}/
          - file_date from the date in the name
          - retention statements (7y)
          - tags sender:?, type:invoice
    ```

    The question is `Amend rule c27 to take this file too, make a new rule for its name, edit, open or decline?
    [a/n/e/o/D]` (`internal/cli/testdata/rules-similar.txt`).

    It is similar when, its name and the rule's `matches` compared word by word (a word as in Editing) from each end,
    what differs is one stretch of words and the separators between them, with no date or part in it, and at least
    one word is the same that is not the extension; then the stretch becomes a part (a word part when both stretches
    are one word, else `...`), and the rule's own text of it a part too in `rename to`, `move to` and the tags'
    values, as when marked in the walk. The amended rule must file every example of the offer as it was filed: the
    same name and directory, and the same retention (or the rule's is `?`). A tag value the examples do not all
    have becomes `KEY: ?`. A rule disabled is never amended; more than one similar rule, and the offer is an
    ordinary one. `a` asks the part's name (Enter keeps the number shown) and amends the rule, an ordinary change, so
    the files it filed keep what they got; `n` makes the offer of a new rule for the name, asked as any offer; `e`
    walks the amended rule first; `o` opens the file; Enter or `d` declines both, as an offer is declined.
  - **The offer** is made by `filo rules apply`, one at a time: `a` adds the rule (with a new ID), `e` walks its fields
    first (then the offer is asked again), `o` opens the most recent example (see Editing), and Enter or `d` declines it, recorded so it is not offered again; the end of input stops the run, and the offers
    left are made again next time. `o` is offered only where the file can be opened. Unattended
    (`-y`), no offer is accepted: they wait for an interactive run. `--dry-run` shows them and asks nothing.
- **A rule's fields.** Each field is worked out (a value or a template), `?` (asked for each file) or not set. The
  offer, from `internal/cli/testdata/rules-apply.txt` (plain form): `matches` is the shape of an incoming file's
  name, `rename to` the template for its new name, `move to` for the directory it moves to, the retention a policy;
  a field not set is left out.

  ```
  [1/2]  New rule . files arriving in inbox/ . learned from 1 file
      matches    Acme Energy Bill {date}.pdf
      rename to  {YYYY}-{MM}-{DD} Acme Energy Bill.pdf
      move to    received/{YYYY}/{MM}/
      file_date  from the date in the name
      retention  statements (7y)
      tags       sender:Acme Energy, type:bill
  ```

  `matches` is always set. `covers` is only `?` or not set, never worked out (see [The dates a file
  covers](covers.md): a cover is never read from a name or set by a rule). The retention is a policy, set when the
  file is filed, so a directory rule at the destination leaves the file alone (the person's choice wins). A tag a
  file must have is a `?` field: its key is asked for each file. A tag's value is a template, so a part of the name
  can be a tag (`sender:{issuer}`).
- **Templates** (`internal/filetemplate`). A template is literal text and parts in braces; `{{` is a literal `{`.
  - In `matches`, `{date}` is the date (at most one), and a part that changes each time is named by the person:
    `{issuer}` is a word (one or more letters or digits, no separator), `{issuer...}` any text (one or more
    characters, separators too). A part's name is letters, digits and `_` (`{1}` is one), each name once, and not
    `date` or a date token (in any case). Two parts (or a part and the date) are never side by side, nor two `...`
    parts with only separators between them, since where one ends would be a guess. The literal text matches
    whatever its case, as a directory rule's pattern does. A name the template still matches in more than one way
    (`{a...} b {c...}.pdf` and `x b y b z.pdf`) is not filed, and is reported.
  - The date's format is kept in the template, `{date:DD.MM.YYYY}`, and shown as `{date}`. Its tokens are `YYYY`,
    `YY` (a year from 2000 to 2099), `MM` and `DD` (two digits), `M` and `D` (one or two, so never next to another
    number), and `Mon` and `Month` (an English month's name, its first three letters or in full, in any case), each
    of the year, month and day once, between separators that are neither letters nor digits. The formats a reading
    left ambiguous are kept together, `{date:DD.MM.YYYY|MM.DD.YYYY}`, and a name is read by each: the date is read
    when the readings that make a date all make the same one (`05.05.2026`; `13.04.2026`, which only one reading
    makes a date). A name that matches but whose readings make no date (`31.02.2026`), or different dates
    (`03.04.2026`), is not filed, and is reported.
  - In `rename to` and `move to`, `{YYYY}`, `{YY}`, `{MM}`, `{M}`, `{DD}`, `{D}`, `{Mon}` and `{Month}` are the
    date's (from the name, or the date asked when `file_date` is `?`), and `{issuer}` copies the part of the name
    that `matches` names so, as it is in the name (separators and case kept; a part with no `...` in these
    templates). A rule uses the date only if it has one: `file_date` from the name needs `{date}` in
    `matches`, and a date token in `rename to` or `move to` needs that or `file_date` `?`. `rename to` makes one
    name; `move to` a directory relative to the root, kept without a trailing `/`; a tag's value is filled the same
    way, and a value a tag cannot have is not given, and is reported. A template that would make an
    empty name, `.`, `..` or a name with a NUL (or, in `rename to`, a `/`) is refused when it is written, or, when
    only the filled parts make it so, the file is not filed.
- **Rule IDs.** Every rule, of both kinds, has a shared ID, shown as its shortest unique prefix of at least 3
  characters, as git shortens a commit (`filo rules set 3f9`). A prefix that has become ambiguous is refused with
  its matches, never guessed. A filing rule's ID is random, made when it is accepted. A directory rule inside a
  synced directory has an ID made from the synced directory's ID, its directory relative to the synced directory and
  its pattern in lower case, so two devices that upgrade give the same rule the same ID; any other directory rule
  gets a random one. Directory rules keep their `--directory` and `--name` flags as well.
- **Commands.** `filo rules apply [DIR]` makes offers from history, files the files in the inboxes, and asks the
  questions that are waiting. It asks first, and takes `-y` (unattended) and `--dry-run`. `filo rules [DIR]` lists
  both kinds of rule: the directory rules by directory, as before, then the filing rules by inbox, each rule with
  its ID. `set`, `remove`, `disable` and `enable`, `copy` and `add` manage them. `disable` and `enable` are a new
  verb pair, for one rule or `--all`, for both kinds: a disabled filing rule offers and files nothing; a disabled
  directory rule sets no policy and counts as absent when a file's rule is looked for; either kind keeps its fields,
  and the files it filed or gave a policy keep what it did. `filo rules` shows a disabled rule as disabled.
  The list, from `internal/cli/testdata/rules-filing.txt` (plain form): the filing rules after the directory
  rules, a group per inbox, each rule with its short ID and its `matches`, then each field that is set, labelled as
  in the offer (`?` for one asked; a field not set is left out); the heading counts both kinds and the inboxes; a
  policy with no value, and an inbox gone from the disk, need attention.

```
$ filo rules
Rules   5 . 1 directory . 3 inboxes . 2 need attention . <root>

  bank
    d70   *Statement*   statements   7y   3 files

Filing rules
  gone                                  [!] no such directory
    436   a.pdf
      - rename to b.pdf
  inbox
    c27   Acme Energy Bill {date}.pdf
      - rename to {YYYY}-{MM}-{DD} Acme Energy Bill.pdf
      - move to received/{YYYY}/{MM}/
      - file_date from the date in the name
      - retention statements (7y)
      - tags sender:Acme Energy, type:bill
    00c   Scan {1}.pdf
      - move to ?
      - file_date ?
      - covers ?
      - retention ?
      - tags sender:?
  scans/inbox
    1b3   IMG_{1}.jpg                   [!] needs a retention
      - move to scans/
      - retention receipts (no value)
```

- **Managing rules** (agreed with the person on 2026-12-12). A rule is named by its ID prefix; a directory rule also
  still by `--directory` and `--name`. None of these commands asks (nothing on disk changes, and the run's snapshot
  keeps the register as it was), so none takes `-y`; each result line names the rule by its short ID, its directory
  (or inbox) and its `matches` (or its pattern), `Done   c27 . inbox . Acme Energy Bill {date}.pdf . disabled`.
  - `add --directory DIR --matches TEMPLATE [FIELDS]` adds a filing rule by hand, checked as an accepted offer is,
    with a new ID. `--directory` is the directory a rule acts on, for either kind (its inbox, for a filing rule; the
    word stays out of the flags, as a directory may not feel like one); `add` tells the kind by the flags only one
    kind takes: `--matches` and the other fields for a filing rule, `--name` for a directory rule. An inbox's `matches` are unique, compared in any case: a second rule of the same `matches` is refused
    (`set` changes the first).
  - The fields, for `add`, `set` and `copy`: `--rename-to TEMPLATE`, `--move-to TEMPLATE`, `--file-date name|?`,
    `--covers ?`, `--retention POLICY|?` (a new policy is created with no value, as for a directory rule),
    `--tag KEY:VALUE` (its value a template, `sender:{issuer}`) or `--tag KEY:?` (repeatable; a bare tag too), and `--untag TAG` as `filo untag` takes it
    (`KEY:` for every tag of the key, `KEY:VALUE` for one, a bare tag; a tag the rule does not have is refused);
    the tags removed first, then those given. `-` as a field's value drops it (`--move-to -`). `set` and `copy` also take
    `--matches TEMPLATE`. The rule as changed is checked as a whole (a `rename to` that uses the date needs
    `{date}` in `matches` or `file_date ?`).
  - `set ID [FIELDS]` changes the fields named. On a directory rule only `--retention` is taken. A change is for
    the files filed from then on: those already filed keep what they got. `set ID` without flags walks the fields
    (see Editing).
  - `copy ID --directory DIR [--matches TEMPLATE] [FIELDS]` adds a copy of a filing rule, with a new ID, to another
    inbox, or to the same inbox with another `matches`, the fields given changed on the copy. `copy OLD NEW` with
    two directories stays the directory rules' copy.
  - `remove ID` removes a rule. For a filing rule, the questions waiting about the files it filed go with it
    (they fill in its fields), and the result says how many; the files it filed keep what they got; the declined
    offers stay, as they are the inbox's, not the rule's.
  - `disable ID` and `enable ID` act on one rule of either kind; `disable --all [DIR]` and `enable --all [DIR]` on
    every rule at DIR and below (the directory rules there and the filing rules of the inboxes there; every rule
    without DIR), DIR before or after `--all`, saying how many rules of each kind they changed. A rule already so
    is not an error: the result says so. An argument that is no rule's ID is refused, saying that `--all DIR` acts
    on the rules under a directory. A disabled rule's waiting questions stay, not asked while it is disabled, and
    the waiting line still counts them.
  - `filo rules` shows a disabled rule with `disabled` on the right, plain: a choice, not something that needs
    attention, so the heading does not count it.
- **Editing.** One walk through the fields, for the offer's `e` and for `filo rules set ID` without flags. First the
  words of `matches` are numbered: a word is a run of letters or of digits, split too where a lower-case letter is
  followed by a capital (`BritishGas` is two); the date, the extension and the parts already there are not numbered.

  ```
      matches    ABC British Gas Invoice {date}.pdf
                 1   2       3   4
  ```

  `Which parts change each time?` takes numbers and ranges (`2-3, 4`), then `Name for "British Gas"` asks each
  part's name (Enter takes the smallest number no part has), and `matches` is shown as marked,
  `ABC {issuer...} {type} {date}.pdf` (`internal/cli/testdata/rules-walk.txt`).

  A number makes a word part, a range a `...` part (its words and what is between them); a range stays within the
  text between the date and other parts. A part already there stays (a part is taken away by `--matches`). The
  text of a part chosen becomes the part in `rename to`, `move to` and the tags' values too, wherever it is whole
  words in them (in any case): `{YYYY}-{MM}-{DD} ABC British Gas Invoice.pdf` is shown as
  `{YYYY}-{MM}-{DD} ABC {issuer} {type}.pdf`. Then each field is shown in turn, `rename to`, `move to`,
  `file_date`, `covers`, the retention, each tag, a field not set too: Enter keeps it; a typed value is checked as it
  is typed, and asked again if refused; `?` makes the field asked; `-` drops it. Then `Add a tag (KEY:VALUE or
  KEY:?)` is asked until Enter. The rule is then checked as a whole (a date in `rename to` needs `{date}` or
  `file_date ?`): if refused, the walk goes round again from the values given. `o` opens the file, at the offer and at
  every question, and the question is asked again (`xdg-open`, not waited on, and only with a display; where nothing can
  be opened, `o` is not offered); for `set ID` the file is the most recent one the rule filed that is still there. A
  file that could run is never handed to `xdg-open`, since its type may be set to run it (Wine for `.exe`, Java for
  `.jar`): one that is text, a script or launcher by its extension (`.sh`, `.py`, `.desktop`, `.bat` and the like) or an
  executable text file, opens in the desktop's text editor (the application set for `text/plain`, started with
  `gio launch`), or its directory where there is none; one that is binary (`.exe`, `.msi`, `.jar`, `.AppImage` and the
  like, or an executable that is not text) opens its directory. `set ID` saves the rule at the end of the walk (the end
  of input before it changes nothing), and without a terminal is refused, its flags named. With flags, `set` changes
  the fields given (`--move-to 'received/{YYYY}/{MM}/'`).
- **Filing.** `filo rules apply` files, after its offers, each file waiting in an inbox: a regular file present
  directly in a directory that has an enabled filing rule, that an enabled rule of that inbox matches, that no rule
  has filed before and that has no question waiting. A file is filed once: the register keeps a `filed` event (with
  the rule's ID) in the run's record, so a rule that leaves a file where it is does not file it again. Filing never
  replaces what the file has: a `file_date`, retention or cover it has already stays, and tags are only added (the
  person's choice wins, as it does over a directory rule). A tag a key's definition will not take (a second value of
  a once key) is not given, and is reported.
  - **One at a time, asked.** Each file is shown with its rule, where it goes and what it gets, then each `?` field
    is asked in turn (`file_date` first, as `rename to` and `move to` may need it; then `covers`, the retention, each
    tag key, `rename to` and `move to`); Enter leaves a field waiting as a question. Then `File it?`: `y` files it,
    `o` opens it (where it can be opened), and Enter or `n` leaves it in the inbox, to be asked again next run (a
    file is never declined for good, as an offer is). An answer is a value, not a template: a date `YYYY-MM-DD`, a
    cover as the CSV writes it, a retention as `filo file set` takes it (a period, `forever`, a date or a policy's
    name), a tag's value, a name, or a directory relative to the root (`.` for the root itself).
  - **Unattended** (`-y`), Filo never prompts. It sets what it can work out (it moves the file if its new name
    and place are known, even with a tag value missing); what is left waits as a question in the register, asked by
    the next interactive run wherever the file is then. A new name or directory that needs the date waits with
    `file_date`, and the file stays in the inbox until it is answered. `--dry-run` shows what each file would get
    and asks nothing; without a terminal and without `-y`, nothing is filed.
  - **The questions waiting** are asked after the filing, one file at a time, wherever the file is now: each field
    as above, Enter keeping it waiting. An answered `file_date` fills the rule's `rename to` and `move to` waiting
    on it (from the name the file arrived with; a file renamed by hand since is left where it is, and the question
    dropped). A file no longer present has its questions dropped. A file whose rule files nothing now (it would file
    outside its synced directory, or its devices disagree on it: see Sharing) is not settled either: it is reported as
    not filed, its questions waiting.
  - **What is not filed**, and reported: a file whose shape matches but whose date cannot be read, or that matches
    in more than one way, or whose new path is refused (taken, hidden, skipped by the scan, a destination on another
    filesystem mounted inside the root, as `filo update` refuses one; moving further is roadmap item 63), or that
    changed since the last scan (a file still arriving is never filed). A file no rule matches stays where it is, an
    ordinary "new, needs a date" file; moving it by hand later is history for a new offer. Filing renames and moves
    the user's files, so the hard rule in `CLAUDE.md` names it; the moves go through `internal/dispose`, as
    `filo update`'s do, and the file's history says it was filed by `filo rules apply`.
- **The waiting line.** The scan and `filo report` show one line per inbox that has a file waiting or a question,
  for example `inbox/: 2 to file, 5 no rule matches, the oldest 41 days; 2 waiting for an answer (filo rules
  apply)`: the files a rule matches and the files none does (the oldest of them by the scan that first saw them),
  and the files with a question waiting about them. `rules apply` ends with the same lines. There is no separate
  ageing setting.
- **A destination moved afterwards.** When every file a rule filed that is still present has moved from where it
  was filed by one change of the start of its directory, `rules apply` offers to change `move to` (y/N), once per
  rule and run, before filing, so new files go to the new place. The start changed is the template's fixed start
  (its literal directories before the first part or date), and the parts stay: `Bills/{YYYY}` whose files went from
  `Bills/2024` and `Bills/2025` to `Archive/Bills/2024` and `Archive/Bills/2025` is offered `Archive/Bills/{YYYY}`.
  Files gone to different places, or a `move to` with no fixed start: nothing is offered. Only files this device
  filed count (the `filed` event is its own; a file another device filed arrives here as a move). `N` is not kept:
  asked again on the next run while the files stay moved. The change is an ordinary edit of the rule, shared as one.
  A destination outside the inbox's synced directory is not offered (see Sharing).
- **Sharing** (see [Sharing decisions between devices](sharing.md)). Everything about a rule is shared: the rule,
  each field as a decision of its own, `disable` and `enable`, declined offers, and the questions waiting, for a rule
  whose inbox is inside a synced directory. The filing itself is not journaled: the device moves the file, the sync
  carries it, and the others pair the move by hash, as a rename by `filo update` travels now.
  - **Inside stays inside** (agreed with the person 2026-12-12). A rule whose inbox is inside a synced directory may
    only file inside that synced directory: on the other devices a move out is a delete, and a rule can run
    unattended. A `move to` whose fixed start (its literal directories before the first part or date) is outside is
    refused when the rule is added or set, and so is an answer to `move to ?` outside it; `?` and no `move to` are
    inside. A rule made before its inbox's directory was marked, with a destination outside, files nothing until its
    `move to` is changed (reported by `rules apply`, flagged in `filo rules`). When the synced directory is the whole
    root, every destination is inside.
  - **This device.** A rule whose inbox is outside every synced directory stays on its device. One whose destination
    is inside a synced directory is marked `this device` in `filo rules` (it files into the synced directory, yet the
    other devices do not have it); one with both outside is not marked, as a directory rule outside is not.
  - **In the journal.** A rule's fields, a directory rule's `disabled` and an inbox's declined offers are lines of a
    new kind, `rule-setting`, with a setting's body and the same replaces: a filing rule's key is its ID and the
    field (`inbox`, the inbox relative to the synced directory's top, a blank one being the rule's removal; `matches`,
    `rename to`, `move to`, `file_date`, `covers`, `retention` (a policy, so the policy is shared, or `?`),
    `disabled`, and one per tag key and folded value); a directory rule's `disabled` is keyed as its rule is, by its
    directory and pattern; a decline by the inbox and the shape. The inbox and `move to` are written relative to the
    synced directory's top (`.` for the top itself), so a device whose root holds the synced directory lower down
    gives them its own start. A removal writes every field blank, so an edit made meanwhile on another device meets
    it as a conflict, not a rule silently gone. A device rebuilds a filing rule from all its fields whenever one
    changes, so two devices changing different fields do not conflict. Only a rule shared (its inbox and
    destination inside the synced directory) is written; a declined offer is never taken back. A rule another
    device adds that this one cannot (its inbox has a rule with the same `matches` already, as two devices
    accepting one offer do) is reported, and each keeps its own. A question waiting is a file
    decision of a new kind, `question`, one per field, its value the rule's ID (blank once answered or dropped),
    finding its file by hash and path as a retention does; answering it on either device clears it on all. Only a
    question of a rule shared there is written, and one whose rule this device does not have yet waits for it.
    Removing a rule writes its questions blank, as answering them does. Two devices disagreeing on one clear it
    when either answered it (the answer given wins); two rules asking it keep this device's question. A build before this one skips both kinds
    (an unknown setting key would be reported on every run).
  - **Conflicts.** A filing rule with a field in conflict files nothing, and is reported (a removal against an edit
    too): flagged `in conflict` in `filo rules` with the fields, and in `rules apply`'s list of files not filed. The
    field keeps this device's value meanwhile (a rule this device does not have yet takes one of the values). `filo
    rules set ID`, with or without a change, writes the whole rule as this device holds it, which settles each of its
    conflicts (and a removal against an edit for the rule kept); `filo rules remove ID` settles them as a removal. A directory rule's `disabled` in conflict is disabled (no
    rule: new files stay undated). Two devices filing one file under the same rule make the same move, and a
    different result is two copies, reported as duplicates. To check once built: Syncthing, with the same move made
    on two devices before they sync.
- **Register (schema version 29).**
  - `rules` (the directory rules) gains `rid`, the rule's shared ID, made by the upgrade for every rule, and
    `disabled`.
  - `filing_rules`: the shared ID, the inbox (root and directory relative to it), `disabled`, when added and changed,
    and one column per field: `matches` (a template, always set); `rename_to` and `move_to` (a template, `?` for
    asked, or NULL for not set); `file_date` (`name`, `?` or NULL); `covers` (`?` or NULL); the retention as a
    policy (its ID, as a directory rule holds one, so `filo retention rename` takes it along and `remove` is refused
    while a rule names it) or asked.
  - `filing_rule_tags`: a rule's tags, each a key and a value (a template), or `?` for a key asked for each file.
  - `filing_questions`: for a file filed with something left to ask, each field waiting, with its rule.
  - `filing_question_changes`: the history of the questions, as `tag_changes` is the tags': the file, the field,
    the rule's ID (blank: answered or dropped) and the command (`journal` for another device's applied here), with
    its publish cursor, so `Publish` writes this device's own to the journal.
  - `filing_declines`: the offers declined in an inbox, by the shape of the name, so they are not offered again.
