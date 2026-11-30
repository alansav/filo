# Scan
- Skips hidden entries unless the root includes them, plus noise: `node_modules`, `__pycache__`, `.filo` and the
  root's ignore list (names, paths and wildcards; see [Roots](roots.md), "The ignore list"). No other directory is
  special, so a root holding a .NET project registers its build directories. `filo roots ignore ROOT bin` and `filo
  roots ignore ROOT obj` skip them, and every other file or directory of those names in the root; `filo roots ignore
  ROOT Projects/app/bin` skips only that one.
- **A `.filo-delete-*` directory is reported, never walked** (issue #21), whatever the root's settings: it is the
  private directory a deletion moves a file into (`filo dispose`, `filo duplicates apply`) (see
  [Disposal](disposal.md)), left behind only if the run was interrupted or the file could not be put back. It is an
  error in the scan summary and the report ("left behind by filo dispose …"); the file in it is not recorded (it is not
  the user's file at its path any more, and it would come back as a new file), and nothing under it is covered. Filo
  never moves it back or deletes it: the person does.
- **Never by a path that can be redirected** (security review, issue #14). A walk opens the root, then each
  directory through the one above it (`os.Root`, `openat` with `O_NOFOLLOW`), and lists, `lstat`s and reads symlinks
  through that open directory, so a directory swapped for a symlink while the walk runs cannot lead it outside the
  root. A directory is walked only if the one opened is the directory its `lstat` saw (same device and inode); one
  swapped since, or gone by the time it is opened, is skipped with a problem ("changed while it was being scanned"),
  so nothing under it is covered and none of its files is marked missing; one that cannot be opened (permission
  denied) is a failed listing, the root or scope directory included. A scope is opened the same way, so a symlink on
  it is refused. Only a symlink's broken flag is looked up by path, following the link.
- **One filesystem.** A walk never descends into a directory on a different device from its root; such directories are
  reported once in the summary, not as errors. A directory already visited in the same walk (same device and inode: a
  bind mount of an ancestor, or a loop) is skipped and reported.
- Symlinks are recorded with their target and a broken flag (target missing, or a loop), never followed. `filo report`
  lists the broken ones.
- Only regular files and symlinks are recorded. FIFOs, sockets and devices are skipped silently. A file that vanishes
  between the listing and its lstat is simply not seen.
- **A file can only be marked missing if this scan would have visited it.** Entries outside the scan's scope, entries
  excluded by this scan's hidden setting or ignore list, entries under a directory that failed to list (even partly), on
  another filesystem or revisited, and entries whose lstat failed are left untouched. The walker answers this from what
  it actually did: a path is covered only if every directory from the scope down to its parent was listed, or one of
  them has gone (or is no longer a directory) inside a listed parent that did not skip it.
  This is what makes a scan of just `~/Pictures` safe after a scan of the whole home directory, and a scan after
  `filo roots set` stops including hidden files safe after one that included them.
- **Empty-walk guard, only for roots on a mounted filesystem** (`mount_path` set): if the walk finds no files but the
  register knows files this scan covers, abort and change nothing (the wrong or an empty disk is probably mounted).
  `--allow-empty` records it anyway. For other roots an empty walk is recorded: if the files are gone, they are gone.
- Scans are read-only on user files and safe to run while files are changing. A file caught mid-write appears
  correctly on the next scan.
- Size, mtime, **ctime** and **inode** decide whether a file is rehashed; only new or changed files are hashed. A
  different ctime means the file's metadata changed (permissions, owner, a rewrite that restored its mtime), so it is
  rehashed even when size and mtime match; ctime cannot be set by the user. Where the platform gives no change time
  (Windows), 0 is recorded and ctime is not compared, as with inodes. A different inode
  at the same path means a different file (moved onto the path, or saved by writing a new file and renaming it over
  the old one), even when size and mtime match. Only the inode is stored, never the device number, which can change
  across reboots and remounts; a root never leaves its filesystem anyway. Filesystems whose inode numbers are not
  stable across remounts (FAT/exFAT, some FUSE and network filesystems) make every file a candidate after a remount:
  still correct (the hashes match, so the updates are quiet) but as slow as a first scan. Hashing is parallel with a
  configurable thread count (default 4; use 1 on a spinning disk).
- **Hash: SHA-256** from Go's standard library, stored as lowercase hex (the same text `sha256sum` prints) and
  recorded in `meta.hash_algorithm`; a database with another algorithm is refused. Chosen 2026-11-11 over xxh3-128:
  no dependency, about 2.1 GB/s per core with SHA instructions (measured), so hashing is limited by the disk either
  way, and hashes can be checked by hand.
- Every file is hashed in full. A file is opened without following symlinks (`O_NOFOLLOW`), without blocking on a
  FIFO (`O_NONBLOCK`) and, on Linux, without updating its access time (`O_NOATIME` when Filo owns the file). Only
  regular files are hashed. A scan opens each file's directory through its root (`os.Root`; each worker keeps the
  last one open, since files come in walk order) and the file in it by name, only if it is the regular file `lstat`
  sees there (same device and inode), so a directory swapped for a symlink since the walk cannot lead it to a file
  outside the root, and a symlink swapped in for the file is not followed (issue #14). A directory swapped for a
  symlink to another directory inside the root is followed: the file read there is inside the root, recorded under
  the path walked; the next scan corrects it. If size or mtime changes while the file is read, or fewer bytes are read than its size,
  the hash is discarded and the file is retried on the next scan. The stored size and mtime are the ones the file had
  while it was hashed.
- **Unreadable files are flagged, not dropped.** A file that is listed but cannot be opened or read (permission denied,
  I/O error, or any other unexpected error: the flag only ever holds a file back) gets `files.unreadable_since_scan`,
  the first scan in a row that failed to read it; it stays set across later failing scans and is cleared by the first
  scan that hashes the file again. Its last good hash, size and mtime are kept, so its identity and history survive,
  but the hash is stale while the flag is set. A file that vanished or changed while it was read is not unreadable: it
  is retried as before and the flag is untouched. Losing read access changes the file's ctime, so the next scan notices
  it (see above). Files under a directory that cannot be listed are not flagged: Filo cannot tell what happened to them,
  so they are simply not covered by that scan.
  Decided 2026-11-11.
