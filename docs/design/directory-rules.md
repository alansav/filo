# Directory rules
Setting retention in the CSV is a one-off: a file added later arrives undated and needs a decision. A rule names a
policy for the files under a directory, or only those whose name matches a pattern: "files under
`personal/home/electric` get `bills`", "under `bank`, `*DailyStatement*` gets `daily-statements`". A rule is the person's own
decision, written down ahead of time, so a file dated by it records what is known (principle 4). A rule only sets a
retention: the file becomes a candidate at its date and is deleted only through `filo dispose`, as before (principle
1).

- **Applied automatically** (the person's choice over confirming each time): every scan, also a scheduled one and the
  scan before an export, applies the rules in its own transaction, so the run's snapshot covers it, and says what it set
  (see Output). No `filo rules` command asks either (decided 2026-11-16, replacing a question on `add`): whether 0 or
  1000 files dated is what the person meant, Filo cannot know, so it says how many and does it; `--dry-run` shows what
  it would do first. Dating sets a retention only: nothing is deleted without `filo dispose`, which asks, and the run's
  snapshot holds the register as it was.
- **Which files a rule dates**: a file with no retention at all (no date, no `forever`, no policy, not even a policy
  with no value), and each file only once. The file records the rule that dated it; after that no rule touches it
  again, even if its retention is later cleared in the CSV (the rule never undoes what the person did) or the rule is
  removed (the file keeps its policy). Dating records the content it was set on, stamped with the scan, as `filo
  update` does, so `filo dispose` checks it the same way.

  | the file, under a rule | what the rule does |
  |---|---|
  | new, no retention | gives it the policy |
  | no retention and no `file_date`, the policy a period | gives it the policy; its status is *needs a file_date*, which names the fix |
  | a retention already (a date, `forever`, a policy, also one with no value) | nothing: the person's choice wins |
  | moved in from elsewhere with its retention | nothing: a move keeps the retention |
  | *unreadable*, or the new side of a *possible move* | nothing until resolved: no content to record, and a move may bring its own retention |
  | under a directory the latest scan covering it could not read | nothing: what is there now is not known |
  | a hard link (Filo keeps each as a file of its own, see [Move detection](move-detection.md)) | the rule of its own
  directory, as any file; its other links follow theirs (decided 2026-11-16) |
  | dated by the rule, then its retention cleared in the CSV | stays undated |
  | dated by the rule, then the rule removed or changed | keeps its policy |

- **Matching**: a pattern is a glob on the file's name (not its path), in any case: `*` is any run of characters, `?`
  one character, "contains" is `*X*`. No pattern is `*`, everywhere, and a run of wildcards is kept in one form, its `?`
  first and then one `*` (`**` is `*`, `*?` is `?*`), since two forms of it would tie on every name. A rule covers the
  files at any depth below its directory. For a file, Filo looks at the file's own directory, then each parent up to the
  root: **the first directory with a rule that matches decides**, so the result can be read off the path. Within a
  directory, rules are tried **longest pattern first, counting every character but `*`**: a `?` is one character, so it
  counts (`*` counts 0, `?*` 1, `??*` 2; decided 2026-11-17), and `*` alone is always tried last (the fallback for files
  no other pattern matched); a pattern `a` counts 1. Two matching patterns with the same count are reported, not
  guessed, and the file stays undated. A directory's patterns are unique, in any case (`*statement*` is `*Statement*`).
  Longer is not always more specific (`Daily*`, 5, loses to `*Statement*`, 9, on `DailyStatement.pdf`); the fix is the
  longer pattern meant (`*DailyStatement*`), and `filo rules add --dry-run` shows the files it would date. A pattern is
  refused, each with its own one-line reason, if it has a `/` or a `\` (a pattern is a name, not a path; a `\` is
  usually a Windows path or a shell escape, and a name with one is still matched by `?`), a NUL, is not valid UTF-8, or
  is longer than 255 bytes. Nothing else is checked: a pattern no file can be named (`..`) simply matches nothing, and a
  pattern is never joined into a path.

  With rules on `bank` (`*DailyStatement*` 14 → `daily-statements`, `*Statement*` 9 → `statements`, `*2024*` 4 →
  `tax-2024`, `*bank*` 4 → `banking`, `*` 0 → `financial`) and on `bank/2024` (`*` → `tax-2024`):

  | file | result |
  |---|---|
  | `bank/DailyStatement-03.pdf` | `daily-statements`: the longest match |
  | `bank/QuarterlyStatement-Q1.pdf` | `statements` |
  | `bank/bank-2024.pdf` | not applied, reported: `*2024*` and `*bank*` both count 4 |
  | `bank/letter.pdf`, `bank/old/letter.pdf` | `financial`: `*`, from `bank` for both |
  | `bank/2024/DailyStatement-01.pdf` | `tax-2024`: the nearest directory with a matching rule wins |

- **Changing a rule affects new files only**: files it already set a policy on keep it, and `set` says so ("38 files
  keep the policy it set: the change is for new files"). Moving them is a step of its own: `filo retention rename` for
  every file of a policy, the CSV filtered on the directory for some.
- **Policies and rules**: `filo retention remove` is refused while a rule names the policy ("2 rules use bills:
  filo rules lists them"), as it is while files use it. `filo retention rename` takes the rules with the files: a rename
  keeps them, and a merge points them at the policy moved to.
- **`filo rules`**. DIR is read as in every command (relative to the current directory, `~`
  expanded) and must be a root or inside one. `add`, `set` and `remove` name a rule by flags, `--directory DIR`
  (required), `--name PATTERN` (may be left out, meaning `*`; the same flag and glob as `filo find --name`) and, for
  `add` and `set`, `--retention POLICY` (decided 2026-11-29, replacing `DIR [PATTERN] POLICY`, whose optional middle
  argument made two and three words read alike; a rule keyed on something other than a directory would be a flag of
  its own). A pattern with wildcards or spaces is quoted (`'*Statement*'` or `"*Statement*"`), since the shell
  expands an unquoted one; an argument left over is refused, and every result line shows the pattern as received,
  so a file name the shell put in its place shows (it would usually date no files). `add`, `move` and `copy` take `--dry-run`: they show what they would date (the files,
  cut at ten in a terminal) and change nothing. No command asks, so there is no `-y`.
  - `filo rules [DIR]` lists the rules at DIR and below it, or every rule: by root, by directory (a parent before the
    directories inside it), and within a directory **in the order they are tried**, each with its policy and how many
    files it has dated. It flags a rule whose directory is not on disk (`! bank: no such directory`; the register
    stores no directories, so an empty directory is still one) or cannot be checked (its root not reachable), and the
    files that two rules match equally.
  - `add --directory DIR [--name PATTERN] --retention POLICY` adds the rule and dates the files it decides now, and says how many (and how many need
    a `file_date`, and any file it ties on). A POLICY that does not exist is created with no value, as the CSV does,
    and the result says so. Refused if the directory already has that pattern.
  - `set --directory DIR [--name PATTERN] --retention POLICY` changes the policy of the rule with exactly that pattern (compared as text, in any
    case, never matched as a glob, so `*Statement*` never picks `*DailyStatement*`); a new POLICY is created as for
    `add`. A pattern is never changed: remove the rule and add a new one.
  - `remove --directory DIR [--name PATTERN]` removes the rule with exactly that pattern.
  - `move OLD NEW` and `copy OLD NEW` put the rules at OLD and at the directories below it in the same places under NEW
    (`bank/2024` goes to `banking/2024`); `move` removes them from OLD, `copy` keeps them (`copy bank/2024 bank/2025`
    for a new year). They date the undated files under NEW they now decide, as `add` does. Refused, with nothing merged,
    if NEW or any directory below it already has rules (they are listed: remove them first, or add the rules by hand; a
    move up, `bank/2024` to `bank`, does not count the rules it moves, a copy does); if NEW is OLD or inside it; if OLD
    has no rules at or below it. NEW may be in another root, whose rules they then are. Files dated by a moved rule keep
    their policy and still count as dated by it.
  - No `info`: `--dry-run` and the list cover it.
  - **Rule IDs, `disable` and `enable`** (item 17b, see [File rules](file-rules.md)): every directory rule has a
    shared ID, listed by `filo rules` as its shortest unique prefix of at least 3 characters, and `set`, `remove`,
    `disable` and `enable` take it in place of `--directory` and `--name` (`filo rules disable 3f9`; `set ID`
    takes only `--retention`), and `disable --all [DIR]` and `enable --all [DIR]` act on every rule at DIR and
    below (see [File rules](file-rules.md), "Managing rules"). A disabled
    rule sets no policy and counts as absent when a file's rule is looked for (the next directory up may then
    decide); the files it gave a policy keep it, and `enable` makes it apply again from the next scan.
- **Directories that change**: a rule stores its root and its directory relative to the root, as files do.
  - A directory renamed or removed on disk: its files are moves or missing, as before; the rule stays and is flagged,
    never followed (pairing a directory that went with one that came is a guess, principle 6). `filo rules move`
    fixes it.
  - A directory that cannot be read, or a root not mounted: nothing is applied there; the scan already reports it.
    `add`, `move` and `copy` go by the latest scan covering each directory, and refuse a root that cannot be reached.
  - A root added above an existing one (Roots): the old root's rules get the same prefix as its files, in the same
    transaction.
- **Output** (under the Terminal output rules; from `internal/cli/testdata/rules.txt`, plain form). The list: one root
  in the heading, or a sub-heading per root; each rule with its short ID first (see [File rules](file-rules.md),
  "Rule IDs") and its policy's value, so a policy with no value shows; the flags on the right; then the filing rules.

```
$ filo rules add --directory <root>/bank --name *Statement* --retention statements --dry-run
Dry run   bank . *Statement* -> statements (7y) . policy would be set on 3 files . 3 need a file_date . <root>

    file_date   until
                needs a file_date   bank/2024/DailyStatement-01.pdf
                needs a file_date   bank/DailyStatement-2019-03.pdf
                needs a file_date   bank/QuarterlyStatement-Q1.pdf

Dry run: nothing was changed.

$ filo rules add --directory <root>/bank --name *Statement* --retention statements
Done   bank . *Statement* -> statements (7y) . policy set on 3 files . 3 need a file_date . <root>

Next: filo export <root>/bank -o FILE, fill in file_date, then filo update FILE

$ filo rules add --directory <root>/bank --name *bank* --retention banking
Done   bank . *bank* -> banking . policy set on 1 file . <root>
  - policy banking was created with no value: its files need a retention until it has one

Next: filo retention set banking VALUE
…
$ filo rules
Rules   5 . 3 directories . 4 need attention . <root>

  bank
    d70   *Statement*   statements   7y         3 files
    8c8   *2024*        tax          no value   0 files   [!] needs a retention
    fd3   *bank*        banking      no value    1 file   [!] needs a retention
  bank/2024
    d74   *             tax          no value   0 files   [!] needs a retention
  scans/old                                               [!] no such directory
    820   *             statements   7y         0 files

[!] Not applied   1 file matches 2 rules of bank equally (*2024*, *bank*)
    bank/new-2024-bank.pdf

Next: filo rules add --directory DIR [--name PATTERN] --retention POLICY, filo rules remove --directory DIR [--name PATTERN]

$ filo rules set --directory <root>/bank --name *statement* --retention financial
Done   d70 . bank . *Statement* -> financial (was statements)
  - 3 files keep the policy it set: the change is for new files
  - policy financial was created with no value: its files need a retention until it has one

Next: filo retention set financial VALUE

$ filo rules remove --directory <root>/bank --name *bank*
Removed   fd3 . bank . *bank* -> banking
  - 1 file keeps the policy it set
```

  Refusals are one line each: `bank: no rule *Statment* there (filo rules lists them)`, `bank: already has the rule
  *Statement* (filo rules set changes its policy)`, a root that is not mounted (the store's "is not mounted (root …);
  mount it and retry"), a DIR inside no root, and for the wrong number of arguments the usage, with "quote a pattern
  with * or spaces". The `--dry-run` list is cut at ten in a terminal ("… N more"), all of it when piped, as elsewhere.
  `move` and `copy` say what they did the same way: `Done   moved 2 rules from bank to banking · policy set on 1 file`
  (`testdata/rules-move.txt`).

  **The words** (decided 2026-11-16): a rule does not date a file, it sets the file's policy, and the date follows
  from the policy. Output says "policy set on 212 files", "given a policy by rules", "not given a policy"; never
  "dated by a rule". **A scan** (every scan: `filo scan`, the scan before an export, `roots add`) applies the rules to
  every file in its scope with no retention, not only the new ones, so a file is given its policy once its directory
  can be read again or a tie is fixed. Its summary counts what the rules did and did not do; a section lists each
  rule that set a policy, with the directory, pattern and policy lined up; every tie is listed, every scan, with its
  files and the rules that match them equally, as `filo rules` lists them. A scan the rules did nothing in shows
  none of it (from `internal/cli/testdata/scan-rules.txt`, plain form):

```
$ filo scan (four new files)
Scan #2   11 files seen . <took> . <root>

  - 4 new
  - 3 given a policy by rules
  [!] 1 not given a policy: two rules match it equally

Policies set by rules
    directory                pattern            policy
    bank                     *DailyStatement*   statements   2 files   2 need a file_date
    personal/home/electric   *                  bills         1 file

[!] Not applied   1 file matches 2 rules of bank equally (*2024*, *bank*)
    bank/new-2024-bank.pdf

Next: filo report
```

  **`filo report`**, in its Retention section: how many present files have a policy set by rules, the files no rule
  could give one (each with the rules that tie on it, after "Where most need one" and its next step), and `filo rules
  add --directory DIR --retention POLICY` in the next step (from `testdata/report-rules.txt`):

```
Retention   8 files and symlinks
  - 4 with a policy set by directory rules (filo rules)
…
    Next: filo export [DIR] -o FILE, then filo update FILE, or filo rules add --directory DIR --retention POLICY
  [!] 1 not given a policy: two rules match it equally
    bank/new-2024-bank.pdf   rules of bank: *2024*, *bank*
```
- **Register (schema version 10)**: `rules` (id, root, directory relative to the root, empty for the root itself,
  pattern as typed, its length (column `letters`: every character but `*`; a `?` counted from 2026-11-17), policy, when
  added; the root, directory and lowercased pattern unique); `files.rule_id` (the rule that dated the file, NULL once
  that rule is removed) and `files.rule_dated_utc` (when; set once, and while it is set no rule dates the file again).
  The upgrade only creates the table and the columns. Schema 29 (item 17b) adds `rules.rid`, the shared ID, and
  `rules.disabled`.
- **The scenarios** (the test list):

  | scenario | outcome |
  |---|---|
  | A1 `add` with undated files under DIR; with `--dry-run`; in a terminal or not | added and dated, the count said; nothing changed, the files listed; the same either way |
  | A2 `add` naming a policy that does not exist | created with no value, and said so |
  | A3 `add` a pattern the directory has (`*statement*` after `*Statement*`) | refused |
  | A4 the wrong number of arguments; DIR outside every root | refused |
  | B1 a scan finds a new undated file under a rule | dated; the scan says so |
  | B2 a file with a retention, a policy with no value, or moved in with its retention | untouched |
  | B3 an unreadable file; the new side of a possible move | untouched until resolved |
  | B4 a period policy, the file without a file_date | dated; needs a file_date |
  | B5 dated by a rule, then its retention cleared in the CSV; then the rule removed | stays undated; keeps its policy |
  | C1 two matching patterns of different counts; `*` with another match | the longer one; `*` last |
  | C2 two matching patterns of the same count | not applied, reported by the scan and `filo rules` |
  | C3 a rule in a parent directory; a nearer directory with a matching rule | applies at any depth; the nearer one wins |
  | C4 two hard links in directories with different rules | each dated by its own directory's rule |
  | D1 `set`: files already dated | keep their policy; a line says so |
  | D2 `set` or `remove` with a pattern that is not stored (`*Statement` for `*Statement*`) | refused |
  | D3 `filo retention remove` of a policy a rule names; `filo retention rename` (a rename, a merge) | refused; the rules follow |
  | E1 `move` after a rename, with a rule in a subdirectory | both moved; the flag gone |
  | E2 `copy` to a new directory with undated files | dated, the count said; OLD keeps its rules |
  | E3 NEW or a directory below it has rules; NEW inside OLD; OLD without rules | refused, nothing changed |
  | F1 a rule's directory gone from disk | flagged by `filo rules`, never followed |
  | F2 an unreadable directory under a rule | nothing applied there |
  | F3 a root added above a root with rules | the rules get the prefix |
  | G1 the upgrade from schema 9 | table and columns created, nothing else changes |
