# Language and environment
- Go. The earlier C# prototype is a reference spec only. Go was chosen for two reasons: most features need few
  third-party packages (the SQLite driver is the only direct dependency), and the build is one self-contained binary
  that needs no C toolchain (the driver is pure Go) and is much smaller than a self-contained .NET build.
- Dev environment: a Podman container defined in the repo (`.devcontainer/Containerfile`), driven by
  `scripts/dev.sh` (`build`, `shell`, `run CMD...`, `clean`). Only the repo is mounted at `/workspace`. The container
  has its own home directory, so a scan of "home" inside it can never reach the real one. Git runs on the host.
- Build and install: `make build` builds a static `bin/filo` (`CGO_ENABLED=0`, which the pure-Go driver allows), so
  a binary built in the container runs on the host. `scripts/install.sh`, run on the host, builds it (`make build`
  with the host's Go, otherwise `scripts/dev.sh run make build`), copies it to `~/.local/bin/filo` (through a
  temporary name and a rename, so a running copy is not cut off) and adds `command -v filo >/dev/null 2>&1 && source
  <(filo completion bash)` to `~/.bashrc` unless that exact line is there, so it can be run any number of times.
  `make install` builds, then runs it with `FILO_INSTALL_NO_BUILD=1`. The version comes from Go's build info, and
  releases are built on GitHub (see [Version and releases](releases.md)).
- Claude Code runs inside the container (`scripts/dev.sh claude`) with normal permission prompts. Its login and
  settings live in a named volume (`filo-claude`). Git commits and pushes happen on the host: the container has no git
  identity and no SSH keys.
- OS-specific behaviour (hidden-file rules, inode lookup, symlinks, path separators) lives behind small functions.
  Only Unix builds run: other platforms refuse to open the register (see [Register](register.md)).
