# Commands and scheduling
- **Plain names, easy to remember**, reviewed as a whole on 2026-11-29 (roadmap 45) so that one command's shape can
  be guessed from another's. No themed names.
  - **At most two words**: `filo COMMAND` or `filo GROUP VERB`, then the arguments. The commands used every day are
    one word and at the top level (`scan`, `export`, `update`, `find`, `dispose`, `info`, `tag`); what is set up once
    or changed rarely sits in a group (`roots`, `retention`, `triggers`, `rules`, `duplicates`, `file`, `tags`,
    `indexes`, `journal`, `device`, `snapshots`).
  - **A group's bare name lists** what it holds (`filo roots`, `filo retention`, `filo journal`); its verbs are the
    same everywhere: `add`, `set`, `remove`, `info` (the details of one), `rename`, `move`, `copy`; a verb that is
    undone has its pair (`tag` and `untag`, `trust` and `untrust`, `disable` and `enable`). `OLD NEW` names what is
    renamed, moved or copied.
  - **The names say what they act on.** `dispose` (not `delete`, which could mean Filo or its register) disposes of
    the files whose retention has run out: the records-management word for the end of a retention, and the name of
    `internal/dispose`; a later way of disposing of files joins it. `retention` (not `policies`, a word other kinds of
    policy could later want) holds the retention policies; `triggers` (not part of `retention`: a file has a trigger
    beside its retention, not as one) holds the events a file is kept until. `info` tells about any path, a file or a directory;
    `file set` and `file get` work on one detail of a file. `journal` (not `synced`, which suggested Filo syncs, nor
    `share`, which suggested a file share) is what Filo sets up in a synced directory. `duplicates export` and
    `duplicates apply` keep the duplicates CSV inside its group; `apply`, since it records `keep` and `always` as
    well as deleting.
  - There is no bare `restore` command, which would read as restoring files: a file restored from a backup comes back
    as a new file, and a register snapshot is restored with `filo snapshots restore` (2026-12-02, roadmap 43), as
    `filo journal restore` restores a journal. "Update" says that only existing files change.
- **Consistent flags** (2026-11-29):
  - **Every command that asks takes `-y`/`--yes` and `--dry-run`**: `--dry-run` shows what the question would show,
    then changes nothing, and needs no terminal, so a script can look first. They are `update`, `dispose`,
    `duplicates apply`, `roots remove`, `retention set` and `rename`, `triggers set`, `rename` and `remove`, `file set`, `tags rename` (when it merges),
    `indexes remove`, `journal add`, `remove`, `trust`, `untrust`, `retire` and `restore`, `device new`,
    `snapshots restore`, and `rules apply`. A
    command that only adds, filling a blank rather than replacing anything, does not ask; of those, `rules add`,
    `move` and `copy` take `--dry-run`, since one rule can date many files. The one question `-y` does not answer
    is replacing an existing `-o` file (see [Lifespan](lifespan.md)).
  - **Every short flag has a long form**: `-y`/`--yes`, `-o`/`--output`, `-0`/`--null` (as `xargs --null`),
    `-r`/`--recursive`.
  - **One meaning per flag**: `--name PATTERN` is always a glob on file names (`find`, `rules`); a tag index's own
    name is `--page NAME`; `--retention` always takes a retention (`file set`, `rules`).
  - **An omitted `[DIR]` means every root** (`scan`, `export`, `find`, `dispose`, `rules`, `journal`,
    `duplicates export`, `indexes refresh`); where every root makes no sense, DIR is required (`indexes add` and
    `remove`, decided 2026-11-29: they used the current directory, so a run from the wrong place put pages there).
  - `filo help` lists the commands by area, in the order they are used: Register (with `snapshots`), The spreadsheet,
    Retention (with `triggers`), Duplicates, Files and tags, Finding (`find` and `indexes`), Synced directories, Shell (`completion`,
    `help`, `version`); related verbs of a group
    share a line (`retention set|rename|remove|info NAME …`), and `filo help COMMAND` gives each in full.
- **A new command or subcommand follows these rules** (2026-11-29, so the commands stay one experience as they
  grow). Each is checked when the command is designed, and a rule that does not fit is changed here first, with why,
  never broken quietly:
  1. **Its name** is a plain word that says what it acts on, never a themed or clever one, and never a word that
     could be read as acting on Filo itself (`delete`) or as something Filo does not do (`sync`).
  2. **Its place**: used every day, one word at the top level; set up once or changed rarely, a verb in the group of
     what it acts on (`roots`, `retention`, `triggers`, `rules`, `duplicates`, `file`, `tags`, `indexes`, `journal`,
     `device`, `snapshots`),
     or a new group of its own when nothing fits. Never more than two words before the arguments. One exception:
     `version` is at the top level although it is not used every day, since it is the name every tool uses and it
     acts on nothing a group holds (see [Version and releases](releases.md)).
  3. **Its verbs** are the ones in use: a bare group name lists; `add`, `set`, `remove`, `info` (one thing's
     details), `rename`, `move`, `copy`; an undo is its pair (`tag`/`untag`, `trust`/`untrust`). A new verb is
     added only for an act none of these names, and then used the same way everywhere.
  4. **Its arguments**: one obvious thing is positional (`DIR`, `FILE`, `NAME`, `OLD NEW`); optional ones come last;
     more than one optional, or one that could later be keyed on something else, is a flag (`rules add --directory
     DIR --name PATTERN --retention POLICY`). An omitted `[DIR]` means every root, or DIR is required.
  5. **Its flags** keep the meaning they have elsewhere (`--name` a glob on file names, `--retention` a retention,
     `--page` an index's page, `-o`/`--output` the file written, `--workers`, `--no-scan`); a short flag has a long
     form; a new flag's name is not one an existing flag uses for something else.
  6. **If it changes or removes anything the person decided, or any file**, it shows what it will do and asks (only
     in a terminal: no terminal and no `-y` changes nothing), and takes `-y`/`--yes` and `--dry-run`. If it only
     adds or fills a blank, it does not ask, and says what it did.
  7. **Its output and help**: it prints through `internal/view`, ends with a `Next:` line when there is an obvious
     next step, and has its usage lines and flags in `internal/cli/help.go` (checked by `TestHelpListsTheRealFlags`),
     a line in the `filo help` overview under its area, and completion for its arguments. Its output has a golden
     file in `internal/cli/testdata`, written by an end-to-end test that shows the command as a `$ filo …` line, and
     any example of it in the design is an excerpt of that golden file (checked by tests, see [Terminal
     output](terminal-output.md), "The design's examples are the app's output").
  8. **Its code is named after it**: the CLI file, functions, tests and golden files carry the command's name
     (`dispose.go`, `TestDispose…`, `dispose-list.txt`), so a renamed command renames them too; the register's own
     words (a policy, a synced directory) stay what they are.
- **Keep flags and options to a minimum** (2026-11-11). Prefer a safe default and clear output over a flag; prefer
  doing the obvious thing and saying what was done over asking.
- **Output cannot act on the terminal** (2026-11-13). File names can hold any byte but `/` and NUL and come from
  anywhere (attachments, files synced from a phone, an altered register). Everything printed goes through one writer
  that shows control characters, escape sequences, invalid UTF-8 and Unicode bidi controls as visible escapes (`\x1b`,
  `\u202e`), so a name cannot erase lines of the list a person confirms before a deletion, set the window title, write
  the clipboard, or read in another order than it is. Filo writes each line with one call, so a newline passes only as
  the last byte of a write: one inside a write can only come from a name and is shown as `\n`, so a name cannot add
  invented lines to that list. Tabs are shown as `\t` and a backslash as `\\`, so an escape cannot be confused with a
  name holding the same text. The Renderer (see [Terminal output](terminal-output.md)) escapes every text it is given
  this way (`view.Escape`) and then adds only its own colour codes; it is the only way to stdout, and stderr has one
  too, `errorLine` (each line escaped, `filo: ` before it), besides the progress line's own control codes. The one
  exception is `filo find -0`, a NUL-separated list of names for a tool, written as they are by the Renderer's raw path
  writer and refused when stdout is a terminal (see [Finding files](finding-files.md)); and the candidates of `filo
  __complete`, for bash, also written raw by the Renderer and never to a terminal, each without a control character (see
  [Bash completion](bash-completion.md)). A test (`TestOutputGoesThroughTheRenderer`) fails on any other write in the
  CLI (see Help and errors). Trailing alignment is dropped from a line, but a space that ends a file name is shown as
  `\x20` (2026-11-16, from the code review), so `report ` and `report` never read the same; and a relative path that
  starts with `~` (a directory named `~` inside a root) is shown as `./~/…`, so it never reads as a path in the home
  directory. The CSV export guards against spreadsheet formulas separately.
- **Prompts only in a terminal** (2026-11-12, replacing "no interactive prompts"). A command asks only where a person
  should look first: `filo dispose`, `filo duplicates apply` and `filo indexes remove` before removing anything;
  `filo roots remove` before forgetting a root, and `filo roots ignore` before removing files that hold work; `filo update` before clearing retentions, removing tags or triggers,
  creating policies or triggers, or renaming or moving files; `filo file set` before replacing a stored value; `filo retention set` and
  `rename` before putting files past their retention or leaving them without a `file_date` to count from; `filo
  triggers set` before firing a trigger, changing its fired date or un-firing it, and `rename` (a merge) and
  `remove`; `filo tags
  rename` before merging two tags; the `journal` commands and `device new` before changing whom this register
  trusts; `filo snapshots restore` before putting a snapshot back as the register; and any command before replacing
  an existing `-o` file. Declining, or having no terminal
  on standard input, is always the safe choice, so Filo still works the same from a script or a timer.
- `filo roots` lists roots (settings, ignore list, mount point, files, size, last scan); `filo roots add DIR
  [--include-hidden] [--no-scan]` registers one and scans it (absorbing any roots inside it on the same filesystem,
  see [Roots](roots.md)); `filo roots set DIR --include-hidden | --skip-hidden` changes whether it scans hidden
  entries; `filo roots ignore ROOT ENTRY [-y] [--dry-run]` adds a name or path to its ignore list, removing the
  registered files it covers, and `filo roots include ROOT ENTRY` removes one (see [Roots](roots.md), "The ignore
  list"); `filo roots remove DIR [-y] [--dry-run]` forgets one (see [Roots](roots.md), "Removing a root").
- `filo scan [DIR] [--workers N] [--allow-empty]` scans DIR, which must be inside a registered root (see
  [Roots](roots.md)), with the root's settings; with no DIR, every root in turn, each in its own transaction. A root
  that fails (for example unmounted) is reported in its place on stdout (see [Terminal output](terminal-output.md), Scan
  and roots) and the others are still scanned. `--workers` is 1–64, default 4.
- `filo report [--top N]`: see [Scan and reconcile](scan-and-reconcile.md).
- `filo export [DIR] -o FILE [--no-scan] [--workers N]` and `filo update FILE [--dry-run] [-y]`: the combined CSV,
  see [Tags](tags.md) and [Lifespan](lifespan.md). Every export scans first unless `--no-scan` is given (see
  [Lifespan](lifespan.md), "A scan first"), with `--workers` as for `filo scan` (refused with `--no-scan`). `update`
  tells the kind from the CSV's header, and refuses a duplicates CSV, which `filo duplicates apply` carries out.
- `filo retention [NAME]`, `add`, `set`, `rename`, `remove`, `info`: see [Named retention
  policies](named-retention-policies.md). `filo triggers`, `add`, `set`, `rename`, `remove`, `info`: see
  [Triggers](triggers.md). `filo rules [DIR]`, `add`, `set`, `remove`, `move`, `copy`, `disable`, `enable`: see [Directory
  rules](directory-rules.md); `filo rules apply [DIR] [-y] [--dry-run]` and the filing rules: see [File
  rules](file-rules.md).
- `filo dispose [DIR] [-y] [--dry-run]`: lists the files past their keep-until date and deletes the ones chosen (see
  [Disposal](disposal.md)).
- `filo duplicates`, `filo duplicates exclude DIR`, `filo duplicates include PATH`: what is not counted as
  duplicates (excluded directories, contents always, sets of records), and undoing it. `filo duplicates export [DIR]
  -o FILE` and `filo duplicates apply FILE.csv [-y] [--dry-run]`: the duplicates CSV (see [Duplicates](duplicates.md)).
- `filo info PATH... [-r] [--history] [--verify]`, `filo file set FILE... [flags]` and `filo file get
  FILE... --FIELD...`: see [Showing and setting a file's details](showing-and-setting.md).
- `filo find [DIR] [--name PATTERN] [--tag TAG]... [--no-tag TAG]... [--covers WHEN|today|open|none] [-0] [--no-scan]
  [--workers N]`: see [Finding
  files](finding-files.md) and [Tags](tags.md).
- `filo tag FILE... TAG...`, `filo untag FILE... TAG...`, `filo tags` and `filo tags rename OLD NEW [-y]
  [--dry-run]`; a key's definition: `filo tags info KEY:`, `filo tags set KEY: date|string|list|once|several`,
  `filo tags add KEY:VALUE` and `filo tags remove KEY:VALUE|KEY:`, which ask nothing, since they never change a tag
  (a change that a value the files have would not fit is refused): see [Tags](tags.md), "Tag key definitions".
- `filo indexes`, `filo indexes add DIR [--page NAME]`, `filo indexes remove DIR [--page NAME] [-y] [--dry-run]` and
  `filo indexes refresh [DIR] [--page NAME]` (no DIR: every index): see [Tag index pages](tag-index-pages.md).
- `filo journal [DIR]`, `filo journal add|remove|ignore DIR`, `filo journal trust|untrust|retire|restore DEVICE DIR`,
  `filo device`, `filo device name NAME` and `filo device new`: see [Sharing decisions between devices](sharing.md).
- `filo snapshots` and `filo snapshots restore [SNAPSHOT] [-y] [--dry-run]`: see [Register
  snapshots](register-snapshots.md), "Restoring".
- `filo completion bash` and `filo help [COMMAND]`.
- `--db PATH` is accepted before or after any command; `FILO_DB` is the fallback, then the default location. Flags may
  come before or after PATH. Built on the standard library's `flag` package (no CLI framework).
- **A path that starts with `~` is refused** (2026-11-11): every DIR and FILE, `-o`, `--db` and `FILO_DB`.
  The shell expands `~` only when it is unquoted, so `"~/Documents"` would otherwise name a directory called `~` in the
  current directory (and `--db "~/f.db"` would create one). Filo does not expand it itself, because a name starting
  with `~` is legal. The one-line error suggests `$HOME/...` (or the full path for `~user`), and `./~...` for a name
  that really starts with `~`. Checked before the database is opened, so nothing is created.
- Output: see [Terminal output](terminal-output.md). Errors are one line,
  `filo: <message>`. Exit codes: 0 success (files that could not be read inside a completed scan are reported but do
  not fail it); 1 an error, or any root that failed in a scan of every root; 2 a usage error.
- A progress line (walking, hashing with files and bytes, writing) is drawn on stderr only when stderr is a terminal,
  so timer and cron logs stay clean. Ctrl-C or SIGTERM cancels a scan; nothing is written and the lock is released.
- Scheduling is left to the system: a systemd user timer running `filo scan` is enough (the README has an example,
  not yet tested). No daemon.
