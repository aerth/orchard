# Compiling `orchard-io` from Source

`orchard-io` is the stdin/stdout AI agent CLI in `./cmd/orchard-io` (module `github.com/aerth/orchard`, Go 1.27.0 per `go.mod`).

## Quick Start

```bash
make build      # binary lands in bin/orchard-io
make install    # installs bin/orchard-io and scripts/orchard to ${PREFIX}/bin (PREFIX defaults to ${HOME})
```

Environment variables (on the command line or in `~/.config/orchard/env`; `orchard-io -e work` loads `env.work` profiles):

```bash
export LLM_HOST=http://localhost:9931
export LLM_MODEL=some-model
export LLM_API_KEY=some-key
export ORCHARD_TOOLS=~/src/otools
export ORCHARD_DB=~/.local/state/orchard/orchard.db   # optional, needs CGO build + -db flag
```

Run it:

```bash
orchard-io <<<"what can i build with this library?"
```

## Makefile Targets

| Target | What it does |
|---|---|
| `make build` | Builds `./cmd/...` into `bin/` with `-ldflags` injecting `version` (git describe --tags --always --dirty), `commit`, and `buildtime`; also builds `liborchard` as a c-shared `.so` and compiles test binaries |
| `make all` | `clean build testc` |
| `make clean` | Removes `bin/` |
| `make install` | Installs `bin/orchard-io` and `scripts/orchard` to `${PREFIX}/bin` |
| `make test` | Short, race-enabled tests (2m timeout) across `.` and the `PKGS` list (includes `./cmd/orchard-io` and `./prompts`) |
| `make testc` | Compiles `testdata/main.c` against `bin/liborchard.so` with gcc |
| `make lint` / `make lintfix` | golangci-lint (optionally with `--fix`) |
| `make docker` / `make dockertest` | See Docker below |
| `make runtest` | `bash ./scripts/test_runtests.bash` |
| `make genhelp` | Regenerates docs (including `docs/COMPILING.md`) using orchard-io itself, with `ORCHARD_PERM=read` |

## SQLite (CGO_ENABLED)

SQLite conversation persistence is optional, controlled by Go build tags:

- `cmd/orchard-io/main_cgo.go` (build tag `cgo`): opens the database with `gorm.io/driver/sqlite` and runs `AutoMigrate` for `mllm.ChatMessage`.
- `cmd/orchard-io/main_nocgo.go` (build tag `!cgo`): logs `This build has no CGO/sqlite, persistence is disabled` and returns nil.

Build with sqlite support:

```bash
CGO_ENABLED=1 make build
```

At runtime, persistence requires the `-db` boolean switch in addition to `ORCHARD_DB` being set.

Dependencies: `gorm.io/gorm`, `gorm.io/driver/sqlite`, `github.com/mattn/go-sqlite3` (indirect, the CGO sqlite driver).

## Docker

- `make docker`: clones (or pulls) `https://github.com/aerth/orchard-tools` into `tmp/otools`, then runs `docker build --network=host -t orchard .`
- `make dockertest`: quick test run; requires a `~/.config/orchard/env` file, mounts `/etc/ssl/certs/ca-certificates.crt` read-only, passes `--env-file ~/.config/orchard/env`, and sets `ORCHARD_TOOLS=/home/username/src/otools`

The `Dockerfile` is a two-stage build:

- **Builder** (`debian:trixie-slim`, pinned): installs `build-essential`, `git`, `curl`, `ca-certificates`, and `libsqlite3-dev` (for the CGO sqlite build); installs Go (`ARG GO_VERSION=1.27.5`); downloads modules and builds with `make build` using BuildKit cache mounts for the Go module and build caches.
- **Runtime** (`debian:trixie-slim`, pinned): installs runtime tools (bash, git, jq, yq, sqlite3, python3, tmux, etc.); copies the Go toolchain and the `orchard-io` binary to `/usr/local/bin/orchard-io`; copies `./tmp/otools` to `/home/username/src/otools`; runs as UID/GID 1000; sets `ORCHARD_TOOLS=/home/username/src/otools` and `ORCHARD_DB=/home/username/.local/state/orchard/orchard.db` (declared VOLUME); `orchard-io` is the ENTRYPOINT.

## Embedded Files (go:embed)

Found by grepping for `go:embed`. All live in `prompts/prompts.go`, so the `prompts/` directory and its files must be present at compile time:

| Embedded file | Go variable |
|---|---|
| `role.bashguard.txt` | `bashguard string` |
| `role.compactor.txt` | `compactor string` |
| `system.v1.md` | `system string` |
| `*.md` and `*.txt` (whole directory) | `FS embed.FS` |

The package exposes `Get(name)` and `GetTemplate(name)` (which defaults to `role.<name>.txt` templates parsed from the embedded FS).