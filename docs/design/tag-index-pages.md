# Tag index pages
Roadmap item 38, designed with the person on 2026-11-22. Filo writes HTML pages that list files by tag, to browse
and tap instead of typing searches: a read-only view of the register written out as static pages, far cheaper than
a UI. An index is declared once on a directory (one per role, say) and kept up to date by Filo, so its links are
relative: on any device that syncs the directory, the pages and the files are side by side (a relative link tested
on the person's phone opens the file).

- **`filo indexes add DIR [--page NAME]`** declares an index on DIR (required since 2026-11-29: the current
  directory, its default before, let a run from the wrong place put pages there) and
  writes its pages: `DIR/NAME.html`, and the other pages and `style.css` in `DIR/.NAME/`. NAME is `index` unless
  given; it holds letters, digits, `-` and `_`, and starts with a letter or digit. Refused, with why, and nothing
  created: DIR not a directory in a root, or skipped by the root's settings (hidden, ignored), or `NAME.html` or
  `.NAME` there already (anything at those paths, Filo's or not).

  ```
  $ filo indexes add . --page tags (the root)
  Index added   tags.html . 3 files . 2 tags . 9 pages . <root>
    - its pages are in .tags/; scans skip both
    - 1 file has no tags: it is listed on the page "no tags"

  Next: open <root>/tags.html in a browser
  ```

  ```
  $ filo indexes add received
  filo: <root>/received/index.html exists already: give another name with --page
  ```
- **`filo indexes`** lists them, by root and then path, with their files, tags and when their pages were last
  written; one whose last writing failed is flagged with why.

  ```
  $ filo indexes (one flagged)
  Indexes   2 . 1 needs attention . <root>

    tags.html             3 files   3 tags   written 2026-11-22 12:00
    received/index.html   2 files   3 tags   written 2026-11-22 12:00   [!] not up to date
      [!] received/index.html was changed since Filo wrote it: not replaced

  Next: move aside what is flagged, then filo indexes refresh <root>/received
  ```
- **`filo indexes remove DIR [--page NAME] [-y] [--dry-run]`** stops keeping an index and removes its files, after
  listing them and asking (`-y` answers; `--dry-run` lists and stops; no terminal and no `-y`: refused, as `filo
  dispose` is). A file that is not Filo's
  (below) is left, and so is the directory holding it: the output says so and the exit code is 1, since the person
  needs to look at it. The index is removed from the register either way. When the index's root cannot be reached
  (a drive not mounted, lost or formatted; the person's decision, 2026-11-22), its files cannot be removed: `remove`
  says so, and that should they come back they are no longer Filo's and the next scan registers them, and asks
  `Remove the index anyway, leaving its files? [y/N]` (`-y` answers). An index whose directory is gone from a root
  that is there is removed with nothing more to say: its pages went with it.

  ```
  $ filo indexes remove . --page tags
  Remove index   tags.html . 11 files . <root>

      tags.html
      .tags/      10 files: its pages and style.css
    [!] .tags/notes.txt is not Filo's: it stays, and so does .tags/

  Remove the index and its 11 files? [y/N]
  Done   removed 11 files . .tags/ kept, with the 1 file that is not Filo's
  ```
- **`filo indexes refresh [DIR] [--page NAME]`** (no DIR: every index) renders the pages again even when the data
  is unchanged, and writes those that differ, for example after a page Filo refused to replace was moved aside.
  `remove` and `refresh` given a DIR with more than one index and no `--page` are refused, listing the names.

  ```
  $ filo indexes refresh
  Refreshed   2 indexes . <root>
    - tags.html             up to date
    [ok] received/index.html   1 page written
  ```
- **Scans skip them.** The two paths of each index (`NAME.html` and `.NAME/`) are among the register's own paths,
  which no scan records, whatever the root's hidden setting; not through the root's ignore list, whose names match
  anywhere in the root and would hide every real `index.html` in it. `filo tag` refuses them as it refuses the
  database.
- **Filo's own files.** Filo keeps the hash of every file it writes in an index, and replaces or removes one only
  while it is still exactly what Filo wrote, on this device or, in a synced directory, on a trusted device sharing it
  (its written file, see "A tag index in a synced directory"); a file at a path no such device wrote is never
  replaced. Anything else
  (a page edited by hand, a file dropped into `.NAME/`, a symlink) is left alone and reported. This is the one place
  outside its data directory, `--db` and `-o` files where Filo writes, besides `filo dispose` and `filo duplicates apply`: the files of a tag
  index, created only where nothing exists, replaced or removed only while still what Filo (here or on a trusted
  device) wrote, and a whole index removed only by `filo indexes remove`. `internal/tagindex` is the only code that writes or removes them. They are
  Filo's files, not the person's: `internal/dispose` stays the only code that deletes the person's files.
  Every look, write, rename and removal goes through the directories opened from the index's directory down, as
  `internal/dispose` reaches a file: the index's directory, `.NAME/` and each key's directory, each opened through
  the one above it and checked to be a real directory (never a symlink) and the very one seen. A directory swapped
  for a symlink while the pages are written (by another device syncing the directory) is then never followed, so no
  page or temporary file lands outside the index's files. Only `filo indexes remove`'s list of what it will remove
  looks by path: it changes nothing.
- **When the pages are written.** At the end of every run that committed a change to the register (as the snapshot
  is, so no list of commands is kept), before the snapshot, and by `add` and `refresh`. A run that only read writes
  none. Data first (the person's idea): Filo builds each index's data, hashes it (with the version of the pages'
  layout) and does nothing when that hash is the one stored; otherwise it renders the pages, writes only those whose
  content changed (each to a temporary file in its directory, renamed into place), and removes the pages no longer
  needed, and the directories it made that are left empty. It says nothing when that works. When it fails (a page
  not Filo's, a directory that cannot be reached or written), one line on stderr, `filo: the change is made, but
  ~/Documents/bills/index.html was not brought up to date: bills/index.html was changed since Filo wrote it: not
  replaced (filo indexes lists it)`, and exit 1; the command's own change stands, and the next run that changes what
  the index shows tries again. Only a fully written index records its new data hash, and `filo indexes` shows the
  problem until then.
- **Rendering.** Go's `html/template`, with the templates, stylesheets and the find page's script embedded in the
  binary; no dependency. The static pages have no JavaScript; the find page has one script, written for it (below).
  Not XSLT: Go has none (a cgo binding would be a dependency and break the static build, and
  `xsltproc` would have to be installed on every device), and `html/template` escapes each value for where it lands
  (text, attribute, link), as untrusted file names and tags need. Links are relative, each part of the path
  URL-encoded (`%20` for a space, so a `#` or `?` in a name cannot break one). The output is deterministic (sorted,
  no times), so syncing it makes no conflict copies.
- **Pages.** `NAME.html` is the find page (below). The static pages are in `.NAME/`, for browsing one tag at a time
  and as the fallback where a viewer runs no script; each has a trail at the top (`bills › sender › Acme Energy`),
  whose first part opens the list of keys, and a "Find" link to `NAME.html`.
  - `.NAME/index.html`: each key with its number of values and files; "other tags", the bare tags; and in a section
    of its own, "11 files have no tags", linking to `.NAME/_untagged.html`. (Until roadmap 44, 2026-11-27, this was
    `NAME.html`.) No key's directory is named `index.html`: a key holds no dot.
  - `.NAME/<key>/index.html`: the key's values, each with its number of files; and in a section of its own, "34
    files have no sender tag", linking to `.NAME/<key>/_none.html`. The bare tags have `.NAME/_/index.html`: a key
    has a letter, so none is named `_`. A key with a letter outside `a-z` (`café:`) has a directory named by a slug,
    a dot and eight hex digits of the key (`caf.1a2b3c4d`), since two forms of one letter are one name on some file
    systems; no key holds a dot.
  - `.NAME/<key>/<slug>-<hash>.html`: one value's files. The slug holds only `a-z`, `0-9` and `-` (at most 40), the
    hash is eight hex digits of the key and the folded value. The slug alone would make different tags one name
    (`Acme Energy` and `Acme-Energy`, values with no Latin letters, values too long for a file name); with the hash
    a tag's page has the same name on every run and device, and keeps it when only its case is renamed, so
    bookmarks keep working. Two tags of one key with the same name (never seen; the hash makes it unlikely) fail the
    writing, never overwrite each other.
  - A tag can be spelled almost any way (`sender:no sender` is one), so the "no …" pages are told apart from tags
    by their place and wording, and by names no tag page has (`_` first; a slug never starts with one).
  - Each file row: its name (a link that opens the file), its directory, its date, and its other tags, each a link
    to its tag's page (on the find page, a tag adds itself to the selection). No size, retention, keep-until or duplicates: the pages are for finding files.
  - The files: regular files in the register, present now, under DIR at any depth, each path its own row (a hard
    link too); newest first by `file_date`, else modification time, then path. A link is as fresh as the last scan.
    Indexes nested in one another are independent.
- **The find page** (roadmap 44, designed with the person on 2026-11-27), `NAME.html`: one page to find files by
  several tags at once, by name, and by directory, instead of browsing one tag at a time (the person has about 100
  tags). Indexes stay as they are (any number, on any directory, nested ones independent), and each find page covers
  the files under its directory; the person keeps one at `~` on the laptop and one at the top of the synced
  directory, opened on every device (desktop, laptop, iPad, iPhone and GrapheneOS, where a script was checked to
  run from a local page). A synced directory's index is written by any device that shares it, each from its own
  register (see "A tag index in a synced directory").
  - **Matching.** The selected tags of one key match either value (`sender:Acme Energy` or `sender:ZAP`); tags of
    different keys, and the bare tags, must all match. The directory filter and the search combine with them. The
    search matches the file's name and directory, ignoring case. Counts narrow: only the tags still found among the
    results are offered, each with its count among them, so a tap never leads to no files.
  - **Picking tags.** One box at the top: as the person types, it suggests the matching tags (`sender:Acme Energy ·
    12 files`), a tap adding one to the selection, and the text left searches names and directories. Below it, the
    keys, collapsed, each with its number of values (`sender · 23 values`, "other" for the bare tags), opening to
    its values still found, most files first. A date or string key (see [Tags](tags.md), "Tag key definitions";
    item 49) opens instead to a search box for its values, which offers them as the person types, a date key's
    newest first: an invoice number or a date has one value a file, too many to list. A list or unknown key opens
    to its values as before. Each key's type is in the page's data, so a changed definition writes the page again.
    The static pages are unchanged (every value its page: the fallback, and bookmarks keep working). Two devices
    briefly disagreeing on a type, each writing the synced index from its register, change only how a key opens;
    accepted. The selection is a row of removable chips above the results
    (`sender: Acme Energy ×`, `in received/2026 ×`). The directory is chosen by drilling down from the index's
    directory (`bills › received › 2026`), one directory at a time.
  - **Results.** The file rows of the static pages, newest first, 200 at a time with "Show more", so a phone stays
    fast with thousands of files. The selection and the search are kept in the address (`#tag=type%3Abill&dir=
    received&q=gas`), so a search can be bookmarked; an address naming a tag the index no longer has ignores it.
    A "Browse by key" link opens `.NAME/index.html`.
  - **Covers.** One "Covers" box, under "Directory", finds the files whose cover overlaps the day, month, year or
    range entered, the same spelling and matching as `filo find --covers`, and its words `today`, `open` and `none`;
    the choice is a chip (`covers 2026-03 ×`, `covers open ×`), kept in the address (`#covers=2026-03`), and narrows the counts. A row with a cover shows it after its
    date (`covers 2026-10`). See
    [The dates a file covers](covers.md); the page's data carries each file's two dates, the static pages are unchanged.
  - **Preview.** Selecting a result previews it, with "Open" to open the file itself: an image (`jpg`, `jpeg`,
    `png`, `gif`, `webp`, `heic`), a video or an audio file (`mp4`, `mov`, `webm`, `mp3`, `m4a`, `ogg`, `wav`) in
    the page; a text file (`txt`, `md`, `csv`) in a frame with every script switched off (`sandbox`), as is
    anything shown in a frame, so a file from the person's directories never runs in the index; a PDF in an embed
    declared `application/pdf`, so the browser's own PDF viewer shows it and never reads it as a page (Chrome blocks
    its viewer in a sandboxed frame: found in the code review, the person's choice, 2026-11-27); anything else, "No
    preview". What the browser cannot show (a HEIC picture outside Safari, a video it has no codec for) switches to
    "No preview" too, found by the element's load error, not by the browser's name. A pane beside the results on a
    wide screen, the whole screen with Open and Close on a narrow one. A PDF in a frame would show only its first
    page on iOS, so it stays an embed there too (its viewer may fetch it, below). Known gap, not checked on the
    device yet: GrapheneOS's browser has no PDF viewer.
  - **One file.** The data (as JSON), the script and its styles are all inside `NAME.html`, so nothing else has to
    load (the form checked on every device); it is written again whenever the index's data changes, about 150 bytes
    a file, deterministic as every page.
  - **Untrusted names.** The data is written by Go's `encoding/json`, which escapes `<`, `>`, `&` and U+2028/9, so
    no name or tag can end the script; each file's link is worked out in Go, with the static pages' encoding, and
    used as given; the page is built with `createElement` and `textContent`, never by parsing HTML; the address is
    read only as text to compare. A Content-Security-Policy meta tag allows only the page's own script and style
    (by their hashes) and the person's local files for a preview (`img`, `media`, `frame`, `object`): the page never
    loads a script, a stylesheet or anything else from the internet, so it works the same offline as online (the
    person's reason for it), and even a mistake cannot send a name to any other origin. It also allows fetching
    from the page's own origin (`connect-src 'self'`): Safari's PDF viewer fetches the embedded PDF, and without
    it shows a white box. Where a viewer serves the page from a local web server (Textastic on iOS does), `'self'`
    is that server, so a request with a name in it could reach that server, as `img-src 'self'` already allowed;
    on a page opened as a `file:` URL, what `'self'` matches differs between browsers (not checked). The script
    itself never fetches (a test checks it has no call that could).
  - **Tests.** The script's logic (matching, counts, suggestions, directories, the address, the kind of preview) is
    plain functions, tested with Node's own test runner (`node --test`, no packages), run from `go test`; Node is in
    the dev container. The drawing code runs there too, on a small fake of the DOM. What only a browser shows (the
    page itself, the preview) is checked by hand.
- **Look.** One local stylesheet, `.NAME/style.css`: system fonts and nothing remote (it works offline), a viewport
  meta tag, one column, rows as cards on a narrow screen, tap targets of at least 44px, tags as chips, dark mode by
  `prefers-color-scheme`.
- **A tag index in a synced directory** (designed with the person on 2026-11-28, after item 9: with one writer, an
  index went stale whenever its writer was off, and a change made on the desktop waited for the laptop to be booted).
  Every device that shares the synced directory writes the index from its own register. The journals bring every
  device's decisions, and the sync service the files themselves, so a register that has read the journals and
  scanned already holds what the others know; there is no writer, and no `take`. Rejected: one data file per
  device merged by the find page's script (the page could not list the files, nor fetch them from a `file:` page on
  every viewer, and the page would lose being one file with everything inside it); kept in mind should conflict
  copies, below, become a nuisance.
  - **When.** As for any index ("When the pages are written"): a device renders when the data in its own register
    differs from what it last wrote in full, never because the pages on the disk differ, so two registers that
    differ a little (one not scanned yet) never rewrite each other's pages run after run. The device whose data
    changed last writes the whole index. Two devices that render while out of contact (the laptop away) change the
    same pages, and the sync service keeps one and makes a conflict copy of the other (Syncthing's
    `NAME.sync-conflict-<date>-<device>.html`): one in `.NAME/` is not Filo's, left alone and reported when a write
    or removal comes to it, as any file put there; one of `NAME.html`, beside it in the person's directory, is a new
    file to the next scan, as any file put there. The content is right again once a device that has both renders.
  - **Whose pages may be replaced.** Each device keeps, in `.filo/written.<device-id>`, the files of every index in
    the synced directory that it last wrote, each with its hash (a directory with none), and when it last wrote each
    index: a few signed lines in the journal's form (line 1 the header, each next line one index's files, chained
    by `prev`, so no line passes 64 KiB). It is written by `internal/journal` whole, through a temporary file, when
    what it would hold differs from what is there (so also on the first run after an upgrade, from
    `tag_index_files`). A device replaces or removes an index file while it is exactly what it wrote, or what a
    device trusted (not untrusted or retired) in the journal of that synced directory lists in its written file (its signature checked with that device's
    key, as its journal); a file of a retired or untrusted device, or of none, is left alone and reported. Each
    device writes only its own written file and never deletes one, like the journals, so the written files never
    conflict; the index's pages directory holds only pages.
  - **`filo indexes add`** is shared, as before; every device that takes it in renders the index on its next run
    that changes its register. Two devices adding it are one index. **`refresh`** works on any device.
  - **`filo indexes remove`** is shared, from any device: it lists and removes the files this device or any trusted
    device wrote (its own and theirs, each while still as written), asking (or `-y`), as for any index. A device
    taking in the removal only forgets the index: a journal line never deletes a file. If pages it wrote are still
    there (rendered while out of contact, so not removed with the rest), it keeps the index as removed on that
    device (`removed_by`, not rendered, its paths still skipped by scans) and reports it among the synced
    directory's problems, `the index /home/u/Sync/index.html was removed on desktop (k2xq…7m); 38 pages this
    device wrote are left: filo indexes remove /home/u/Sync removes them` (the full path: the code that reads the
    journals writes no terminal output); `filo indexes` flags it, `refresh` refuses it, `filo indexes remove`
    removes the pages and forgets it, and `add` keeps it again. Once none of its pages is left (removed by hand, or
    by the sync service), the next run forgets it.
  - **`filo indexes`** names the device that wrote an index last, when it is another (`written 2026-11-28 14:03 by
    laptop`, the device whose written file lists `NAME.html` as it is now, at the time it gives), and gives an index
    in a synced directory a `·` line with the devices it is shared with (trusted, not retired; this one marked):

    ```
    $ filo indexes
    Indexes   1 . ~

      Sync/index.html   1 file   0 tags   written <time> by laptop
        - in the synced directory ~/Sync, with desktop (this device) and laptop
    ```
  - **The shared setting** `index:DIR//NAME` holds `1` for an index kept and `""` for one removed; a value item 9
    wrote (the writer's ID, or `-`) reads as kept. An index removed on one device and kept on another in a conflict
    stays (the safe side, as an excluded directory stays).
- **Register (schema version 12)**: `tag_indexes` (root, directory, name, the data hash of the last full write,
  when, and the last problem) and `tag_index_files` (each file and directory Filo wrote in an index, with the file's
  hash).
