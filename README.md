# Filo

Years of files pile up in a home directory: bills you might need one day, downloads you ran once, documents nobody
has asked about since. Keeping everything "in case someone asks" means it never stops growing; clearing it out by hand
means worrying about deleting the wrong thing, so it never happens.

Filo keeps a register of your files: what they are, where they live, and how long each one should be kept. You decide
once ("bills: ten years", "the car's papers: a year after it is sold"), and when a file's time is up Filo lists it,
asks, and deletes the ones you confirm. Tags and index pages help you find files again, on every device that syncs
them. Filo runs on Linux (see [Install](#install)).

**Filo manages files; it is not a backup tool.** Disposing of a file deletes it permanently, so keep backups of your
files, and of Filo's register and its snapshots.

## A tour

The output below is Filo's own, from a small invented home directory (a test runs this tour and checks every block).

**1. Register your files.** A root is a directory Filo keeps track of; adding one scans it. The first scan of a whole
home directory might take a while (many files, or slow disks; it shows its progress), but it is done once: the
register is a local file, commands read it rather than the disk, and a later scan (by hand or on a timer, see
[Scheduling](#scheduling)) only catches up with what changed.

```
$ filo roots add ~
Root added   ~
  - hidden files skipped

Scan #1   9 files seen . under 0.1 s . ~
  - 9 new

Next: filo report
```

`filo report` shows what is there and what needs a decision:

```
$ filo report
Register   9 files . 197 B . ~
…
Retention                                                  9 files and symlinks
  [!] 9 need a retention (no retention 9)
    Where most need one (to depth 2)
    files   size
        3   72 B   Documents/bills
        3   69 B   Downloads
        2   38 B   Documents/car
        1   18 B   Pictures/2024
```

**2. A file's date.** A retention such as "seven years" counts from the file's own date, which Filo does not guess:
you give it. `filo info` shows everything Filo holds about a file:

```
$ filo info "Documents/bills/2024-01-15 Acme Energy.pdf"
2024-01-15 Acme Energy.pdf   [!] needs a retention . 25 B . ~/Documents/bills
…
  Retention
    status      [!] undated: no retention
    retention   none
  Tags   none
```

```
$ filo file set "Documents/bills/2024-01-15 Acme Energy.pdf" --file-date 2024-01-15
Done   file_date 2024-01-15 . 1 file changed . ~
```

**3. How long to keep it.** A retention is a period from the file's date (`7y`, `18m`, `6w`, `30d`), a date, or
`forever`. Filo works out the date it is kept until:

```
$ filo file set "Documents/bills/2024-01-15 Acme Energy.pdf" --retention 7y
Done   retention 7y . 1 file changed . ~
    retention    until
    was    now   was    now
    none   7y    none   2031-01-15   Documents/bills/2024-01-15 Acme Energy.pdf
```

Both can be given at once:

```
$ filo file set "Documents/bills/2024-02-15 Acme Energy.pdf" --file-date 2024-02-15 --retention 7y
Done   file_date 2024-02-15 . retention 7y . 1 file changed . ~
```

**4. Tags.** A tag is `key:value` (`type:bill`, `sender:Acme Energy`) or a single word (`urgent`); a file can have
any number. `filo find` lists files by name or tag:

```
$ filo tag Documents/bills/*Acme* type:bill "sender:Acme Energy" year:2024
Tagged   2 files . type:bill . sender:Acme Energy . year:2024 . ~
…
$ filo tag Documents/car/insurance.pdf urgent
Tagged   1 file . urgent . ~
…
$ filo find --tag type:bill
…
Found   2 files . 51 B . tagged type:bill . ~

    modified     size
    2026-12-01   25 B
      Documents/bills/2024-01-15 Acme Energy.pdf   sender:Acme Energy; type:bill; year:2024
    2026-12-01   26 B
      Documents/bills/2024-02-15 Acme Energy.pdf   sender:Acme Energy; type:bill; year:2024
```

**5. Retention policies.** Rather than a period on each file, name it once: a policy. Changing the policy changes
every file that uses it. Filo asks before replacing a value already set:

```
$ filo retention add bills 7y
Added   bills . 7y

$ filo file set Documents/bills/*Acme* --retention bills
…
Replace the values of 2 files? [y/N/l]

Done   retention bills . 2 files changed

$ filo retention set bills 10y
Done   bills is 10y . 2 files updated
```

A directory rule gives a policy to new files as they arrive (`filo rules add --directory ~/Documents/bills
--retention bills`).

**6. Triggers.** Some files are kept until something happens, such as the car's papers until a year after it is sold.
Filo never finds out by itself: you say when it happened.

```
$ filo triggers add car-sold --description "when the sale of the car is confirmed"
Added   car-sold . waiting . review every 3m . next on 2027-03-06

$ filo file set Documents/car/*.pdf --trigger "1y after car-sold"
…
$ filo triggers set car-sold --fired 2026-12-01
Fire car-sold   on 2026-12-01 . 2 files . ~

- 2 files would end sooner:
    trigger             was              until
    1y after car-sold   after car-sold   2027-12-01
      Documents/car/insurance.pdf
    1y after car-sold   after car-sold   2027-12-01
      Documents/car/service history.pdf

Fire car-sold on 2026-12-01, for 2 files? [y/N]
Done   car-sold fired on 2026-12-01 . 2 files with a new date
```

Until a trigger fires, Filo reminds you every few months to say whether it has (`filo triggers`).

**7. Many files at once.** `filo export` writes a CSV of files, one row each, for any spreadsheet: fill in the
`retention`, `file_date` and `tags` columns (or change a `name` or a `directory` to rename or move a file), save it
as CSV, and give it back. The `link` column opens each file (in LibreOffice Calc, tick "Evaluate formulas" when
opening the CSV, then Ctrl+click it; saving the CSV keeps only the word `open`, which `filo update` ignores, and a new
export has working links again). Filo shows what it will change and asks:

```
$ filo export ~/Downloads -o ~/downloads.csv
…
Export #1   3 files . ~, under Downloads/
…
$ filo update ~/downloads.csv
Update   downloads.csv . export #1 . 3 rows . ~

  [ok] 3 files given a retention
  [ok] 1 file had its tags changed

    Downloads/ticket.pdf   added type:ticket; trip:Lisbon

[!] 2 files are now past their retention. Check for a typo, such as 7d for 7y:
    retention    until
    2026-11-30   2026-11-30   Downloads/printer-driver.zip
    2026-11-30   2026-11-30   Downloads/setup.exe

Nothing has been deleted. Next: filo dispose
```

**8. Letting files go.** A file kept until 2026-12-31 is a candidate on 2026-12-31, never deleted by itself:
`filo dispose` lists the candidates and asks, and checks each is still the same content before deleting it.

```
$ filo dispose
Ready to delete   2 files . 55 B . ~

Past their retention                                             2 files . 55 B
    until        size
    2026-11-30   27 B   Downloads/printer-driver.zip
    2026-11-30   28 B   Downloads/setup.exe

Delete all 2, select one by one, list them all, or none? [a/s/l/N]
Done   deleted 2 files . freed 55 B
```

**9. Index pages.** `filo indexes add` writes HTML pages into a directory to find its files by tag, name and
directory, and keeps them up to date. They open in any browser, phones included, and work wherever the directory is
synced.

```
$ filo indexes add ~/Documents
Index added   Documents/index.html . 5 files . 4 tags . 14 pages . ~
  - its pages are in Documents/.index/; scans skip both
  - 2 files have no tags: they are listed on the page "no tags"

Next: open ~/Documents/index.html in a browser
```

<p>
  <img src="docs/images/index-desktop.png" alt="The index page of ~/Documents with the tag type:bill picked: the two Acme Energy bills" width="560">
  <img src="docs/images/index-phone.png" alt="The same page at a phone's width, nothing picked: every file, with its tags" width="230">
</p>

**And more.** Each has its help page (`filo help COMMAND`):

- **Covers** (`filo help file`): the dates a document is about, such as a tax year, for a retention that counts from
  its end.
- **Duplicates** (`filo help duplicates`): every group of identical files in a CSV; you mark which copy to keep, and
  `filo duplicates apply` deletes the others, checking each again first.
- **Synced directories** (`filo help journal`): the decisions about a directory's files travel with it to your other
  devices (see [Synced directories](#synced-directories)).
- **Snapshots** (`filo help snapshots`): every run that changes the register keeps a copy of it, to go back to.
- **Moves and renames:** a scan follows a file moved or renamed by its content, keeping its retention and tags.

`filo help` lists every command by area.

## What Filo promises

- **It never changes your files**, except in three places, each of which shows what it will do and asks first:
  `filo dispose` deletes the files past their retention that you confirm, `filo duplicates apply` deletes the copies
  you marked in a duplicates CSV (both then remove the directories they emptied), and `filo update` renames or moves a
  file within its root when you change its `name` or `directory` cell in the CSV (making the directories a move
  needs). Besides its register, it writes only its own files: an export's `-o` file (asking before replacing one),
  the pages of a tag index, and the `.filo/` directory of a synced directory.
- **It deletes a file only if it can still read it and it is exactly the content its retention was set on.**
- **It asks before anything it cannot undo**, only in a terminal (so a script or a timer never says yes by
  accident). Every command that asks takes `-y`, which answers for you, and `--dry-run`, which shows what would happen
  and changes nothing; the one question `-y` never answers is replacing an existing `-o` file.
- **Every run that changes the register keeps a snapshot of it**, so a mistake can be undone by restoring one.

## Install

Filo runs on Linux. macOS and Windows are not supported yet. `filo version` shows which build you have.

**A package.** Each [release](https://github.com/alansav/filo/releases) has a `.deb` and an `.rpm` for amd64 and
arm64. They put `filo` in `/usr/bin` and its tab completion where the `bash-completion` package loads it, and need
nothing else.

The `.rpm`s are signed with Filo's release key. Before installing one, import the key so rpm can check it (until then
it warns that the signing key is unknown, `NOKEY`). This is needed once, and again only if the key changes:

```sh
sudo rpm --import https://raw.githubusercontent.com/alansav/filo/main/RELEASE-KEY.asc
```

Its fingerprint is `3BC3 0ABF CAD6 ED83 4164  8AB5 0C5E DDBE C65A DE78` (`gpg --show-keys RELEASE-KEY.asc` shows it).
v0.1.0 was released before the key and is not signed. Then install the package:

```sh
sudo apt install ./filo_0.1.0_linux_amd64.deb      # Debian, Ubuntu
sudo dnf install ./filo_0.1.0_linux_amd64.rpm      # Fedora, RHEL
sudo zypper install ./filo_0.1.0_linux_amd64.rpm   # openSUSE
```

**A tarball.** Each release also has a `.tar.gz` for amd64 and arm64, holding the `filo` binary. Copy `filo` to a
directory on your `PATH`, such as `~/.local/bin`.

**Checking a download.** Each release has `SHA256SUMS`, the checksum of every other file, and `SHA256SUMS.sig`, its
signature with the release key. With `RELEASE-KEY.asc` (from the repository) beside the files you downloaded:

```sh
gpg --import RELEASE-KEY.asc
gpg --verify SHA256SUMS.sig SHA256SUMS              # "Good signature from Filo release key"
sha256sum --check --ignore-missing SHA256SUMS
```

`gpg` also warns that the key is not certified with a trusted signature; the fingerprint above is the check.

**From source.** Filo is pure Go. It needs Go 1.27.4 or later, or Podman, which `scripts/install.sh` uses to build
in the dev container:

```sh
git clone https://github.com/alansav/filo.git
cd filo
scripts/install.sh    # builds bin/filo, copies it to ~/.local/bin, loads tab completion from ~/.bashrc
```

Run it again after every update. With Go installed, `go install github.com/alansav/filo/cmd/filo@latest` works too
(into `~/go/bin` by default, without tab completion). Tab completion covers commands, flags, files, tags and policy names; to load it
yourself, add `source <(filo completion bash)` to `~/.bashrc`, or save `filo completion bash` once to
`~/.local/share/bash-completion/completions/filo` (see `filo help completion`).

## Synced directories

If a directory is copied between your devices by a sync service (Syncthing, or any other), Filo can share the
decisions made about its files: retentions, file dates, tags, rules and policies. Each device keeps its own register;
the decisions travel in a **journal** that Filo keeps in the directory's hidden `.filo/` directory, which the sync
service copies like any other file. **Make sure your sync service copies hidden files**, or the journal never
arrives.

```sh
filo roots add ~/Sync          # on each device: the synced directory must be in a root
filo journal add ~/Sync        # on the first device: start a journal there
# let the sync service copy ~/Sync, .filo/ included, to your other devices; then on each of them:
filo journal add ~/Sync        # join it: shows the devices there, with fingerprints to compare, and asks
filo journal                   # on any device: the journals, their devices, and the next step to take
```

**Trust is per synced directory.** Trusting a device in one directory gives it nothing in another, so a directory
synced with another person's device can take their decisions or not, without touching the rest. `filo journal trust
DEVICE DIR` accepts a device's decisions there (and your other devices follow); `filo journal untrust DEVICE DIR`
refuses its later ones, and stops it being reported as waiting; `filo journal retire DEVICE DIR` is for a device that
is gone. Run the same version of Filo on every device that shares a directory (`filo version` shows it). See
`filo help journal`.

## Where the data lives

One database per device holds every root: `~/.local/share/filo/filo.db` (`$XDG_DATA_HOME/filo/filo.db` if that is
set). `--db PATH` or `FILO_DB` chooses another. It is private to you, and one Filo uses it at a time. **Don't sync the
database itself between machines**: it describes one device's files (synced directories share decisions instead).
Every run that changes it leaves a snapshot in `filo.db.snapshots/` beside it; `filo snapshots restore` puts one
back, after asking, and keeps the register it replaces as a snapshot too.

A newer Filo upgrades an older database the first time it opens it; older versions then refuse it, so upgrade Filo on
every device.

## Scheduling

A daily scan never deletes, renames or moves a file of yours. It updates the register (with its snapshot) and
writes Filo's own files: the tag index pages it keeps up to date, and this device's files in each synced directory's
`.filo/`, which the sync service then copies. A systemd user timer is enough (this example has not been tested by
the project yet):

```ini
# ~/.config/systemd/user/filo-scan.service
[Service]
Type=oneshot
ExecStart=%h/.local/bin/filo scan
Nice=19
IOSchedulingClass=idle

# ~/.config/systemd/user/filo-scan.timer
[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
```

Enable it with `systemctl --user enable --now filo-scan.timer`.

## Uninstall

- **A package:** `sudo apt remove filo`, `sudo dnf remove filo` or `sudo zypper remove filo`.
- **`scripts/install.sh`:** `rm ~/.local/bin/filo`, and delete these two lines from `~/.bashrc`:

  ```sh
  # filo bash completion
  command -v filo >/dev/null 2>&1 && source <(filo completion bash)
  ```

- **A tarball or `go install`:** delete the `filo` you copied, or the one `go install` made (`~/go/bin/filo` unless
  `GOBIN` or `GOPATH` is set; `go env GOBIN GOPATH` shows them).

Removing Filo leaves its data alone: the register `~/.local/share/filo/filo.db` (`$XDG_DATA_HOME/filo/filo.db` if that
is set) with `filo.db-wal`, `filo.db-shm`, `filo.db.lock` and `filo.db.snapshots/` beside it (or wherever `--db` or
`FILO_DB` pointed); each synced directory's `.filo/`; and the tag index pages (`NAME.html` and `.NAME/`) in the
directories given to `filo indexes add`. Before uninstalling, `filo indexes` and `filo journal` list where the indexes
and synced directories are, and `filo indexes remove DIR` removes an index's pages; afterwards, delete what you no
longer want by hand.

**From `scripts/install.sh` to a package:** remove `~/.local/bin/filo` first: if it comes before `/usr/bin` on your
`PATH`, it keeps running instead of the package's (`command -v filo` shows which one runs). Remove the two `~/.bashrc`
lines as well: the package loads tab completion itself.

## Development

The design is in [docs/design.md](docs/design.md), what is planned in [docs/roadmap.md](docs/roadmap.md), and how
it was built in [docs/history.md](docs/history.md); project conventions are in [CLAUDE.md](CLAUDE.md). The repository
has a Podman dev container, driven by `scripts/dev.sh` (`scripts/dev.sh run go test ./...`, `scripts/dev.sh shell`).
Inside it, or with Go installed:

```sh
make build && go test ./... && go vet ./... && staticcheck ./...
```

When developing, always use a throwaway database and tree, never your real files: `T=$(mktemp -d)`, then
`scripts/testtree.sh init $T/FiloTest` and `bin/filo --db $T/f.db roots add $T/FiloTest`.

## License

Apache License 2.0; see [LICENSE](LICENSE).
