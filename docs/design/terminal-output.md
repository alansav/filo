# Terminal output
The terminal is treated as a UI: output is built from components, so files, groups, problems and prompts look the
same in every command. The golden files in `internal/cli/testdata` are the reference: the tests compare each
command's output with them. The examples here are excerpts of them.

- **Rich in a terminal, plain when piped.** Colour and symbols (`✓` done, `✗` refused, `!` needs attention, `·` neutral,
  `◆` kept on purpose; green, red, yellow, dim, magenta) only when stdout is a terminal (one whose window size can be
  read, not just any character device) and `NO_COLOR` is unset and `TERM` is not `dumb`. Where the window size cannot be
  read that way (Windows), a terminal stays a terminal for asking and for cutting long lists, but gets no colour, since
  an older console shows colour codes as text. Piped, the words and their order are the same, with ASCII markers
  (`[ok]`, `[refused]`, `[!]`, `-`, `[kept]`) and `.` for the `·` between facts. ANSI codes are written by filo itself:
  no new dependency.
- **"Directory", never "folder"** (decided 2026-11-16): in output, help, docs and comments, matching `DIR` and the
  `directory` CSV column. The one exception is Syncthing's own term, written "a Syncthing folder".
- **One shape for every command**: a heading line (what, how many, where), sections, a result line, then the next
  step ("Nothing has been deleted. Next: filo dispose").
- **Paths.** With one root, the root is shown once in the heading and paths are relative to it. A DIR filter is named
  after it (`~/Documents, under video/`), but paths stay relative to the root, so a file reads the same in every
  listing. With several roots, a sub-heading per root. A duplicate group whose copies span roots shows full paths on
  its lines. The home directory shows as `~`. The last confirmation before a deletion (an item in select mode) shows
  the full path. A list gets a sub-heading per root only when its command says it is ordered by root (the delete
  list, broken symlinks), every row has a root, and some row is outside the heading's root; then every root gets one,
  the heading's too, so no row reads as part of the root above it. The component never guesses the order from the
  rows (it did, and a size-sorted list whose roots happened to sit together read as one ranking per root). Any other
  list (largest files, events) shows a row in the heading's root relative and any other in full. A file with hard
  links is listed once, with its links noted. A row with no path (a file with no current path)
  shows a label in brackets, never something that could read as a file name. A move shows both its paths, each as a
  name. In a duplicate group, a hard link is shown under its copy as the same file, never as another copy.
- **Streams and exit codes.** Refusals and skips are part of the report: stdout, in their section, so a log holds the
  whole story in order. stderr carries only errors that stop the command, one line `filo: <message>`. Exit codes are
  unchanged: 0 nothing went wrong (rows unchanged, groups left alone, declining a prompt, and a file `filo dispose` or `duplicates apply`
  skipped because it changed, all included), 1 an error, a CSV row or group refused, or a file either could
  not read, delete, or tidy up after, 2 a usage error. Output that could not be written (a full disk, a closed pipe)
  makes a command exit 1 with the reason, so a scheduled `filo report > log` that fails is not taken for success.
- **Long lists**, three kinds:
  - *About to be deleted* (the `filo dispose` overview): in a terminal 10 per section, then `… N more`, and the
    question gains `l`, `list every file`, to list everything and ask again without it (`[a/s/l/N]`; a list shown
    whole offers no `l`). If the list was cut, `a` first shows every
    file and asks once more ("Delete these 300 files? [y/N]"), so nothing is deleted that was not on screen just
    before the last question (2026-11-16, from the code review: CLAUDE.md's "anything destructive shows what it will
    do"). Piped, with `-y`, or with no terminal to ask in: always the full list, since the output is then the record
    (and with no question, `l` could not be asked for).
  - *Needs fixing* (refusals, skips): every item; more than 10 with the same reason collapse into one line with the
    count and the line range (a sorted CSV can refuse every row for one reason). Skips that come from no CSV line are
    always listed one by one. A refused duplicates group shows its number in a group column (and its export only
    when the CSV mixes exports), and the paths inside a reason are shown like the columns' (relative to the heading's
    root if they are in it, else in full; decided 2026-12-05, item 25). A reason carries its paths beside its text
    rather than in it: a reason with paths is made from a template that marks each path with `%p` and any other value
    (a policy's name, an error's detail) with `%s` (`the copy kept, %p, changed while this one was being checked`),
    each path a root and a path relative to it, or a path in no root (a symlink's target, as written,
    so it is escaped as a name like any path but never made relative). The template is split when the reason is made, so a value holding
    `%p` is never read as one. `next.Reason` keeps its text whole too (paths in full), for an error or a log; the CLI
    hands the reason to the view as text and path parts (`view.Reason`), and the view shows each path through
    `Path`, the one place lists choose between relative and full, escaped as a name. Text is never searched for a root: rewriting it
    shortened a directory `a ` holding `data/b.txt` under the root `/data` (`/data/a /data/b.txt`) to `a b.txt`, a
    file that is not there. Text that is not a path part is shown as it is, so a path that is not passed as one
    shows in full. Notes (an event's detail, a symlink's target) show full paths: shortening an absolute symlink
    target would make it read as a relative one.
  - *What a confirmation covers* (clears, contents always and sets of records, files now past their retention): the
    first 10 and "and N more", and the prompt offers `l` to list everything before answering (`[y/N/l]`).
- **Width.** A path is never cut, not even with `…`: every path printed is about to be acted on or names something to
  find. Short fixed columns (date, size, marker) come first and the path last; an entry whose path does not fit puts it
  on its own indented line, and the terminal wraps it if needed. Section totals sit at the right edge, one column short
  of it (some consoles wrap as soon as the last column is written). Piped, there is no width: one line per entry. The
  width is read with the standard library's `syscall` behind a small Unix-specific function; 80 columns when it cannot
  be read.
- **Prompts.** The question states the effect with the numbers ("Delete all 14"). The default is capitalised and
  always the safe choice (`[y/N]`, `[a/s/l/N]`); Enter takes it. A word or its first letter, any case. A question
  with more choices than yes and no names each in the sentence, and the key of each is the first letter of its word,
  underlined (`Delete all 14, select one by one, or none? [a/s/N]`, the a, s and n underlined; decided 2026-12-11,
  item 62), so each key is matched to its choice where it is read, while the list at the end stays the one form every
  question shares (a yes/no question keeps only the list: its words are not in the sentence). The question is a
  template that marks each choice's word with `%c`, in the order of the choices (`%c it, give it a new %c, or %c?`,
  the first word capitalised when it starts the sentence), like a reason's `%p`: the Renderer escapes the text and
  adds the underline, never searching the text for a word, and with no colour (`NO_COLOR`, a pipe) the underline goes
  like any other style. A template whose markers do not match its choices, or a word that does not start with its
  key, is a programming error that the tests catch (`view.Ask` panics). A yes/no question is plain text, never read
  as a template, so a name in it (`Replace files.csv?`) is shown as it is. An unrecognised answer asks again with
  the choices. End of input means the safe default; Ctrl-C
  stops as before. Select mode shows `[3/14]`, what the item is and its full path, the choices on one line, and one
  result line after each answer; `q` goes to the summary. Filo asks only when both the question and the answer are in
  a terminal (stdin and stdout): with stdout in a file (`filo dispose > log`) the question could not be seen, so it is
  not asked (2026-11-16, from the code review). Otherwise nothing is recorded or deleted, and one line says so and how
  to go on. Standard input is a terminal only when its window size can be read, as for stdout, so another character
  device is not one: `filo dispose </dev/null` does not ask, and says there is no terminal to ask in. Where the window
  size cannot be read (Windows), any character device is trusted as a terminal.
- **Components** (package `internal/view`). One `Renderer` holds what every component needs: the escaping writer
  (see "Output cannot act on the terminal"), whether this is a terminal, colour, the width, the home directory and
  the roots. The components are its methods: `Heading` and `Outcome` (the title line), `Section` (title, totals at
  the right edge), `Count` (a marker line), `Files` (a `FileList`: rows of date or retention, size, path and note;
  grouped by root; wrapping; `… N more`), `Table`, `Groups` and `HeadedTable`, `Dup` and `Dups` (a `DupGroup`:
  `contract.pdf · 8 MB each` with its keep and delete lines and symlink notes), `Problems` (line, file, reason and
  what to do; repeats collapsed), `Ask` and `Choose` (prompts), `Item` and `ItemPath` (a select-mode item and its
  result), `Paragraph` and `Terms` (help), `PathLines` and `RawPaths` (`filo find`'s lists for a pipe), `Renames` and `Moves`
  (an update's renames and moves), `Completions` (bash completion's answer, written raw, never to a terminal), and
  `Next`. Commands build the
  data and hand it to components; they never format output themselves or decide plain or rich, relative or full
  paths. Each component writes whole lines, one write per line.
- **Hints are the CLI's** (decided 2026-12-05, item 53): what to type next (`run filo scan`, `filo journal lists them`,
  `use --db`, `pass --in-git`) names a command or a flag, and only the command line has those; another front end would
  offer a button. So no package outside `internal/cli` and `internal/view` puts a command or a flag in a message, nor
  one of Filo's own actions in plain words ("export again", "it needs a new retention", "add it as its own root"):
  another front end offers those as buttons too, so they are steps as well, and read the same everywhere (`; export
  again`, never `: export again`). Advice about the data itself (use YYYY-MM-DD, remove the `!`, rename it by hand, give
  more of its ID) is the message's own text. A row refused for more than one reason (a combined CSV's halves) says each
  reason, then its step once. A package says what the next step is as a value of package `internal/next`: a `next.Step`
  (one constant per kind of step, with the one argument some need, such as a path or a policy name), carried by a
  refusal or a skip reason (`next.Reason`: the text, its paths and its step) or by an error (`next.Wrap`, a `next.Error` whose
  message is the error's alone, found again with `errors.As`). The CLI words every step in one table
  (`internal/cli/next.go`), so the output reads as before: `no longer at this path; run filo scan`. What is recorded
  rather than advised stays as it is: an event's detail (`renamed by filo update`) names the command that did it, and
  "this filo" or "not a filo register" name the program, not a step. `TestNoHintsOutsideTheCLI` (`internal/cli`) fails
  on a `filo GROUP`, a `filo %` (a command built with a format verb), an `export again` or a `--flag` in a string
  literal of any other package, outside its tests and the few strings it lists that name a command without being a hint
  (an event's detail, the kind of a CSV).
- **Scope: every command**, help and errors included.
- **The design's examples are the app's output** (2026-12-05), so they cannot drift from it:
  - **Every fenced block under `docs/design/` without a language tag is output**, in every subject file, not only
    this one: its lines appear, in order and contiguous, in one golden file in `internal/cli/testdata` (whichever
    holds them). A `…` line stands for any number of lines; trailing spaces are ignored. A block that is not output
    gets a language tag (the schema is ```` ```sql ````) and is not checked. There is no opt-out for an output
    example: one written while designing, before the output exists, is replaced by an excerpt of its golden file
    once the command is built, so the examples show test data (`<root>`, `a.txt`), not made-up files.
  - **A `$ filo …` line in an example is in the golden file too**, as the test wrote it; where the golden has none
    (the help pages), the prose says which command the example is.
  - **`TestDesignExamplesAreGoldenOutput`** (`internal/cli`) reads `docs/design/*.md` and every golden file, and fails
    with the document, the line and the first line of the example that no golden holds after the lines before it.
  - **`README.md` is held to the same rule**: its output blocks are excerpts of
    `internal/cli/testdata/readme-tour.txt`, written by `TestReadmeTour`, which runs the README's tour in order on an
    invented home directory (`HOME` pointed at it, so paths show as `~/…`, and as `/home/you/…` where Filo prints them
    in full; `FILO_DB` naming the register's default place, so no `--db` is shown). The tour shows invented files, not
    test data; the real time of a scan is shown as 09:30 on the tour's day.
  - **Every command has golden output**: each group and verb listed in `internal/cli/help.go` (the one list of
    commands) appears as a `$ filo GROUP VERB` line in some golden file, and a test fails when one does not. So every
    golden file except the help pages shows each command it runs as a `$ filo …` line, written by its test, and a new
    command cannot skip its golden file (see [Commands](commands.md), rule 7 of a new command). A full run of the
    tests also fails on a golden file that no test compared, so one left behind by a removed test does not count.

Examples, from the golden files (plain form, as when piped; `<root>` is the test's root directory; what the person
typed at a prompt is not echoed):

```
Update   r.csv . export #1 . 4 rows . <root>

  [ok] 2 files given a retention
  [refused] 2 rows refused

Refused: fix these rows in the CSV and run filo update again
  [refused] line 2    retention "2027-02-29" is not a retention: use a period such as 7y, 18m, 6w or 30d (counted from file_date), forever, a date YYYY-MM-DD, or a policy name (letters, digits, - and _) (a spreadsheet may have rewritten it; format the column as text)
  [refused] line 3    notes/old draft.txt: retention 7y needs a file_date to count from

[!] 1 file is now past its retention. Check for a typo, such as 7d for 7y:
    retention   until
    7d          2023-01-08   receipts/2023-01-01 coffee.pdf

Nothing has been deleted. Next: filo dispose
```

```
Duplicates   d.csv . export #1 . 5 groups . <root>

Will delete   2 copies in 1 group . 16 B
    contract.pdf . 8 B each
      keep     a/contract.pdf
      delete   b/contract.pdf
               -> the symlink <root>/link points here and would break
      delete   c/contract.pdf

Will record
  [kept] kept as separate files: terms.pdf (2 copies)
  [kept] content marked always (never a duplicate): LICENSE (3 copies)

Won't touch
  [refused] group 5   line 12   report.pdf: every copy is delete: no copy would be left; to remove this content entirely, give it a past retention
  - 1 group not decided (blank)
```

```
Ready to delete   3 files . 20 B . <root>

Past their retention                                             3 files . 20 B
    until        size
    2025-06-30    5 B   notes/meeting.txt
    2024-12-31   10 B   tax/2017 return.pdf
    2025-09-01    5 B
      video/2015/summer holiday in the south of France with the whole family, day 3.mp4

Delete all 3, select one by one, list them all, or none? [a/s/l/N]
```

```
[1/3]  past its retention . until 2025-06-30 . 5 B
          <root>/notes/meeting.txt
        d delete . r new retention . s skip . q quit  >         [ok] deleted

[2/3]  past its retention . until 2024-12-31 . 10 B
          <root>/tax/2017 return.pdf
        d delete . r new retention . s skip . q quit  >         new retention: forever, YYYY-MM-DD or a policy (a period needs a file_date, which this file has not got); blank to go back  >         [ok] kept until 2030-01-01

[3/3]  past its retention . until 2025-09-01 . 5 B
          <root>/video/2015/summer holiday in the south of France with the whole family, day 3.mp4
        d delete . r new retention . s skip . q quit  >
```

```
Done   deleted 1 file . freed 5 B . removed 1 empty directory

  - 1 file given a new retention
  - 1 file left for later
```


**Scan and roots**:

- **A scan** (examples from `internal/cli/testdata/scan.txt`, plain form) is a heading (scan number, files seen, how
  long, the root or DIR), then one count line per kind of change happened: new, changed, moved and missing are
  information (`·`; missing is usually a file the person deleted), a possible move needs attention (`!`), and files or
  directories that could not be read are `✗` (`2 could not be read: none marked missing`; it covers new files that could
  not be read and files that vanished during the scan, so it says no more than is true of all of them). Nothing found:
  `✓ no changes`, right under the heading, so a clean scan from a timer is two lines. Then the events (`Events   up to
  10 of each kind`), as the report's event rows (same columns and words, relative to the root): the first 10 of each
  kind (`reconcile.SampleSize`; the first, not the latest), and a kind that had more gets one `… N more <kind>` line (no
  command lists all of a scan's events). Directories that failed to list are already error events. A directory on
  another filesystem is shown (`· 1 directory on another filesystem, not scanned`, event word `other filesystem`) but is
  not a change: every scan finds it. `Next: filo report` only when something changed, failed or needs attention. What
  the directory rules did, and the files two rules tie on, are shown as under [Directory rules](directory-rules.md).
- **`filo scan` of every root**: one block per root, each with its own heading, so it reads like a scan of that root
  alone. A root that fails is a block of its own on stdout, right under its heading, in order between the others:
  `✗ not scanned: the root looks unmounted (/mnt/disk is not mounted)` for an unmounted disk, the error's own text
  otherwise. The run then ends with one line on stderr, `filo: 1 root could not be scanned: /mnt/disk/photos`, so a
  timer that keeps only stderr (`filo scan >/dev/null`) still logs it (an exception to "stderr only for errors that
  stop the command"). The exit code stays 1. With more than one
  root, a closing `Done   3 roots · 2 scanned · 1 failed`, and one `Next:` for the whole run (only if a root changed
  or failed), none per block.
- **The progress line** (stderr, only in a terminal): numbers first, the root or DIR last with `~`, `root 2 of 3`
  when scanning every root: `hashing · 1,204 / 52,310 files · 3.0 / 118 GiB · root 2 of 3 · ~/Pictures`. It is cut
  to stderr's width with `…`, the one place a path is cut: the line is transient and never acted on, and a line that
  wraps is not cleared by `\r\x1b[K`. The width is read again at each redraw (the window may be resized during a
  long scan), and is 80 columns where it cannot be read, so the line is always cut. It is drawn only on a terminal
  whose size can be read (not on another character device, as for prompts), and not with `TERM=dumb` or where the
  terminal cannot be checked (Windows): there its control codes would show as text. No colour, percentage or time
  left.
- **`filo roots`** (examples from `internal/cli/testdata/roots.txt`, plain form) and the report's Roots section are one
  renderer: per root its path, files, size and symlinks (left out when there are none); the heading as every heading's,
  the number of roots last (`21 files · 1.4 MB · 2 roots`); its settings, always (`hidden files skipped · ignoring
  build, dist`, without the names always skipped); the mount point; the last scan as the report shows it. No live check
  of whether a root is reachable. No roots: `Roots   none yet` and `Next: filo roots add DIR`.
- **`filo roots add`**: `Root added` with the settings and mount point; the roots it took in in their own section,
  one line each, relative to the new root, `·` when its settings differed and `!` when the new settings skip it; for
  a skipped one, `Next:` gives the exact `filo roots set` command, built from the root's current settings, that would
  scan it again. Then the scan block, or with `--no-scan` `Next: filo scan PATH` (only when no `roots set` was
  suggested: one next step, and a scan follows that anyway). Ctrl-C during that first scan is
  one line on stderr: the root is added, nothing from the scan was written, and the `filo scan PATH` to run.
- **`filo roots set`**: `Settings changed` with `was` and `now` on two aligned lines, then what the change does:
  `!` with how many registered files and symlinks the new settings skip (neither checked nor marked missing; counted
  before the settings are written, so a failure changes nothing), `·` when the next scan will add files (hidden files
  as new files, each needing a retention); `Next: filo scan PATH`. Unchanged: `Settings unchanged` and the settings,
  no next step, and nothing written (so no snapshot rotates a useful one away).
- **Paths in a `Next:` line** are in full, never `~` (a quoted `~` is refused), and single-quoted when they hold
  anything but letters, digits and `/._-`, so the line can be pasted into a shell.

```
$ filo scan
Scan #2   4 files seen . <took> . <root>

  - 2 new
  - 1 changed
  - 1 moved
  - 13 missing
  [!] 1 possible move, not applied

Events   up to 10 of each kind
    event
    changed         notes/todo.md   content
    moved           docs/contract.txt -> notes/contract-final.txt
    missing         docs/report.txt
    missing         old/f01.txt
    missing         old/f02.txt
    missing         old/f03.txt
    missing         old/f04.txt
    missing         old/f05.txt
    missing         old/f06.txt
    missing         old/f07.txt
    missing         old/f08.txt
    missing         old/f09.txt
    possible move   docs/report.txt -> archive/report.txt   same name, different content
    ... 3 more missing

Next: filo report
```

```
$ filo scan docs
Scan #3   0 files seen . <took> . <root>, under docs/
  [ok] no changes
…
$ filo scan (one root unmounted)
Scan   <work>/disk
  [refused] not scanned: the root looks unmounted (<work>/disk is not mounted)

Scan #5   4 files seen . <took> . <root>
  [ok] no changes

Done   2 roots . 1 scanned . 1 failed
Next: filo report
```

```
$ filo roots
Roots   5 files . 17 B . 2 roots

  <work>/disk   0 files . 0 B
    hidden files skipped
    on the filesystem mounted at <work>/disk
    never scanned
  <root>   5 files . 17 B
    hidden files skipped . ignoring Documents/old/
    last scan #4, <time>, whole root: 4 seen, new 2, changed 0, moved 0, missing 0, errors 0
```

```
$ filo roots add home
Root added   <root>
  - hidden files skipped . ignoring Documents/old/

Took in 4 roots, with their history and retentions
  [!] .config   skipped by these settings: its files are neither checked nor marked missing
  - Documents
  - Pictures   had other settings (hidden files skipped . ignoring raw): these apply now
  - my docs   had other settings (hidden files included): these apply now
Next: filo roots set <root> --include-hidden, to scan .config again

Scan #4   4 files seen . <took> . <root>
  - 2 new

Next: filo report
```

```
$ filo roots set home --skip-hidden (skips more)
Settings changed   <root>
  - was   hidden files included . ignoring Documents/old/
  [ok] now   hidden files skipped . ignoring Documents/old/
  [!] 2 registered files and symlinks are now skipped: neither checked nor marked missing
Next: filo scan <root>
```

**Export** (examples from `internal/cli/testdata/export.txt`, plain form):

- **The scan first**: the scan block exactly as `filo scan` prints it, `Next: filo report` included
  when the scan found something, then the export's block. The export runs whatever the scan found (missing and moved
  files are usually genuine); the person sees it all and decides whether to look. The one place a run shows two
  `Next:` lines: hiding the scan's would hide where its findings are listed.
  With `--no-scan`, no scan block, and a `·` line in the export block: `not scanned first: as of the last scan,
  <when>`.
- **`filo export`**: a heading, `Export #18`: the export number marked as an ID by `#` (the
  one in the CSV's `export` column and `filo update`'s heading; one sequence for every kind of export), then the
  number of files and the place (`~/Documents, under tax/`, as everywhere); count lines of files
  without a retention and with one, and of files tagged and without a tag (`·`); a `!` line when file_dates were
  read from file names, saying they are marked `!` and count only once it is removed; then `Next:` with the forms a
  retention and tags take, the cells that rename or move, and the `filo update` command. The CSV's path appears
  once, in that `Next:` line, in full and quoted when needed (see "Paths in a `Next:` line"), not also on a
  "written to" line. The full explanation stays in `filo help export`. Nothing to export:
  `Export   no files · <place>` (no number is used) and `Nothing exported.` A scan's heading names its
  number the same way, `Scan #2`; an update's heading names the export it reads as a fact, `export #1`. Every
  message that names an export or a scan writes its number the same way (`changed since export #3`, `first seen
  2026-11-12 (scan #3)`, `last scan #4`), so one number never shows in two forms; only the CSV's `export` column
  holds it otherwise, after the device's ID (see [Lifespan](lifespan.md), "An export ID names its device").
- **`filo duplicates export`** has the same shape: `Export #2 (duplicates)`, groups, copies and the
  place; the rules of the `action` column as `·` lines (too long for the `Next:` line); `Next:` with the `filo duplicates apply`
  command (see [Duplicates](duplicates.md), Output). Copies in the heading count every copy in the CSV, also those
  outside DIR (a group comes with all its copies).

```
$ filo export tax
Scan #2   2 files seen . under 0.1 s . <root>, under tax/
  [ok] no changes

Export #1   2 files . <root>, under tax/

  - 2 without a retention, 0 with one
  - 0 tagged, 2 without a tag
  [!] 1 file_date read from the file name, marked !: remove the ! to accept it

Next: fill in retention (7y, 18m, forever or a date) and tags (key:value or a bare value, separated by ;), or correct a name or a directory, then filo update <work>/l.csv

$ filo export empty
Scan #3   0 files seen . under 0.1 s . <root>, under empty/
  [ok] no changes

Export   no files . <root>, under empty/
Nothing exported.
```



```
$ filo duplicates export tax
Scan #5   4 files seen . under 0.1 s . <root>
  [ok] no changes

Export (duplicates)   no groups . <root>, under tax/
Nothing exported.
```

**Help and errors**:

- **Help** (`filo help`, `filo help COMMAND`, `-h`; golden files `testdata/help*.txt`, one per page) goes through the
  Renderer: headings bold in a terminal, plain when piped. Its paragraphs are stored unwrapped and wrapped at word
  boundaries by a `Paragraph` component, to the terminal's width, or 80 columns when piped (so `filo help > file` reads
  well). Commands and flags keep two columns, a description that does not fit wrapping under its own column. The words
  stay as they are, regrouped under `Commands` and `Flags` with a usage line per command (the long report paragraph
  split into sentences). The overview lists the commands under the areas of [Commands and scheduling](commands.md)
  (Register, The spreadsheet, Retention, Duplicates, Files and tags, Finding, Synced directories, Shell), each area a
  bold heading, related verbs of a group on one line. The overview ends with `Next: filo help COMMAND for a command's
  flags and rules`. The help (`internal/cli/help.go`) is the one written list of every command's usage lines and flags:
  a flag added, changed or removed in a command is changed in its help, in the same commit (its usage lines and its flag
  list, with the placeholder word for a flag's value), as are the overview's lines when a command or subcommand changes.
  `TestHelpListsTheRealFlags` fails when a command's flag list differs from the flags it defines (see [Bash
  completion](bash-completion.md), "The help is the list of flags"); the descriptions are kept by hand.
- **Errors and warnings** stay on stderr, plain (no colour, symbols or `~`: they end up in logs and get copied, and a
  full path is unambiguous there), one line each, `filo: <message>` and `filo: warning: <message>`. A usage error is
  one line too, pointing at the command's own help, `filo: roots add takes exactly one DIR (see filo help roots)`;
  exit code 2. An error is always one line: a
  newline in it is escaped like any other, since a file name can hold one and must not forge a second `filo:` line.
  Filo's own errors of several parts (`errors.Join`, as the snapshot warnings) are split by the code that knows the
  parts, a line each. A test runs the error cases and checks each is one line.
- **Two ways out.** stdout only through the Renderer (which escapes every text it is given), and stderr only through
  `errorLine`, which escapes the text with `view.Escape` and writes `filo: <text>` in one write; `rawStderr` is left
  only for the progress line, whose text `view.Fit` escapes. A guard test, like the store's
  `TestWritesGoThroughTheHelpers`, fails if anything else in `internal/cli` writes with `fmt.Fprint*`, `io.WriteString`,
  to `os.Stdout`/`os.Stderr`, or with `Write` or `WriteString` on the streams; the writers allowed are named by receiver
  and name (`env.errorLine`, `progress.draw`), so another function with the same name is not.

`filo help` and `filo help scan` (from `internal/cli/testdata/help.txt` and `help-scan.txt`):

```
filo   keeps a register of your files, where they live, and how long to keep them

Register
  roots                    list roots and their settings
  roots add DIR [flags]    register a directory as a root, then scan it
  roots set DIR [flags]    include or skip a root's hidden files
…

Every command accepts --db PATH (default: $FILO_DB, then the user data
directory).
Next: filo help COMMAND for a command's flags and rules
```

```
filo scan [DIR] [--workers N] [--allow-empty]

  Scans DIR, which must be inside a root (a partial scan), or every root if DIR
  is omitted, with each root's settings (see filo help roots).

Flags
  --workers N              files hashed in parallel, 1-64 (default 4; use 1 on a
                           spinning disk)
  --allow-empty            record an empty scan of a root on a mounted
                           filesystem
```
