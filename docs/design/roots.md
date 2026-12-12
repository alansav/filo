# Roots
- Roots are registered explicitly and deliberately (`filo roots add DIR`), and stored in the `roots` table as absolute
  paths with symlinks resolved. `filo roots` lists them; `filo roots remove DIR` forgets one (below). Considered on 2026-11-12:
  letting `filo scan DIR` add DIR as a root when it is in none. Rejected, because a root carries settings that every
  later scan relies on, so setting one up should be a deliberate act; a scan of a directory under no root is refused
  with a hint to add it.
- **A root owns its scan settings** (decided 2026-11-12): whether hidden entries are scanned (`include_hidden`),
  given on `filo roots add DIR [--include-hidden]` and changed by `filo roots set DIR [--include-hidden |
  --skip-hidden]`, and its **ignore list** (`ignores`, below), changed one entry at a time by `filo roots ignore` and
  `filo roots include`. Every scan of the root, whole or partial, uses them, so a timer's `filo scan` and a manual
  scan always cover the same files.
- **The ignore list** (2026-11-30, roadmap 48, replacing `--ignore NAME` on `roots add` and `roots set`). One list
  per root, of names and paths the scan skips. An entry **without a `/` is a name skipped anywhere in the root; with
  a `/` it is one path, relative to the root** (a trailing `/` makes a top-level name a path). Both may hold the
  wildcards `*`, `?` and `[...]`, matched one path part at a time (Go's `path.Match`: a `*` never crosses a `/`;
  there is no `**`, since a name already matches at any depth). An entry may name a file or a directory; a directory
  skips everything under it.

  | Entry | Skips |
  |---|---|
  | `bin` | every file or directory named `bin` anywhere in the root |
  | `*.bak` | every name ending `.bak`, anywhere |
  | `Projects/old-vm` | only that directory |
  | `old-vm/` | only `old-vm` at the top of the root |
  | `Projects/*/build` | `build` one level below each directory in `Projects` |
  | `Photos/20[01]?` | `Photos/2000` to `Photos/2019` |

  An entry is refused when it is empty, `.` or `..` (or holds either as a part), starts with `/`, holds a control
  character or a malformed wildcard. An entry may match nothing yet: what appears later
  is skipped. The names that were a root's `--ignore` before became entries in schema 23 (a name has no `/`, so it
  still matches anywhere), with `*`, `?`, `[` and `\` escaped so each still matches only the name it was; one that
  would still be refused (a control character) is matched as that plain name, and `filo roots` lists it.
- **`filo roots ignore ROOT ENTRY [-y] [--dry-run]`** adds an entry. ROOT must be a root. **The registered files the
  entry newly covers are removed from the register**, as `roots remove` forgets a root's files (what goes: the files'
  rows and paths, their events, retentions, file dates, covers, tags, export rows and review history; the directory
  rules on or under a covered directory, and the filing rules and declined offers whose inbox is (see [File
  rules](file-rules.md)); the duplicates decisions about those files: records, and excluded
  directories under a covered one). No file on disk is touched. Files an existing entry already covered were removed
  when that entry was added, so only the new ones count.
  - **It asks only when work would be lost**: a file with a retention, a tag, a cover, or a file date the person set
    (a file date Filo derived comes back at the next scan, so it does not count); a directory rule; a duplicates
    decision; or a synced directory this device would leave. Then a warning block comes first, with each line only
    when it has something, the tags as the 3 with the most files and then how many more, and the question names the
    files:

    ```
    $ filo roots ignore ROOT Projects/old-vm (yes)
    Ignore   Projects/old-vm . <root>

    [!] WARNING: 3 files will be removed from Filo, with your work on them:
        1 with a retention
        2 with tags: vm 2 . big 1
        1 with a file date you set
        This cannot be undone from Filo; the register as it is now is kept as a snapshot.

    Remove 3 files and your work on them from Filo? [y/N]
    Ignored   Projects/old-vm . 3 files removed from Filo . <root>
    ```

    The warning is printed with `-y` too, so a log shows what was lost; `--dry-run` shows it all and stops. With no
    work to lose there is no question: `Ignored   Projects/old-vm · 783 files removed from Filo · <root>`, or no
    count when nothing was registered under it. When the entry covers no registered file but other work (a directory
    rule, a duplicates decision, a synced directory), the warning and the question name that work instead of "0
    files". If the register changed between the warning (or the check that found no work to lose) and the removal so
    that work would now be lost without having been shown, the ignore is refused ("changed since it was shown, run it
    again") and nothing is written.
  - **Overlapping entries are allowed**, with a note naming the other entry: ignoring a directory inside one already
    ignored (to ignore it first, before including the parent again), a parent of an ignored directory, or a path a
    name entry also matches. An entry already in the list, character for character, is `Already in the ignore list`,
    exit 0, nothing written.

    | Existing | Added | Result |
    |---|---|---|
    | `Projects/old-vm` | `Projects/old-vm/sub` | added; note "inside Projects/old-vm, already ignored"; 0 files removed |
    | `Projects/old-vm/sub` | `Projects/old-vm` | added; note "covers Projects/old-vm/sub"; removes the rest of `old-vm` |
    | `bin` | `Projects/x/bin` | added; note "also matched by bin" |
    | `Projects/old-vm` | `Projects/old-vm` | `Already in the ignore list`, nothing written |

  - **A synced directory** the entry covers: this device leaves it, as `filo journal remove` does, and **writes no
    journal line**: another device may not ignore it, and keeps its tags and retentions. The warning has a line for
    it, and it counts as work lost (so it asks). The journals and the mark on disk are left alone.
  - **Refused when the entry covers a tag index's directory** (its `NAME.html` would no longer be under a scanned
    directory), naming the index and `filo indexes remove DIR` to run first, since only that command removes an
    index's pages (hard rules). An entry below an index's directory is allowed: the index loses those files and its
    pages are refreshed by the run, as after any change to the register.
  - Refused also: ROOT not a root (naming the root it is in, if any), and an entry that is not valid (above).
- **`filo roots include ROOT ENTRY`** removes one entry, character for character, without asking: nothing is
  removed, and its files are scanned again from the next scan, **as new files**. The work the ignore removed is not
  brought back; it is only in the snapshot from before the ignore (`filo snapshots restore`, see
  [Register snapshots](register-snapshots.md)). When another entry still covers the path, a note says so ("still
  ignored by Projects"), and the line that its files are scanned again and the `Next` line are left out, since they
  are not. An entry not in the list: `Not in the ignore list`,
  exit 0, nothing written. Otherwise `Next: filo scan ROOT/PATH` for a path entry (`filo scan ROOT` for a name).

  ```
  $ filo roots include ROOT Projects/old-vm
  Included   Projects/old-vm . <root>
    - its files are scanned again from the next scan, as new files
    - work removed by the ignore is only in the snapshot from before it (filo snapshots restore)
  Next: filo scan <root>/Projects/old-vm
  ```

- `filo roots` lists each root's ignore list on its settings line (`ignoring bin, Projects/old-vm`).
- `filo roots add` scans the new root straight away; `--no-scan` only registers it (for example to run the first
  scan later). Ctrl-C during that scan keeps the root and writes nothing from the scan.
- **No aliases.** A new root is refused if it is the same directory as an existing root, by path or by identity
  (device and inode). This catches symlinks and bind mounts (`~` also mounted at `/mnt/home`). It cannot catch the same
  tree mounted back over the network (NFS or SMB to localhost), which has different device and inode numbers.
- **Nesting only across filesystems.** A root may be inside another root (by path or identity) only if the two are on
  different filesystems, for example `~` and a disk mounted at `~/mnt/disk`. A walk never leaves its root's
  filesystem, so no file belongs to two roots.
- **A new root absorbs the roots inside it** (decided 2026-11-11, automatically: no flag, no prompt). Adding `~` when
  `~/Documents` and `~/Pictures` are roots on the same filesystem merges them into `~` in the same transaction: their
  paths get the directory as a prefix (`a.txt` becomes `Documents/a.txt`), their scans become scans of `~` scoped to
  that directory, their event paths are prefixed (except a returned file's `other_path`, which is relative to the root
  named in the event's detail), its rules are prefixed too (a directory rule's directory, a filing rule's inbox and
  its `move to`, a declined offer's inbox), and the old root rows are deleted. Files keep their IDs, so history and keep-until
  dates are kept, and the first scan of `~` finds those files unchanged. Nothing on disk changes. The new root's
  settings apply to everything it absorbs, with one exception: an absorbed root's **path** entries in its ignore list
  are carried over with its directory in front (`old-vm/` of `~/Documents` becomes `Documents/old-vm/`), so they
  still skip the same directories; its **name** entries are not (taken into `~` they would apply far wider than
  meant) and are noted. A carried path entry that would not be valid (the directory's name holds a control character)
  refuses the add, naming the root, rather than dropping the entry. `roots add` says which roots it absorbed, notes any whose settings differed,
  and any that the new root's settings skip (a hidden or ignored directory: their files are then neither verified nor
  marked missing until `filo roots set` or `filo roots include` includes them). Refused instead: absorbing a
  root that cannot be checked now (not reachable or its disk not mounted), since Filo cannot tell whether it is on the
  same filesystem; and the reverse, a directory inside an existing root on the same filesystem, which is already
  covered (the message suggests `filo scan` on it). Roots inside the new one on other filesystems stay roots.
- **Removing a root** (2026-11-29, roadmap 45): `filo roots remove DIR [-y] [--dry-run]` makes Filo forget the root
  as if it had never been added, for a directory added by mistake or no longer wanted. **No file on disk is
  touched**: it is a register change only, so it works on a root that is not mounted. DIR must be a root (a directory
  inside one is refused, naming the root it is in).
  - **What goes**: the root's row and its scans, its files' rows and paths, their events, retentions, file dates,
    covers, tags, export rows and review history, the directory rules under it, and its filing rules (with the
    questions they left waiting) and declined offers. **What stays**: the retention
    policies and tag names (shared by every root; a policy left unused shows in `filo retention`, ready to remove),
    and the duplicates decisions about contents (a content is not a root's).
  - **Synced directories inside it**: this device leaves each one, as `filo journal remove` does, and **writes no
    journal line**: forgetting a root here never removes a tag or a retention on another device. The journals and
    marks on disk are left alone.
  - **Refused while a tag index has pages inside it**: `filo indexes remove DIR` first, since only that command
    removes an index's pages (hard rules), and pages left behind would no longer be kept up to date.
  - **How it asks**: it shows what it will forget, in counts (files, rules, synced directories), and asks. When any
    decision would be lost (a retention, a file date, a cover, a tag), a warning block comes first: what will be
    forgotten, in counts, that it cannot be got back from Filo, and that the register as it was is kept as a
    snapshot, restoring which is the only way back (`filo snapshots restore`, see
    [Register snapshots](register-snapshots.md)). The question names the number of decisions (`Forget ~/Old and its 687
    decisions? [y/N]`), and the warning is printed with `-y` too, so a log shows what was lost. A root with no decision
    gets the counts and the question only, so the warning keeps its weight. `--dry-run` shows it all and stops. The
    run leaves a snapshot, as every run that writes. Decided against: keeping the decisions by content to put back
    when the root is added again (a guess about which file is which), and advising an export first (a CSV's rows
    name file IDs that a root added again does not have, so it would be a record, not a way back).
- Each root records the **mount point it lives under** (`mount_path`): the deepest directory, the root itself or an
  ancestor, on a different device from its parent; NULL when the root is on the filesystem of `/`. A scan is refused
  as **unmounted** if that directory is now on its parent's device, or the root is no longer on it.
  So `/mnt/disk/photos` is protected when `/mnt/disk` is not mounted, even if an empty `photos` directory exists
  underneath.
- An existing root that cannot be reached when a new one is added (an unmounted disk) is checked by path only.
- Paths are stored relative to their root, with `/` separators. `filo scan [DIR]` maps DIR to the deepest root that
  contains it, by path or by identity (so `/mnt/home/docs` is a partial scan of `~` with scope `docs`). DIR must be a
  directory on that root's filesystem. A DIR under no root is refused with a hint to add it, and a DIR the root's
  settings skip (in a hidden directory the root does not scan, or covered by its ignore list) is refused, naming
  `filo roots include` or `filo roots set --include-hidden`, so a scan never registers files the root skips.
- Each scan records its root, its **scope** (a path relative to the root, empty for everything) and the hidden/ignore
  settings it ran with (the root's at the time).
- A file moved from one root to another is linked as a returned file when the old root is scanned first; scanned the
  other way round it is new plus missing (see [Move detection](move-detection.md)). File identity is not tied to a root.
- Location history: each file's paths are stored as intervals (`valid_from_scan`, `valid_to_scan`, NULL = current),
  so the tree at any scan is recorded.
