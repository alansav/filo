# Accepted risks

Limits of Filo as built, accepted on purpose (security review of 2026-11-13). Anyone who can edit the register already
runs as the user and could delete files directly, so an altered register matters through indirect routes (a restored
snapshot, a database in a synced directory, a `--db` from elsewhere). Accepted: a register whose *root* path was altered
to another directory is not detected (the paths below it are checked, and the confirmation list shows absolute paths);
`filo dispose -y` deletes without a person reading the list, which is the point of `-y`; on platforms other than Linux,
and on Linux where no private directory can be had (see [Disposal](disposal.md)), a file swapped in the microseconds
between the last check and the unlink is deleted (anyone able to do that can delete
it directly); SQLite
parses a database before Filo checks it is one of its own (kept small by staying on a current driver); ownership of the
snapshot directory, and of the database's directory, is not checked on non-Unix platforms; and the directories above
the database's directory are not checked (one that others can write to lets them move the database's directory aside
and put another in its place). From the code review of the snapshots: Ctrl-C cannot interrupt
a snapshot being written (milliseconds for a register of a few MB), and every run that writes copies the whole register
(fine at a few MB; a scan that found nothing takes none since 2026-11-21). From the code review of 2026-11-13: a snapshot is renamed
into place after a check that the name is free, and a program not taking Filo's lock could create that name in between
and be overwritten (the directory is private to the user; the no-replace `renameat2` that renames and moves use is
Linux-only, and snapshots do not use it). A directory on the path of a file being deleted, renamed or
moved that is itself moved in the instant between the last look and the call is not caught: the file acted on is
still the one checked, in the directory checked, wherever that has just been moved to (see [Disposal](disposal.md)).
`filo find -0` writes file names unescaped (see [Finding files](finding-files.md)): it is refused when stdout is a
terminal, but a pipe that ends in one (`filo find -0 | cat`) shows the raw names, as `find -print0 | cat` does; a list
of names for `xargs -0` has to be the names. Sharing decisions between devices (2026-11-28): a trusted device that is
compromised can make any decision the person could make on it, in the synced directories it shares (the journal never
deletes, renames or moves a file; deleting still asks on each device); and a device that only syncs files and runs no
Filo is not seen by Filo at all.
