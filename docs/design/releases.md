# Version and releases

Designed 2026-12-01 (roadmap 22), signing 2026-12-02 (roadmap 51). Filo says which build it is and which register it
would open, and each release on GitHub carries binaries and packages built from its tag, the `.rpm`s and `SHA256SUMS`
signed with Filo's release key.

## The version

- **From Go's build info, not ldflags.** Since Go 1.24, `go build` stamps the main module's version from git: the tag
  on the commit (`v0.1.0`), a pseudo-version after one (`v0.1.1-0.20261205101500-abc123def456`, or
  `v0.0.0-20261201222105-821e34402b38` before the first tag), with `+dirty` when the tree had changes; it also
  records the commit (`vcs.revision`), its time (`vcs.time`) and whether the tree was modified (`vcs.modified`).
  `go install github.com/alansav/filo/cmd/filo@v0.1.0` stamps the module version without the git settings. Filo reads
  them with `runtime/debug.ReadBuildInfo`, so `make build`, `scripts/install.sh` (whose container build sees the
  repo's `.git`), `go install` and the release build all give a true version with no flags to keep in step. A build
  without any (`go test`, or a tree without `.git`) has the version `(devel)`, shown as `dev`.
- **Numbering:** semantic versioning on major 0, the first release `v0.1.0`. A merged roadmap item bumps the minor
  version, a fix the patch. 1.0 is a later decision (and Go's rule that a module from v2 on changes its import path,
  `/v2`, is another reason to stay below 2).

## `filo version`

- `filo version` shows the build, then the register it would open, and changes nothing:

  ```
  $ filo version
  filo   v0.1.0
      commit    821e34402b38   2026-12-01 22:21
      database  ~/filo.db
      schema    28   created <today>
  ```

  The commit line is left out when the build has no commit (`go install`), and says `built with uncommitted changes`
  under the attention marker when the tree was modified. The database is the one any other command would open
  (`--db`, then `$FILO_DB`, then the user data directory). The schema line says what that command would find:
  - the version this filo uses: `24`, with the register's created date;
  - an older one it can upgrade: `22`, `the next command will upgrade it to 24 (a copy is kept first)`;
  - an older one it has no upgrade for: `this filo cannot open it (it reads 24)`;
  - a newer one: `made by a newer filo (this one reads 24); upgrade filo`;
  - no file there, or an empty one: `no register yet; the next command creates it`;
  - a file that is not a Filo register: `not a filo register`.

  Those are what it found, so it exits 0; a database it cannot read at all (a directory others can write to, a
  file it may not open) is reported as an error, after the build lines, and exits 1.
- **A read-only peek.** Any other command upgrades an older register as it opens it (see [Register](register.md)), so
  `filo version` does not open it that way: `internal/store` reads the schema version and created date through a
  read-only connection, with the same checks on the database's directory and files as an open, takes no lock (a
  read works beside a writer), never creates the database or the default data directory, and never upgrades. The
  register is unchanged afterwards, and no snapshot is taken.
- `filo --version` prints the version line alone (`filo   v0.1.0`), the form other tools use; it takes no command.
- **Its place:** `version` is one word at the top level although it is not used every day, an exception to rule 2 of
  [Commands](commands.md): it is the name every tool uses for this, and it acts on nothing a group holds. It is in
  the overview's Shell area.

## Releases

- **Made by hand** in the GitHub web UI: Draft a new release, a new tag on `main` (`v0.1.0`), generated notes,
  publish. There is no guard against a release with only documentation changes; a release is a choice.
- **The release workflow**, `.github/workflows/release.yml`, runs on `release: published` with `permissions:
  contents: write` and two secrets, the release key (see Signing). First it stops unless the tag is
  `vMAJOR.MINOR.PATCH`, with no suffix: Go stamps the build's version only from such a tag, and any other gives a
  pseudo-version. Then `gofmt`, `go vet`,
  `staticcheck` (a pinned version) and `go test ./...` on Linux, and, only if they all pass, GoReleaser (a pinned
  version), which adds the files to the release made in the web UI and keeps its notes. It checks out the whole
  history, so the tag is there for the build info. A release runs the workflow as it is in the tagged commit.
- **The check workflow**, `.github/workflows/check.yml`, runs the same checks on Linux for a pull request that touches
  `*.go`, `go.mod`, `go.sum`, the files the tests read (the tag index's assets, `testdata/`, `scripts/`, and
  `README.md` and the Containerfile for the Go version), the `Makefile` or the workflows themselves. Besides those four it runs (item 53) the tests again with the race
  detector (`CGO_ENABLED=1 go test -race ./...`: the hashing, the scan, `filo dispose` and the tag index's rendering
  run goroutines; the binary itself stays static), `govulncheck ./...` (a pinned version, installed like
  staticcheck, never in `go.mod`), and `go mod tidy` and `go mod verify`, failing if `go.mod` or `go.sum` would
  change.
- **The vulnerability workflow**, `.github/workflows/vulncheck.yml` (item 62), runs `govulncheck ./...` (the same
  pinned version) on `main` once a week and by hand (`workflow_dispatch`), so a Go security release shows there
  first, not as a failure on an unrelated pull request (GO-2026-7038 did, on 2026-12-10).
- **One Go version.** `go.mod` (`go X`) names it, and the workflows read it from there (`go-version-file`); the dev
  container's image (`GO_IMAGE` in `.devcontainer/Containerfile`, `golang:X`) and the README's Install (`Go X or
  later`) name it too, and a test (`TestGoVersionAgrees` in `internal/cli`, beside the other guards over the whole
  repo) fails when they disagree, naming each file and its version, so a half-done bump does not pass.
- **`make check`** runs the four checks every commit passes, chained so the first failure stops it: gofmt (`test -z
  "$(gofmt -l .)"`), `go vet`, `staticcheck` and `go test ./...`.
- **Fuzz targets** (Go's own fuzzing, no dependency; item 53) for the parsers of what Filo reads from outside: the
  combined CSV (`internal/filecsv`), what a spreadsheet does to a CSV (`internal/sheet`), the tags cell
  (`internal/tagcsv`) and a journal line (`internal/journal`). `go test` runs their seed corpus; a fuzzing run (`go
  test -fuzz`) is by hand. Each checks that a parse of any input returns, without a panic.
- **No sleeping in tests** (item 53): code that names or orders things by the clock (the register snapshots) takes
  its time through a hook a test can set, as `internal/fsid` does for devices, so a test steps the clock instead of
  waiting for the next second.
- Both are files in the repo; nothing on GitHub needs setting up beyond merging them to `main` (Actions run for a
  public repository).
- **Linux only.** Filo builds for macOS, but its tests fail there and renaming through `filo update` is refused (see
  item 50 in the [roadmap](../roadmap.md)), so neither workflow runs on macOS and no release holds a macOS build.
- **What a release holds** (GoReleaser, no ldflags): a `.tar.gz` for each of linux/amd64 and linux/arm64 (the
  binary, `README.md`, `LICENSE`); `SHA256SUMS` and its signature `SHA256SUMS.sig`; and a `.deb` and a signed
  `.rpm` for each (nfpm).
- **Signing.** Each `.rpm` is signed (an RPM header signature, made by nfpm), and `SHA256SUMS` has a detached
  signature, `SHA256SUMS.sig`. Both use Filo's release key, an RSA 4096 OpenPGP key used for nothing else (RSA
  because every rpm, old or new, zypper's and dnf's alike, accepts it). Its public half is `RELEASE-KEY.asc` at the
  repo's root, and the README prints its fingerprint; it is not also a release file, one place is enough. The person
  made the key and keeps the private half and a revocation certificate offline; CI gets the private half and its
  passphrase only as the repository secrets `RELEASE_GPG_KEY` and `RELEASE_GPG_PASSPHRASE`, and the release workflow
  stops before building if either is empty, so a release never goes out unsigned by accident. It imports the key
  with `gpg` itself, no third-party action. `.deb`s are not signed: apt does not check a local `.deb`'s signature, so
  `SHA256SUMS.sig` is their check, as it is for the tarballs. A local snapshot build (`goreleaser release --snapshot
  --clean --skip=sign`) needs no key: the `.rpm`s are unsigned when `FILO_RPM_KEY_FILE` is empty. There is no dnf or apt
  repository (see Rejected in the [roadmap](../roadmap.md)).
- **Reproducible from its commit:** the same commit built with the same Go version gives byte-identical binaries,
  tarballs and `.deb`s. The build has no C, uses `-trimpath` and takes its version from the tag, and every time
  inside a file (the binary's, each file in a tarball or package, the packages' own) is the commit's date, never the
  checkout's or the build's. An OpenPGP signature holds the time it was made, so a signed `.rpm` differs only in its
  signature header (its payload is identical), and `SHA256SUMS.sig` and the `.rpm` lines of `SHA256SUMS` differ; a
  build with signing skipped is identical throughout.
- **The packages' layout:** `/usr/bin/filo`; the bash completion, made by running `filo completion bash` during the
  release, at `/usr/share/bash-completion/completions/filo`, where the `bash-completion` package loads it on the
  first Tab; `LICENSE` and `README.md` in `/usr/share/doc/filo/`; no dependencies. They are there to invite other
  Linux users, and perhaps a distribution's repository one day. `scripts/install.sh` is unchanged.
- **The README's Install section** lists the packages (with importing the release key for rpm), the tarballs,
  checking a download against `SHA256SUMS.sig`, `scripts/install.sh`, and `go install
  github.com/alansav/filo/cmd/filo@latest`; its Uninstall section says how to remove each, what Filo leaves behind,
  and how to move from the script install to a package.
