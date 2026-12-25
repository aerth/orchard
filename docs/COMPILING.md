# Compiling `orchard-io` from Source

`orchard-io` is the agentic command-line program in `./cmd/orchard-io` of this repository.

## Quick Start

```bash
make build      # binary lands in bin/orchard-io
make install    # installs to ${PREFIX}/bin (PREFIX defaults to ${HOME}), plus scripts/orchard
```

Set environment variables (on the command line or in `~/.config/orchard/env`):

```bash
export LLM_HOST=http://localhost:9931
export LLM_MODEL=some-model
export LLM_API_KEY=some-key
export ORCHARD_TOOLS=~/src/otools
export ORCHARD_DB=~/.local/state/orchard/orchard.db
```

Run it: `orchard-io <<<"what can i build with this library?"`

## Makefile Targets

| Target | What it does |
|---|---|
| `make build` | Builds `./cmd/...` into `bin/` with `-ldflags` injecting `version` (git describe), `commit`, and `buildtime`; also builds `liborchard` as a c-shared `.so` and compiles test binaries |
| `make all` | `clean build testc` |
| `make clean` | Removes `bin/` |
| `make install` | Installs `bin/orchard-io` and `scripts/orchard` to `${PREFIX}/bin` |
| `make test` | Short, race-enabled tests across `.` and the `PKGS` list |
| `make testc` | Compiles `testdata/main.c` against `bin/liborchard.so` with gcc |
| `make lint` / `lintfix` | golangci-lint |
| `make docker` / `dockertest` | See Docker below |
| `make runtest` | `bash ./scripts/test_runtests.bash` |
| `make genhelp` | Regenerates docs (including `docs/COMPILING.md`) via orchard-io itself |

## SQLite (CGO_ENABLED)

SQLite persistence is optional, controlled by Go build tags:

- `cmd/orchard-io/main_cgo.go` (build tag `cgo`): opens the database with `gorm.io/driver/sqlite` and runs `AutoMigrate` for `mllm.ChatMessage`.
- `cmd/orchard-io/main_nocgo.go` (build tag `!cgo`): logs `This build has no CGO/sqlite, persistence is disabled` and returns nil.

Dependencies: `gorm.io/gorm`, `gorm.io/driver/sqlite`, `github.com/mattn/go-sqlite3` (indirect, the CGO sqlite driver).

Build with sqlite support:

```bash
CGO_ENABLED=1 make build
```

At runtime, persistence requires the `-db` boolean switch in addition to `ORCHARD_DB` being set.

## Docker

- `make docker`: pulls/clones `https://github.com/aerth/orchard-tools` into `tmp/otools` (pulls if already a git repo), then runs `docker build --network=host -t orchard .`
- `make dockertest`: quick test run; requires a `~/.config/orchard/env` file, mounts `/etc/ssl/certs/ca-certificates.crt` read-only via `--env-file`, and sets `ORCHARD_TOOLS`.

The Dockerfile is a two-stage build:

- **Builder** (`debian:trixie-slim`): installs `build-essential`, `git`, `curl`, `ca-certificates`, and `libsqlite3-dev` (for the CGO sqlite build); installs Go (`ARG GO_VERSION=1.27.5`); downloads modules and builds with `make build` using BuildKit cache mounts.
- **Runtime** (`debian:trixie-slim`): installs runtime tools including `sqlite3`; copies the Go toolchain and `orchard-io` binary; copies `./tmp/otools` to `/home/username/src/otools`; runs as UID/GID 1000; sets `ORCHARD_TOOLS` and `ORCHARD_DB=/home/username/.local/state/orchard/orchard.db` (declared VOLUME); `orchard-io` is the ENTRYPOINT.

## Embedded Files

Found via `go:embed` grep:

In `prompts/prompts.go` (required at compile time — the `prompts` package must be present when building):

- `role.bashguard.txt` → `bashguard string`
- `role.compactor.txt` → `compactor string`
- `system.v1.md` → `system string`
- `*.md` and `*.txt` (whole directory) → `embed.FS`

Also in `pkg/compression/compressor_test.go` (test-only): `test.convo.big.json`.

## Notes

- Without `ORCHARD_TOOLS`, the agent only has the default `run_bash` tool; toolboxes are dynamic tools you create as scripts (bash, python, lua) per [orchard-tools](https://github.com/aerth/orchard-tools).
- The agent executes code provided by the LLM with no confirmations; use `--no-bash` to restrict to toolbox tools only.
