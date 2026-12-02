# Filo

Filo keeps a register of your files: what they are, where they live, how that changes over time, and how long each
one should be kept. It is a review-and-dispose workflow meant to stop files piling up forever ("keep it in case someone
asks"): you decide how long a file stays, and when its time is up Filo lists it, asks, and deletes the ones you choose.
Tags and index pages help you find files again, on every device that syncs them.

**Filo manages files; it is not a backup tool.** Disposing of a file deletes it permanently, so keep backups of your
files, and of Filo's register and its snapshots.

**What Filo promises:**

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

Filo is built and tested on Linux. It builds for macOS, but is not supported there yet: its tests fail, and renaming
or moving files through `filo update` is refused. Not Windows yet: file locking and inode lookup are not implemented
there. `filo version` shows which build you have.

**A package (Linux).** Each [release](https://github.com/alansav/filo/releases) has a `.deb` and an `.rpm` for amd64
and arm64. They put `filo` in `/usr/bin` and its tab completion where the `bash-completion` package loads it, and
need nothing else.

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

**A tarball (Linux).** Each release also has a `.tar.gz` for amd64 and arm64, holding the `filo` binary. Copy `filo`
to a directory on your `PATH`, such as `~/.local/bin`.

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

## Quick start

```sh
filo roots add ~/Documents              # register a directory and scan it
filo report                             # what is there, and what needs a decision
filo export ~/Documents -o ~/docs.csv   # every file, with its retention and tags, as CSV
# open docs.csv in a spreadsheet: fill in retention (7y, forever, 2030-12-31, or a policy name such as bills),
# add tags (sender:British Gas; type:bill), or change a name or directory to rename or move a file; save as CSV
filo update ~/docs.csv                  # apply what you changed (it lists what it would clear, create, rename
                                        # or move, and asks)
filo dispose                            # list the files past their retention, and delete the ones you choose
```

`filo help` lists every command by area; `filo help COMMAND` gives one in full, with its flags and rules.

## What it does

Filo's commands come in a few groups, each with its help page:

- **Register** (`filo help roots`, `scan`, `report`): roots are the directories Filo watches; each scan compares
  them with the register, following moves and renames by content, and never marks files missing because a directory
  could not be read. `filo roots remove` forgets a root (it touches no file) after warning what is lost.
- **The spreadsheet** (`filo help export`, `update`): one CSV for retentions, file dates, tags, names and
  directories. Edit it in any spreadsheet and give it back; a row changed since its export is refused, never guessed.
- **Retention** (`filo help retention`, `rules`, `dispose`): a retention is a period from the file's own date (`7y`),
  a date, or `forever`, usually through a named policy (`filo retention add bills 7y`), which a directory rule can
  give new files as they arrive (`filo rules add --directory ~/Documents/bills --retention bills`). A file kept until
  2026-12-31 is a candidate on 2026-12-31: reaching its date makes it one for `filo dispose`, which asks, never a
  deletion by itself.
- **Duplicates** (`filo help duplicates`): `filo duplicates export -o FILE` writes every group of identical files;
  you mark which copy to keep, and `filo duplicates apply FILE` carries it out, checking each copy again first.
- **Files and tags** (`filo help info`, `file`, `tag`, `tags`): `filo info PATH` shows everything Filo holds about
  a file or directory; `filo file set` and `filo file get` change or print one detail; tags such as
  `sender:British Gas` or `urgent` are given with `filo tag` and removed with `filo untag`.
- **Finding** (`filo help find`, `indexes`): `filo find` lists files by name or tag; `filo indexes add DIR` writes
  HTML pages to browse a directory's files by tag and directory, kept up to date, which open in any browser,
  phones included.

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

One database per device holds every root: `~/.local/share/filo/filo.db` on Linux and the BSDs,
`~/Library/Application Support/filo/filo.db` on macOS. `--db PATH` or `FILO_DB` chooses another. It is private to
you, and one Filo uses it at a time. **Don't sync the database itself between machines**: it describes one device's
files (synced directories share decisions instead). Every run that changes it leaves a snapshot in
`filo.db.snapshots/` beside it; to go back, with no Filo running, move `filo.db` and its `-wal` and `-shm` files
aside and copy a snapshot in.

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
