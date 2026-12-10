# Finding files
`filo find` (roadmap item 19). Agreed with the person on 2026-11-21. Finds files in the register by name, to read
in a terminal or to hand to standard tools (`xargs`, `tar`) through a pipe. It covers what the register holds, not
file contents (see `roadmap.md`, Rejected, "Building search"); tags add `--tag` and `--no-tag` (see [Tags](tags.md)), and the dates a file covers `--covers`, with its words `today`, `open` and `none` (see
[The dates a file covers](covers.md)).

- **`filo find [DIR] [--name PATTERN] [-0] [--no-scan] [--workers N]`.** Conditions combine with AND only; an OR is
  two runs. With no `--name`, every file under DIR.
- **`--name`** matches the file's base name, never its directory (that is DIR's job), ignoring case (Unicode case
  folding, so `bill`, `Bill` and `BILL` match alike), and `*`, matching any run of characters, is the only wildcard:
  `?` and `[` occur in real names (`Q1 [draft].xlsx`) and match themselves, as they do in a tag search. A pattern
  with no `*` matches the whole name exactly.

  | `--name` | finds | does not find |
  |---|---|---|
  | `*energy*` | `2026-10-03 Acme Energy Bill.pdf` | `energy/notes.txt` (the directory) |
  | `*.PDF` | `bill.pdf`, `Bill.Pdf` | `bill.pdf.bak` |
  | `Q1 [draft]*` | `Q1 [draft] budget.xlsx` | |
  | `report?.pdf` | only `report?.pdf` | `report1.pdf` |
- **DIR** is one directory, looked up in the register as `filo info` looks a path up (so a directory gone from the
  disk is no error; it just holds no file present now), and searched with everything below it: finding is
  recursive by nature, so there is no `-r`. With no DIR, every root: the point is finding the file wherever it is,
  from wherever the person is, not the current directory as `find(1)` does. One DIR only: a search of two places is
  two runs, as an OR is. A DIR outside every root, a file given as DIR ("is a file: use filo info"), or a symlink
  ("give the directory it points to") is a usage error. A path not on the disk that the register never held a file
  under is an error, as for `filo info` (a review finding, 2026-11-21): a mistyped DIR must not read as a search that
  found nothing.
- **A scan first**, as every export does (see [Lifespan](lifespan.md), "A scan first"), for the same reason: a file
  saved since the last scan is found, and the incremental scan is the "is a scan needed?" check. It scans DIR when one
  is given (its root, when DIR is gone from the disk, so the files it held are found missing), otherwise every root.
  `--no-scan` skips it and lists from the register as it is; `--workers N` is passed to the scan and refused with
  `--no-scan`. In a terminal the scan's block comes first, as before an export (two lines when nothing changed). Piped,
  the scan prints nothing on stdout, so the list stays a list of paths. A root that fails to scan stops the command with
  nothing listed and exit status 1, as an export stops, so a missing disk never gives a list that looks complete: in a
  terminal its block says why, piped one `filo:` line on stderr does. With `--no-scan` in a terminal, one `·` line names
  when the last scan of the place finished, as an export's does. Since a scan that found nothing takes no snapshot (see
  [Register snapshots](register-snapshots.md)), a `find` leaves none unless its scan found something.
- **What is listed**: the regular files the last scan saw at their current paths, each once. Empty files are
  listed, and so are files that could not be read (noted `could not be read`: they are there, and only their hash
  is unknown). A possible move is listed at its new path. A file with hard links is one file: listed once, under one
  of its paths, with its links noted (piped, that one path). Links are the paths in its root with the same inode,
  size and modified time, counted over the whole root, not only DIR; the inode alone is not enough, since one kept
  current in an unreadable directory may have been reused by another file (a review finding, 2026-11-21). Not listed: missing files, files deleted by Filo, and
  symlinks (the file a symlink points to is listed if it is inside a root; broken symlinks are in `filo report`).
- **In a terminal**: a heading (how many files, their size, the search, where), then every match, never cut (the
  person's decision, 2026-11-21: a search shows all it found), through the file list component, ordered by root,
  then by path; with several roots, a sub-heading per root. Columns: modified date and size, then the path. Nothing
  found: the heading and a Next line about the name.

  ```
  $ filo find --name '*energy*'
  Scan #2   6 files seen . under 0.1 s . <root>
    [ok] no changes

  Found   3 files . 37 B . named *energy* . <root>

      modified     size
      2026-10-14   11 B   house/energy performance certificate.pdf
      2026-10-02   14 B   received/2026/09/2026-09-02 Acme Energy Bill.pdf
      2026-10-03   12 B   received/2026/10/2026-10-03 Acme Energy Bill.pdf
  ```
- **Piped**: one absolute path per line, escaped as all output is (see [Commands and scheduling](commands.md), "Output
  cannot act on the terminal"), since a piped list often ends in a terminal (`| less`). Almost every name is unchanged
  by it. A space that ends a name stays a space (not `\x20`, as elsewhere): the line is for a tool, which needs the
  bytes. When escaping changed a name, the list is still written and then one stderr line says so,
  `filo: 1 name was escaped and will not match on disk; use -0`, with exit status 1, so a script does not skip a
  file unnoticed. Nothing found: no output.
- **`-0`**: the absolute paths as they are, byte for byte, each followed by a NUL, which no path can hold, for
  `xargs -0` and `tar --null -T -`. It is **the one output not escaped**: a list of names for a tool must be the
  names. It is refused when stdout is a terminal (a usage error, "-0 writes raw names for a pipe, such as xargs
  -0"), so raw names never go to the screen directly; `filo find -0 | cat` still can (see [Accepted
  risks](accepted-risks.md)).
- **Exit status**: 0 when it searched, matches or none (a script tests for empty output; exit 1 means something
  went wrong, as everywhere in Filo); 1 on an error, a root that failed to scan, or a piped name changed by
  escaping; 2 on a usage error.
- **Read-only on the files**, like every command but `filo dispose`, `filo duplicates apply` and `filo update`'s renames and moves; it writes
  the register only through its scan.
