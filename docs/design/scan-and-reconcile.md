# Scan and reconcile

1. Take the lock. Open or create the database. Map the target to its root and scope, and check the root is mounted.
   Load the root's current known entries (current path to file row).
2. Walk the scope. Record size and mtime from the directory listing. Note directories that failed to list. Apply the
   empty-walk guard.
3. Classify by path: new; same path with matching size, mtime, ctime and inode, a hash on record and no unreadable
   flag (unchanged, nothing written; a recorded ctime of 0 is filled in quietly); same path with a different size,
   mtime, ctime or inode, no hash, or the unreadable flag set (candidate: rehash). Symlinks compare target and broken flag. A
   path whose kind changed (file and symlink) counts as the old one gone plus a new one.
4. Hash only what needs it (new files and candidates). A candidate that cannot be hashed (unreadable, or changed while
   it was read) is left untouched and reported as an error, so the next scan tries again; if it could not be opened or
   read, its `unreadable_since_scan` is set unless already set. A new file that cannot be hashed is recorded without a
   hash, and flagged unreadable if it could not be opened or read. A successful hash clears the flag.
5. Same path, same hash: only the mtime moved, so update it quietly. A first hash for a file that never had one is
   also quiet. Same path, different hash: changed, unless step 7 finds another file moved onto the path.
6. Known but not seen, and **covered by this walk** (see [Scan](scan.md)): missing.
7. Pair by hash (rules above), in three passes: files gone in this scan against new files and changed files' new
   content; files displaced by that against the new files left; files gone in earlier scans against the new files
   still left. Files deleted by filo are never paired; a new file with a deleted file's content gets a
   `same_as_deleted` event. Report same-name leftovers as possible moves.
8. Apply in one transaction: close paths of missing and moved files **first**, so a path freed by one rename can be
   reused by another in the same scan; then updates; then open new paths and insert new files; then events; then, in
   the same transaction, the directory rules give a policy to the files in the scope with no retention (see [Directory
   rules](directory-rules.md)).
9. Print a summary: counts plus samples of moved, missing, changed, possible moves and errors, what the rules did, and
   the directories on another filesystem (see [Terminal output](terminal-output.md), Scan and roots).

`filo report` shows, under a heading with the register's totals: each root (as `filo roots` shows it); Retention
(the files needing a retention by status and the directories, to depth 2, holding most of them; the files with a
policy set by rules and the files two rules tie on; how many are kept until a later date, kept forever, with no end (`Next: filo find --covers open`; see [The dates a file covers](covers.md)), waiting
for a trigger and past their retention; the "deleted by filo" line; the policies line; the triggers line, flagging the
triggers due for review, see [Triggers](triggers.md)); the largest files; the duplicate groups with reclaimable
space and the "not counted as duplicates" line; broken symlinks; unreadable files (path and the scan they became
unreadable in); the most recent events; and Register snapshots. `--top N` sets the length of each list (default 10).
Paths are relative to the root, as everywhere (see [Terminal output](terminal-output.md), Paths). A **duplicate group**
is defined under [Duplicates](duplicates.md) ("A group"): copies, not paths, so reclaimable space is size × (copies − 1)
per group.
