# Sharing decisions between devices
Roadmap item 9, designed with the person on 2026-11-28, topic by topic, merging the former 9a (marking synced
directories), 9b (a device ID) and 9c (sharing decisions), and built the same day in seven slices (`history.md`).

A synced directory is on several devices, each with its own register; a decision made on one (a retention, a tag,
a rule) should be known on the others. Sharing the database file itself is rejected: a sync service copies
`filo.db` and its WAL and SHM files separately and not as transactions, so a copy can be stale or corrupt; the
`flock` is local, so writes on two devices between syncs give a conflict copy and one side is silently lost; and
most of the register is per device (root paths, inodes, ctimes, mount points, unreadable flags, scan history). So
each device keeps its own register, and devices exchange **decisions** through one signed, append-only journal per
device in `.filo/` at the top of each synced directory. A device writes only its own journal and reads all of them,
so the sync never makes a conflict copy. Tested on 2026-11-13: a file dated on the laptop, then moved and renamed on
the desktop, kept its retention on the laptop's next scan, because the move was paired by hash.

- **The frame.** Whoever can write into a synced directory can already delete or change its files on every device
  through the sync service. The journal must never let a writer do more than that: a journal line only records; it
  never deletes, renames or moves a file. Deletes are the sync service's business (it deletes, or makes a conflict
  copy); Filo only records that it deleted a file.
- **The device.** Each register gets a device ID (128 random bits, written in lower-case base32), an ed25519 key and
  a name (the hostname, which the person can change), in `meta`, made with the database or by the schema upgrade.
  The device is its register: a restored register is the same device, a reinstall without it is a new device, and a
  register copied to another machine is caught (below). A register restored from a snapshot older than schema 14 has
  no identity, so its upgrade makes a new one: it is a new device, as after a reinstall, and the device it was since
  the upgrade is one of the others (found again when it joins; offered to retire). A register with only part of an
  identity is refused, never completed, since completing it would pair a known ID with a key no other device knows. Every `--db` is its own device. A phone that only syncs
  files has none. See [Register](register.md).
- **The synced directory.** Any directory inside a root, or a root itself, marked by the person. Filo knows it by a
  random ID in its mark, never by its path, so it can sit at a different path on each device (`~/Sync` on one, the
  root `/data/Sync` on another); each register maps the ID to its root and directory, and a root absorbing another
  rewrites that. One synced directory never holds another (refused when marking or joining; reported when found).
  The mark is tool agnostic: Filo reads nothing from a sync service's configuration, and the docs say "synced
  directory", not a product's name. The walk still skips `.filo`, but notes one that holds a mark; a mark not joined
  is reported by every scan until it is joined or ignored. The same ID at two places (a copy of the directory) is
  reported, never guessed, and at most one is joined. A joined directory gone from its place while its ID is found
  once elsewhere (moved) is reported, and nothing is imported or written for it until the person confirms the new
  place. A lost mark is written back from the register. Root settings (hidden files, ignores) stay each device's
  own; decisions about files a device does not scan stay pending, counted, not listed each run.
- **Trust, per journal** (decided 2026-11-29, roadmap 45, replacing trust for every synced directory at once). Every
  line is signed with its device's key. A device is trusted, untrusted or retired **in one synced directory's
  journal**, never everywhere: a directory may be synced to another person's device as well as to the person's own,
  and trusting that device for one directory must not let its decisions, or the devices it vouches for, into
  another. A mark found by a scan is reported automatically, but sharing starts only with a one-time confirmed join,
  which makes clear where the sync comes from: the synced directory, its ID, which device marked it and when, and
  for each device its name, key fingerprint (compared with `filo device` on that device), first and last seen,
  number of decisions, and who vouched for it; joining trusts the devices shown **for that journal only**. A device
  trusted in a journal can vouch for a new one there (a signed `trust` line), so a new device is approved on one of
  the person's devices, not on each; a vouch reaches no other journal.
  - **Untrust.** `filo journal untrust DEVICE DIR` records that the device is not trusted in that journal, on
    purpose: its later lines are refused, its lines accepted before stay (undoing them would be a mass change nobody
    asked for), and it is no longer reported as waiting for a decision. It is a signed line in this device's
    journal, so the person's other devices follow it, as they follow a vouch. A device trusted there only through the
    untrusted device's vouch becomes untrusted too, and is reported, to be trusted again by hand if wanted. `filo
    journal trust` undoes it. The untrusted device is not told to stop: it is still in use, and still writes its
    journal for whoever trusts it.
  - **Retire** is for a device that has gone. Filo cannot know that a device has left (reinstalled, broken): the
    device list shows when each was last seen, and a device is **retired** in a journal by a signed line naming its
    last line; its lines up to there stay valid, anything after is refused, and its journal is never deleted, so a
    device joining later still gets its decisions. A retired device that is still alive sees the line, stops writing
    in that journal, and must join again as a new device.
  - The same trust decides whose tag index pages are this device's own to replace (see [Tag index
    pages](tag-index-pages.md)): a device trusted in the journal of the synced directory the index is in. Accepted risk:
    a compromised trusted device.
  - The person's scenarios, as the test list: (a) two devices of one person: `journal add DIR` on the first, the
    sync copies `.filo/`, `journal add DIR` on the second (joins, trusting the first there), `journal trust DEVICE
    DIR` on the first; (b1) another person's device joins and is trusted on one of the person's devices: the vouch
    carries it to the person's others, in that journal only; (b2) it is never trusted, or untrusted later: its
    decisions are refused, it is not reported again, and it still receives the person's decisions if it trusts
    them.
- **What is shared.** Every decision about a file, directory or content in the synced directory, whatever made it
  (a command, the CSV, a rule, a duplicates CSV); what a device only observes is not (roots and their settings,
  path history, inodes, scans, events, exports, snapshots, review history). Only decisions about files inside the
  synced directory are written, and a journal's decisions apply only to files inside that same synced directory,
  so a hash match can never reach a copy elsewhere.
  - File decisions: a file's date; the dates it covers; its retention or policy; its trigger; each tag added or removed; and what any rule decides
    for each file (both devices deciding the same merges).
  - Rules whose directory is inside the synced directory, relative to its top. A rule on a directory above it is
    shown, and the person is asked, per rule, to copy it to the synced directory's top, move it there, or leave it:
    when the directory is marked or joined, and when such a rule is added later; the question shows a dry run (a
    copied rule outranks rules on the directories between), and no terminal or `-y` leaves it. `filo rules` flags
    such rules. A rule left above still has its per-file outcomes shared. Needs copying or moving one rule into a
    subdirectory, which `rules copy` refuses today.
  - Filing rules (see [File rules](file-rules.md), "Sharing"; item 17b), by a shared ID, for a rule whose inbox is
    inside the synced directory (it may only file inside it): the rule, each field as its own decision, `disable`
    and `enable` (of a directory rule too), declined offers (lines of kind `rule-setting`), and the questions waiting
    for a file (file decisions of kind `question`). The filing itself is not journaled: the move travels as a file's
    move does, paired by hash.
  - Tag key definitions (see [Tags](tags.md), "Tag key definitions"; item 49), by key, with their global effect,
    as a policy: every definition, deduced as well as set, so a synced directory ends up the same on every device.
    Each part is its own thing decided: a key's type, its once or several, each allowed value of a list (two values
    added on two devices merge), and the removal of a set definition. A definition deduced on another device, taken
    in while no file here has the key, is **held**: kept with no file until the journal removes it (or `filo tags
    remove KEY:` here, which is shared), so a device the files have not reached yet still checks the values typed
    there. A conflict has a safe side, as below:
    **devices that disagree on a key's type (deduced or set) make it unknown**, which accepts any value, a cleanup
    for the person (`filo tags info` says which device has which; any `filo tags set` resolves it), not an error;
    once against several is several, nothing to fix, and not counted as a conflict (nor a type set on one device
    and deduced the same on another). **From the journal, a change of definition never touches a
    tag**, as a policy is removed on a device only where nothing uses it: a removal drops the set definition and
    the key is deduced again from its values here (a tag on a file in an unsynced part of the root keeps its key);
    a `set`, or an allowed value removed, changes the definition, and the values here that no longer fit are kept
    and reported. **The same file given two values of a once key on two devices** is a conflict on the file
    (both tags stay, as tags merge): counted by `filo report`, both sides in `filo info`, `tags` in the CSV's
    `conflict` column; a decision that removes one of the values (`filo untag`, the CSV's `tags` cell), or makes
    the key several, resolves it (one device giving both is no conflict, only values that do not fit). The upgrade
    to schema 25 deduces each key on each device and writes the deductions, which disagreement then makes unknown. A
    build before item 49 keeps and skips these lines, as any unknown kind (replaying them later is a deferred
    improvement).
  - Policies, by a shared ID (so a rename is a change of name, not a new policy), with their global effect: a
    policy changed on one device changes it everywhere, its unsynced files included; changing one says where else
    it applies. Removing one is shared, and happens on a device only where nothing uses it.
  - Triggers (see [Triggers](triggers.md), "Sharing"; item 47), as a policy: by a shared ID, every field (the next
    review too), with their global effect, fired on one device fired everywhere; written to a journal only once a
    file in its synced directory uses one. A file's trigger cell is a file decision, matched by hash as a retention
    is. A conflict takes the later end: fired against waiting is waiting, two fired dates the later, two next
    reviews the earlier; `trigger` in the CSV's `conflict` column. A build before item 47 skips these lines, which
    is safe, since a trigger only brings an end forward.
  - The dates a file covers (see [The dates a file covers](covers.md), "Sharing"; item 52): a file decision, matched by hash as
    a date is. A conflict takes the later end, an open end beating any date; `covers` in the CSV's `conflict`
    column. Since a cover can make an end later, which a build that skipped it would get wrong, a `covers` line is
    journal format version 2: a build before item 52 stops reading that journal there ("made by a newer Filo")
    rather than skip it.
  - Duplicates: a content always kept as separate copies, when a copy is inside (global, like a policy); members of
    sets of records inside; excluded directories inside, and one above it as "the whole synced directory is
    excluded".
  - A tag index inside the synced directory: shared (added or removed on any device), and written by every device
    that shares it, each from its own register (see [Tag index pages](tag-index-pages.md), "A tag index in a synced
    directory").
  - Only a change made on this device is written: each setting's value this device last wrote or took in is kept
    (a policy once for all synced directories), so the safe side of a conflict, or a policy taken in from one
    synced directory, is never written back as a decision of its own (it would end the conflict, or carry one
    directory's value into another). Rule patterns compare in any case. At a join, a journal's old policy moves are
    history and are not replayed: what is in effect comes as settings. An exclusion above a synced directory that another device's include cannot undo
    here is reported.
  - Facts, which never conflict: **identity** (the first decision about a file gives it a shared file ID, made from
    the synced directory's ID, the file's content and its path, so two devices deciding about the same file before
    either has read the other give it the same ID; a random one if that ID is another file's already;
    a device's scan journals what it paired for such a file: moved, renamed, edited, returned), renames and moves
    by `filo update`, and deletes by Filo (another device closes the row as "deleted by Filo on laptop" once the
    file is gone there, so a copy restored later is a new file everywhere). Two facts that contradict each other
    are ignored, and each device's own pairing stands.
- **Finding the file.** A file decision names the file's shared ID, content hash H and path P relative to the
  synced directory. The receiving device uses the file the ID is mapped to; the first time, the one file with H at
  P, else the one file with H, else the one with H that was once at P (path history). With none, the decision is
  pending (the sync has not delivered the file yet) and tried again on every run; with several, reported, never
  guessed. A retention needs the hash (an edited file needs a new decision); a tag follows the file through an edit.
  So a file decided on the desktop, then moved or renamed there, gets the decision on the laptop whether the
  journal or the file arrives first.
- **Ordering and conflicts, without clocks.** Each decision lists the decisions it replaces: those in effect on its
  device for that thing when it was made. One that replaces all those in effect wins; otherwise both stay, a
  conflict. Journals arrive in any order, so a decision that replaces one not yet received marks it replaced ahead.
  Equal values merge silently. The things decided are small, so changes to different parts of a file do not
  conflict: a file's date, a file's retention, one tag on one file, a policy, a rule (directory and pattern), a
  content, a set member, an excluded directory, a tag index. **An open conflict never makes anything deletable
  sooner**: the longer retention or policy value applies, a tag stays, a directory stays excluded. A conflict is
  counted by `filo report`, shown with both sides (device, time) by `filo info`, and marked in the combined CSV's
  `conflict` column (blank, or the field in conflict); any new decision about that thing, from any command on any
  device, resolves it. Times are shown, never used to decide.
- **Timing.** Every run imports and applies the journals before it changes anything, so a new decision always
  lists what it replaces; it reads only what is new (an offset and the last line's hash; a mismatch means the
  journal is read and checked again from the start). A Filo started at boot may run before the sync service has
  caught up; everything then fails safe: decisions wait for their files, files wait as "new, needs a date". A line
  saying what a file's content is becomes an **expectation**: when that content is found, the decision applies and
  the content counts as arrived, never as an edit; a file with an open expectation and other content (half
  written, the old version) is arriving, and nothing is applied or written about it. Without an expectation (the
  file arrived before its line, or an edit on this device), an edit fact is written only once the content is the
  same on two scans in a row. Nothing expires: an expectation open more than 7 days is listed by `filo report` as
  waiting, usually a sync problem (a rule excluding the file, a stopped service). A trusted device not seen for 30
  days is warned about by every command that imports; in a terminal Filo asks whether to retire it, saying what
  that means; no, or no terminal, snoozes the question for 30 days on this device; `-y` does not answer it.
  `filo dispose` in a synced directory notes, against each file whose retention another device decided, which device
  and when, and says when each other device was last seen in the synced directories the files are in (what it
  decided since is not known here). The warning about a device not seen is on stderr, so a timer's log keeps it.
  Accepted risks: a delete made on a decision another device has changed but not yet synced; a delete on one
  device racing an edit on another (the sync service's choice).
- **Identity cases.** After a reinstall the device is new: it joins (offered to retire devices not seen for a
  while, such as its old self) and imports everything; only decisions about synced files come back (the rest
  needs a snapshot, 9d). A register restored from a snapshot or backup finds its own journal ahead of it, as does
  one copied to a second machine, and Filo cannot tell which: in a terminal it asks (restored: take the lines in
  and go on; copied: this device needs a new ID); without one, nothing is written to that synced directory and it
  is reported. A register put back with `filo snapshots restore` carries a restored mark for each synced directory,
  so the first sync that reads each takes the lines in without asking (see [Register
  snapshots](register-snapshots.md), "Restoring"). A fork (two different lines with one number) is always a copy: it
  stops and reports. `filo device new` gives a copied register a new ID and key. A device joining later reads every
  journal from the start.
  **Seeding**: marking writes every current decision under the directory into the journal; joining with decisions
  already made imports first, then writes only those that differ (conflicts, counted in the join's summary).
- **Losing a journal.** Every device keeps every line it has accepted, its own and the others', in its register,
  byte for byte, so the register and the journals back each other up. Its own journal missing, cut short or
  altered (a line it did not write) is rewritten from the register, the same bytes and numbers. Another device's
  with a bad signature or a broken chain stops at the last good line, reported, nothing after it applied; a lost
  journal of a device that is gone is written back from the register's copy by `filo journal restore`, its
  signatures still valid. A lost status file is written again on the next run.
- **Files and format.** `.filo/` holds exactly `mark` (the synced directory's ID, the format version, who marked
  it, signed), `journal.<device-id>`, `status.<device-id>` (last seen, and the highest line applied from each
  journal; written whole, at most hourly) and `written.<device-id>` (the files of the tag indexes in the synced
  directory that the device last wrote, with their hashes; written whole when they change; see [Tag index
  pages](tag-index-pages.md), "A tag index in a synced directory"). Anything else there is reported, never read (a
  conflict copy of a journal by name). A journal line is one JSON object, a tab, and the base64 ed25519 signature of
  exactly those bytes (no canonical JSON needed; a tab inside a JSON string is always `\t`). Every line has `v` (the
  format version), `dev`, `seq`, `prev` (the SHA-256 of the previous whole line), `time`, `kind`, then what it is about,
  `replaces` and the value. Line 1 is the device itself (ID, public key, name, created); other kinds besides
  decisions and facts are `name`, `trust` and `retire`. A device's key never changes; a new key is a new device.
  Reading checks a line is at most 64 KiB, its paths relative, `/`-separated, with no `..`, empty or absolute
  parts, valid UTF-8, no control characters, at most 4096 bytes, and its values within the limits the commands
  set. A newer format version stops that journal there ("made by a newer Filo"), as a newer database is refused;
  an unknown kind in a known version is counted and skipped. Writing: the lines are stored in the register in the
  transaction of the decisions they record, then appended to the journal and flushed; a torn append is repaired by
  the next run. `.filo/` is made with mode 0700 and
  its files 0600. Everything there is reached through the directory opened, never by path: a `.filo` that is a
  link or not a directory is refused, and so is a file there that is a link, has other names (hard links) or is
  not a regular file, so a write there can never reach a file of the person's; Filo's own temporary files
  (`.filo-*.tmp`, a file being replaced) are not listed, and a file over 1 GiB is not read. About 200 bytes a line, so 100,000 decisions is about 20 MB. No new dependency: ed25519, SHA-256
  and base64 are in Go's standard library.
- **Silent failure.** `filo report` gains a Synced part: marks found but not joined, devices waiting for a trust
  decision (not those untrusted on purpose), journals
  missing (a sync rule that skips hidden directories shows up whatever the service), conflicts, pending decisions,
  waiting files, devices not seen for 30 days.
- **Commands** (renamed 2026-11-29, roadmap 45: `synced` and `devices` became `journal`, since a journal is what
  Filo sets up in a synced directory; neither `sync`, as Filo never copies files, nor `share`, which reads as a file
  share). `filo device` (this device's ID, name and fingerprint), `filo device name NAME`, `filo device new`: this
  device, not a journal's, since its ID also names every export. `filo journal [DIR]`: the synced directories with a
  journal, the marks found, and each journal's devices (name, short ID, fingerprint, trusted, vouched for, untrusted,
  retired, last seen, lines, whether it has applied this device's latest; this device first, then the others by
  name, by ID only where names are the same), ending with **the next step to take**
  (a mark found and not joined, a device waiting for a decision, a journal not seen from another device), so the
  person sets up sharing by running `filo journal` and doing what it says. `filo journal add DIR` starts a journal
  (marks DIR), or joins one marked on another device with the trust prompt, or confirms a moved one; starting one
  says that the sync service must copy the hidden `.filo/` directory, and either ends with `Next: filo indexes add
  DIR` to browse its files on every device. `filo journal remove DIR` (this device leaves; files and journals
  untouched), `filo journal ignore DIR`. `filo journal trust|untrust|retire|restore DEVICE DIR` (DEVICE a name or
  the start of an ID, refused if ambiguous; DIR a synced directory, and may be left out when the device is in only
  one journal; each shows what it will do and asks, or `-y`, or `--dry-run`). Bash completion covers them and device
  names.
- **Where Filo writes.** One more exception to the hard rule: `.filo/` at the top of a synced directory, Filo's own
  files only, a device writing only its own journal and status file (and the mark when it is lost), another
  device's journal only through `filo journal restore`, all through one package with a guard test.
- **A move out of a synced directory.** A move by the `directory` cell out of a synced directory into an unsynced
  part of its root is a delete on the other devices, so the update's summary notes it (see [Tags](tags.md), moving).
