# Filo

Go CLI that keeps a SQLite register of files, tracks where they live, and drives a review-and-dispose workflow so
files do not pile up forever. Three documents, kept apart:

- `docs/design.md` and `docs/design/`: Filo as it is on `main`, and why. Nothing that is not built. `design.md` is the
  principles and the index of subjects, one file each under `docs/design/`; read it and the subject's files before
  changing behaviour.
- `docs/roadmap.md`: everything not built yet: the priority, the items (with their numbers), ideas, deferred
  improvements, and ideas rejected (with why). A design is worked out here while it is discussed.
- `docs/history.md`: how Filo was built: the build log, replaced decisions, dated notes.

When work on a roadmap item starts, the first commit of its branch moves its design from `roadmap.md` into its subject's
file under `docs/design/` (a new subject gets a new file, listed in `design.md`), in its own commit (see "After writing
code"); a design decision that changes during the work is changed there on the same branch. When the item is complete,
nothing of it is left in `roadmap.md`, and its build notes (dates, slices, review findings, test lists) go to
`history.md`, never into the design. So `roadmap.md` only lists work not done, and the design only what exists.

`history.md` is append-only: a new entry goes at the very end, after "Notes on decisions" (appended with `cat >>`),
dated, and an old one is never rewritten (a correction is a new, dated note). A roadmap item holds its value and
complexity and a few lines of what and why until it is picked; its detailed design is written only then, so the
roadmap stays a list to scan and reorder (an item found holding more is trimmed when it is reviewed).

## Current state

Everything the design describes is built: `docs/design.md` lists the subjects, and `filo help` the commands; the schema
version is `SchemaVersion` in `internal/store/schema.go`. What is next is in `docs/roadmap.md`, Next three.
**`internal/dispose` is the only code allowed to change the user's files**: deleting them only from `filo dispose` and
`filo duplicates apply`, renaming or moving them within their root only from `filo update` (a changed `name` or `directory` cell in the
combined CSV, making the directories a move needs) and `filo rules apply` (filing a file an inbox's rule matches; `TestOnlyDisposeChangesUserFiles` guards it); everything else stays
read-only on them, and nothing overwrites an existing file without asking (only an `-o` output file, and a tag index's
own pages, see the hard rules). Stay inside the current piece of work.

## Hard rules

- Filo must not modify, move, rename, delete or overwrite any file outside its own data directory (or the `--db` path
  given, its companion files and its `<db>.snapshots/` directory) except through `filo dispose` and `filo duplicates apply`; renaming a file, or
  moving it within its root (making the directories it needs), through `filo update`, only after the update has listed
  it and been confirmed (or `-y`), never over an existing file, and never a file that is no longer the one exported
  (see `docs/design/tags.md`, "Renaming a file by its `name` cell"), or through `filo rules apply`, filing a file
  in an inbox by a filing rule the person accepted, after asking file by file (or `-y`), never over an existing
  file, and never a file that changed since the last scan (see `docs/design/file-rules.md`, "Filing"); and the output file named with `-o`: if that
  file exists, Filo asks before replacing it (no terminal: refused; `-y` does not answer it; see `docs/design/lifespan.md`), and the files of a tag index (`NAME.html` and `.NAME/` in a directory given to `filo indexes add`), which
  Filo creates only where nothing exists, replaces or removes only while still exactly what it wrote, or, in a
  synced directory, what a device trusted in that directory's journal (not untrusted or retired) lists in its signed written file (its hash
  matches; anything else is left alone and reported), and removes as a whole only through `filo indexes remove`, which
  shows what it will remove and asks (or `-y`). `internal/tagindex` is the only code that writes or removes them
  (`TestOnlyWriteTouchesTheDisk` guards it); they are Filo's files, not the user's (see `docs/design/tag-index-pages.md`); and the files of a synced directory's `.filo/` (`mark`, `journal.<device-id>`, `status.<device-id>`,
  `written.<device-id>`), also Filo's own: a device writes only its own journal, status and written files, the mark only when marking or when it is lost,
  and another device's journal only through `filo journal restore` (shows and asks, or `-y`), and never deletes one;
  `internal/journal` is the only code that writes them (`TestOnlyJournalWritesSyncedFiles` guards it; see
  `docs/design/sharing.md`). A journal line never deletes, renames or moves a file.
  Anything destructive shows what it will do and asks first (or needs `-y`).
- Treat file names and the register as untrusted input: delete only inside a root (`internal/dispose` checks), and
  print through `internal/view` (its Renderer escapes every text it is given with `view.Escape`, then adds only its
  own colour codes; the two exceptions are `filo find -0`'s raw path list, written by the Renderer and refused when
  stdout is a terminal, and `filo __complete`'s candidates for bash, also written raw by the Renderer, never to a
  terminal and never one holding a control character); stderr only through the CLI's `errorLine` (each line escaped, `filo: ` before it), and the
  progress line. Never write text straight to `os.Stdout` or `os.Stderr` (`TestOutputGoesThroughTheRenderer` guards
  it). Write each line of output with one call (a newline inside a write is escaped, since only a file name puts one
  there).
- In `internal/store`, every write goes through `s.commit(tx)` or `s.exec`, so a run that changes the register gets
  its snapshot (`TestWritesGoThroughTheHelpers` guards it). The one exception is `s.commitRecord(tx)`, used only by a
  scan that found nothing (its record is all it writes, so it takes no snapshot; see `docs/design/register-snapshots.md`).
- Fail safe: a file with missing or ambiguous data is "new, needs a date", never "eligible for deletion". Reaching a
  keep-until date makes a file a candidate that the person confirms, never a trigger. A file is deleted only if it
  can be read and is still exactly the content its retention was set on; one that cannot be read is never deleted.
- Never guess. Duplicates and ambiguous moves are reported, not resolved. A directory that cannot be read must never
  cause its files to be marked missing.
- During development, never run Filo against a real home directory or any path outside the repo or a throwaway test
  tree. Always pass `--db`, and only add roots inside the repo or a throwaway test tree.
- Say clearly when code is untested. Check current library versions and docs instead of relying on memory.
- Do not add a dependency without asking first.
- Commit only as described in "After writing code" below. Never `git push`, amend, rebase, reset or force anything,
  and do not set a git identity. The user reviews the commits and pushes from the host.
- Before changing any file in the repo, check the branch with `git branch --show-current`. If it is `main`, stop and
  ask the user to check out a branch; do not create or switch branches yourself.
- Command names stay plain and easy to remember, at most two words (`filo GROUP VERB`), the same verbs in every
  group: `roots`, `scan`, `report`, `export`, `update`, `dispose`, `duplicates`, `retention`, `triggers`, `rules`, `info`,
  `file`, `find`, `tag`, `tags`, `indexes`, `journal`, `device`, `snapshots` (see `docs/design/commands.md`). No
  themed names. Every command that asks takes `-y`/`--yes` and `--dry-run`. A new command follows the rules in
  `docs/design/commands.md`, "A new command or subcommand follows these rules".

## Commands

You run inside the dev container, so run Go commands directly. (From the host they need the `scripts/dev.sh run`
prefix.) The image is built with Claude Code by default (`scripts/dev.sh build`; `--no-claude` leaves it out, and
`scripts/dev.sh claude` then refuses with how to rebuild).

- Build: `make build` (a static `bin/filo`; `scripts/install.sh` builds it, copies it to `~/.local/bin` and adds the
  completion line to `~/.bashrc`; it is for the user to run on the host, not you)
- Test: `go test ./...` (it also runs the tag index's find page script tests with `node --test`; Node is in the dev
  container, and a container built before Node was added needs a rebuild)
- Vet and lint: `go vet ./...` and `staticcheck ./...`
- Format: `gofmt -l -w .`
- Screenshots of a page: `chromium --headless --screenshot=OUT.png --window-size=W,H file://PAGE` (Chromium is in
  the dev container; a container built before it was added needs a rebuild)
- All four, as every commit passes them: `make check` (gofmt, vet, staticcheck, tests; stops at the first failure)
- Throwaway test tree: `scripts/testtree.sh init DIR` then `scripts/testtree.sh mutate DIR`, with DIR under your own
  home directory (for example `~/FiloTest`) or a temp directory. `mutate` makes a directory and a file unreadable;
  `scripts/testtree.sh unlock DIR` undoes that, and is needed before `rm -rf DIR`
- Example dev run, always with a throwaway database and tree, in a private directory (Filo refuses a database in a
  directory others can write to, such as `/tmp`): `T=$(mktemp -d)`, then `bin/filo --db $T/f.db roots add DIR` (adds
  and scans), `bin/filo --db $T/f.db scan`, `bin/filo --db $T/f.db report`, then
  `bin/filo --db $T/f.db export DIR/notes -o $T/l.csv`, fill in `retention`, `update $T/l.csv` and `dispose`
  (export refuses an existing file, so remove `$T/l.csv` between runs).
  `dispose` really deletes: run it only with a throwaway `--db` whose roots are a throwaway tree

Run `go vet` and the tests before saying a change is done.

## After writing code

One roadmap item per branch (and so per PR), and each PR is a complete, working feature, never part of one: a
large item is built in slices on the one branch, and the PR is opened only when the last slice is done. The user
reads every commit on its own, so a piece of work is committed as a short series of small commits on the current
branch, never on `main`:

1. Commit as you go, lower layers first, each commit with its own tests: the design moved from `docs/roadmap.md` into
   its subject's file under `docs/design/` alone first, then the store and schema, then the internal package(s), then the `internal/view`
   output (before an internal package that renders through it), then the `cmd/filo` wiring and end-to-end tests.
   Before each commit, `gofmt`, `go vet`, `staticcheck` and `go
   test ./...` must all pass, so every commit builds and is green on its own. Each commit is one atomic unit that does
   exactly what its message says; its size comes second (do not split or merge commits to reach a number of lines). Each
   message says what the commit adds and, if part of the work is still to come, what (for example "not called by any
   command yet").
2. One slice per session: when a slice is done, save its stopping point (last commit, what is next) in the item's
   project memory, report the commits, each with a one-line summary, and stop; the user starts a new session for the
   next slice. A design discussion is a session of its own.
3. One review per item, not per slice: after the last slice, in a session of its own, run one code review over the
   whole branch (the `code-review` skill, level `medium`, on `main..HEAD`; it also checks that each query the branch
   adds or changes has its index in `internal/store/schema.go`, created by the upgrade too), fix what it finds, run the
   checks again, and commit the fixes as separate commits, one "Review fixes for <subject>" commit per commit they
   belong to, so each can be read next to what it fixes. One review round only: do not review the fixes again.
4. When the item is complete, after the review fixes, one last commit removes what is left of it from
   `docs/roadmap.md` and adds its build notes (slices, review findings, tests) to `docs/history.md`; it is not
   reviewed. Stop and report the commits, each with a one-line summary.

Stop and ask instead of committing if a check fails and the fix is not obvious, if a finding needs a design decision
or a change to the design, if a finding looks wrong or out of scope, or if anything else is unclear.

## Layout

- `cmd/filo/`: the command-line entry point, kept thin.
- `internal/cli/`: only what a command line needs: arguments and flags, prompting, wiring calls together, handing
  data to `internal/view`, exit codes. The test: if a thick client or a web server replaced the CLI, `internal/cli`
  would be dropped, so any code they would have to copy out of it (a decision, a check against the disk or the
  register, a plan, an order, what to warn about) belongs in an internal package, with its tests there. The reverse
  holds too: no other package names a command or a flag; it returns a `next.Step` for the CLI to word
  (`internal/cli/next.go`; `TestNoHintsOutsideTheCLI` guards it).
- `internal/`: the logic, in small packages (walking, hashing, the store, reconcile, report, retention CSV,
  duplicates CSV, sheet (what spreadsheets do to a CSV), export (writing the `-o` CSVs, and which device a CSV
  given back is from), dispose, view (the terminal output: one Renderer and its
  components; commands hand it data and never format output themselves)). Keep OS-specific code (hidden files,
  inodes, symlinks, path separators, the terminal's width) behind small functions.
- `scripts/`: helper scripts (`dev.sh`, `testtree.sh`).
- `.devcontainer/Containerfile`: the dev container. `docs/design.md` and `docs/design/`: the design as built;
  `docs/roadmap.md`: what is planned; `docs/history.md`: how it was built.

## Conventions

- Idiomatic Go: wrap errors with `%w`, return errors instead of panicking, pass `context.Context` where work can be
  cancelled. User-facing errors are one clear line.
- Say "directory", never "folder" (output, help, docs, comments); only Syncthing's own term stays "a Syncthing
  folder" (see `docs/design/terminal-output.md`).
- Tests are table-driven and use `t.TempDir()`. No test may touch the real home directory.
- One database per device holds all roots. It is created automatically in the user data directory
  (`~/.local/share/filo/filo.db` on Linux); `--db` and `FILO_DB` override it. Roots are added explicitly. One writer at a
  time, and each scan is applied in a single transaction. Every run that writes leaves a snapshot in
  `<db>.snapshots/` (rotated; see `docs/design/register-snapshots.md`), so a throwaway `--db` gets one too.
- Keep the schema changes small and versioned (`meta.schema_version`).
