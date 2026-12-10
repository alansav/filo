# Bash completion

Agreed 2026-11-20, designed 2026-11-28 (roadmap 36). Tab completes Filo's commands, flags and arguments in bash.

- **Loading it.** `filo completion bash` prints the script and writes nothing. The README and `filo help completion` show two ways: `source
  <(filo completion bash)` in `.bashrc` (always current, run at each shell start), or the output saved once to
  `~/.local/share/bash-completion/completions/filo`, which the `bash-completion` package loads on the first Tab
  (written again after an upgrade that changes commands). Filo never edits `.bashrc` itself (hard rules);
  `scripts/install.sh`, which the person runs, adds the `source` line (see [Language and
  environment](language-and-environment.md), "Build and install"). Bash only
  (zsh can load bash completions); no framework (Cobra would be a dependency and a rewrite of every command's
  parsing).
- **The script stays a few lines.** On Tab it runs a hidden `filo __complete LINE WORD` with the command line up to
  the cursor (`${COMP_LINE:0:COMP_POINT}`, so Filo never has to know whether bash counts the cursor in characters or
  bytes) and the word bash will replace (`$2`), reads the answer with `mapfile` (never through
  word splitting or globbing), and sets `COMPREPLY`. Filo works out the arguments itself, quotes and backslashes
  included, so bash's split of words at `:` and `=` never mangles `sender:Acm`, and the `bash-completion` package is
  not needed. The answer's first line is how bash should treat it: `files` (bash quotes the candidates itself, shows
  only their last part in a list, adds `/` after a directory and a space after a file) or `words` (Filo has quoted
  them, `sender:Acme\ Energy`, or inside a quote already opened, and ends a finished word with a space; a key,
  `sender:`, and a directory, `bills/`, end without one, so typing goes on). A candidate holding a control character
  is left out: it cannot be typed, and would break the line protocol; so is one holding `!` inside an open double
  quote, where an interactive bash expands it as history and no backslash stops it. An answer with a directory only
  the register knows (missing, or deleted) is in words mode: in files mode bash, not finding it on disk, would end
  it with a space, not its `/`. File names are matched in their case, tags in any case. A path is read with its
  symlinks resolved, as the register keeps paths (a directory deleted since: the part still on disk resolved), and
  written as typed, from `~/` or the current directory even when those are reached through a symlink. `--db=PATH`
  and `-o=PATH` are taken as the shell passes them, with no `~` expanded (none is offered there); `~` offers nothing
  when there is no home directory.
- **The help is the list of flags.** Completion reads `internal/cli/help.go`: each usage line says which subcommand
  takes which flags and arguments (`file set FILE... [flags]` and `file get FILE... --FIELD...` take their command's
  whole flag list), and the placeholder words say what to complete. `TestHelpListsTheRealFlags` captures the flags each command
  really defines (a hook where commands parse their flag set) and fails if a usage line names a flag its command does
  not define, or if a command's flag list is not exactly the flags it defines, so neither completion nor the help can
  drift from the code. (A usage line may name fewer flags than its set holds: `retention`, `rules`, `indexes`, `journal` and `file` share
  one set between subcommands and refuse a flag given to the wrong one with their own message, `-y is for indexes
  remove`.) It found `roots add --workers` missing from the help, now listed.
- **What each argument completes.** Each placeholder word has a default source, with overrides for the subcommands
  that act on something registered; a test checks every placeholder of every usage line has one. Defaults: `DIR`
  directories inside the roots, from disk (and the directories on the way to a root); `FILE` of `file set` and `file get`,
  and `PATH` of `info`, files from the register merged with the disk; `TAG` tags; `POLICY`, `--retention` and the
  `NAME` of `retention set`, `rename`, `remove` and `info` policy names; `NAME` of `triggers set`, `rename`,
  `remove` and `info`, and `--trigger CELL`, trigger names (the cell's plain `NAME` form); `DEVICE` the devices met in journals;
  `-o FILE` and `--db PATH` plain file names; nothing for `N`, `VALUE`, `DATE`, `DATE|PERIOD` (a value of
  either kind), `TEXT`, `PERIOD`, `WHEN` (the dates a file covers; `filo find --covers` offers its words `today`, `open` and
  `none`), `--name PATTERN`,
  `retention add NAME`, `triggers add NAME` and `device name NAME` (a new value). Overrides: `roots add DIR` any directory; `roots set`
  and `remove DIR` the roots; `ROOT` of `roots ignore` and `include` the roots, then `ENTRY` the directories inside
  that root, relative to it, for `ignore`, and the root's ignore list for `include`; `update FILE` and `duplicates apply FILE` `.csv` files (offering synced directories
  first for `indexes add DIR` was dropped on 2026-11-29: bash sorts the candidates itself; `journal add` points to
  `filo indexes add DIR` instead); `indexes remove` and `refresh` directories with an index, and their `--page` that directory's index
  names; `rules set` and `remove` `--directory` directories with rules, then `--name` their patterns; `rules move`
  and `copy` OLD directories with rules, NEW directories inside the roots; `duplicates include PATH` what `filo
  duplicates` lists; `journal remove`, `trust`, `untrust`, `retire` and `restore` DIR the synced directories, `journal
  add` and `ignore` DIR also the journals found by the scans; `retention rename` policy names for both; `tags rename` OLD tags and `key:` in use, NEW tags in use
  (to merge); `tags info` and `set` the keys in use or defined, as `key:`, then for `set` the types and
  `once` and `several`; `tags add` a list key's values that files have and it does not allow yet, `tags remove` a
  list key's allowed values and `key:` for each key whose definition was set; `--duplicates` always, records or counted; `help` the commands. Hidden entries are offered only once
  the typed name starts with `.`, as bash does.
- **Tags.** Matching ignores case, and offers the spelling in use. In two steps: a key completes to `key:`, then that
  key's values in use; bare tags beside the keys; all from the register. `filo tag FILE... TAG...` follows the
  command's rule (a word on disk is a file, the first that is not starts the tags): files on disk and tags while every
  earlier word is a file, only tags after the first tag; files on disk only, since a file not on disk would be read
  as a tag. `untag` offers only the tags the files named have, and `key:` for each of their keys.
- **Read only, and fast.** Every Tab runs `filo __complete`, so it must feel instant (under about 50 ms on a large
  register). It opens the register read only: never upgrades the schema, never creates a database or a directory,
  takes no lock, waits for nothing (WAL lets it read beside a running scan), writes no snapshot; a register that
  cannot be read, or has another schema version, gives completion from the disk alone, never an error. It prints
  nothing on stderr and honours a `--db` typed on the line, then `FILO_DB`. Paths complete one level at a time, as
  bash completes file names, by range queries on the `(root_id, path)` index of current paths, one per entry (not
  `LIKE`: names hold `%` and `_`). Files not present (missing, or deleted by Filo) complete too, from the hundred
  such paths in that directory registered last: no index covers them, so the table is read from its newest row back
  and the read stops there (a benchmark, 120,000 files, 20,000 not present: about 11 ms at the top of the root, 14
  ms deep in it, 1.5 ms of it for the current paths; timed by hand on a throwaway tree of 100,000 files, a whole
  `filo __complete` run, start-up included, takes about 18 ms for a path and 3 ms for a tag). Tags and policies are
  read whole, the tags without the counts `filo tags` shows (`TagsInUse`: those read every file, 95 ms on that tree). No cap on
  matches: bash asks before showing thousands.
