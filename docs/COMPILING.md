# Compiling `./cmd/orchard-io`

## Overview

The `orchard-io` program is the main command-line agentic shell in this repository. It is built with Go and lives under `./cmd/orchard-io`. The source is in `cmd/orchard-io/` with build-tagged variants for optional SQLite persistence.

## Prerequisites

- Go toolchain (the repository targets `go 1.27.0` per `go.mod`)
- For SQLite support: `libsqlite3-dev` and `CGO_ENABLED=1`
- The `prompts/` directory must be present at compile time (see [Embedded Files](#embedded-files))

## Using the Makefile

The root `Makefile` defines the following targets relevant to building `orchard-io`:

### `make build`

Builds all commands under `./cmd/...`, placing binaries in `./bin/`:

```bash
make build
```

The build embeds version, commit, and buildtime via ldflags:

```
-X main.version=${version} -X main.buildtime=$(date -u +%Y-%m-%dT%H:%M:%SZ) -X main.commit=${commit}
```

After building, run:

```bash
./bin/orchard-io
```

### `make install`

Installs the built binary and the `orchard` wrapper script to `${PREFIX}/bin` (default `${HOME}/bin`):

```bash
make install          # installs to ~/bin by default
PREFIX=/usr/local make install
```

### `make clean`

Removes the `bin/` directory:

```bash
make clean
```

### `make all`

Runs `clean`, `build`, and `testc`.

## SQLite Support (CGO_ENABLED)

SQLite conversation persistence is optional and controlled by Go build tags and `CGO_ENABLED`.

Two build-tagged source files implement the `opendb` function:

| File | Build tag | Behavior |
|------|-----------|----------|
| `cmd/orchard-io/main_cgo.go` | `//go:build cgo` | Opens the database with `gorm.io/driver/sqlite` and runs `AutoMigrate` for `mllm.ChatMessage` |
| `cmd/orchard-io/main_nocgo.go` | `//go:build !cgo` | Logs `This build has no CGO/sqlite, persistence is disabled` and returns nil |

### Building with SQLite

```bash
CGO_ENABLED=1 make build
```

This requires `libsqlite3-dev` to be installed on the build system (the CGO driver `github.com/mattn/go-sqlite3` links against it).

### Building without SQLite

```bash
CGO_ENABLED=0 make build
```

Or simply:

```bash
make build
```

When built without CGO, persistence is disabled at runtime.

### Runtime usage of SQLite

To use the `$ORCHARD_DB` SQLite database file for persistence, you must also pass the `-db` boolean flag on the command line:

```bash
ORCHARD_DB=~/.local/state/orchard/orchard.db ./bin/orchard-io -db <<<"your prompt"
```

Without `-db`, the database is not opened even if `ORCHARD_DB` is set.

### Dependencies (from `go.mod`)

- `gorm.io/gorm v1.31.2`
- `gorm.io/driver/sqlite v1.6.0`
- `github.com/mattn/go-sqlite3 v1.14.53` (indirect, the CGO SQLite driver)

## Docker

The repository includes a two-stage `Dockerfile` for building and running `orchard-io` in a container.

### `make docker`

This target clones (or pulls) `https://github.com/aerth/orchard-tools` into `tmp/otools`, then builds the Docker image:

```bash
make docker
# built container, run 'make dockertest' to try it out
```

Under the hood:

```bash
docker build --network=host -t orchard .
```

### `make dockertest`

Runs the built container with `--network=host`, mounts CA certificates, sets a hostname, loads `~/.config/orchard/env` if present, and passes `ORCHARD_TOOLS=/home/username/src/otools`:

```bash
make dockertest
```

Requires a `~/.config/orchard/env` file.

### Dockerfile stages

**Builder** (`debian:trixie-slim`, pinned by digest `sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979`):

- `ARG GO_VERSION=1.27.5`
- Installs `build-essential`, `git`, `curl`, `ca-certificates`, `libsqlite3-dev`
- Downloads and installs Go
- Runs `make build` with BuildKit cache mounts for `/go/pkg/mod` and `/root/.cache/go-build`

**Runtime** (`debian:trixie-slim`, same pinned digest):

- Installs runtime tools: `bash`, `binutils`, `build-essential`, `curl`, `wget`, `sqlite3`, `file`, `uuid-runtime`, `man-db`, `python3`, `libsqlite3-dev`, `bat`, `gum`, `procps`, `git`, `jq`, `yq`, `less`, `tmux`, `net-tools`, `rsync`, `gawk`, `bsdgames`, `iproute2`
- Creates user `username` with UID/GID 1000
- Copies the Go toolchain and the `orchard-io` binary to `/usr/local/bin/orchard-io`
- Copies `./tmp/otools` to `/home/username/src/otools`
- Sets `ORCHARD_TOOLS=/home/username/src/otools` and `ORCHARD_DB=/home/username/.local/state/orchard/orchard.db`
- Declares volumes `/home/username/.local/state/orchard` and `/home/username/src/otools`
- `ENTRYPOINT ["/usr/local/bin/orchard-io"]`

## Embedded Files (`go:embed`)

All `go:embed` directives live in `prompts/prompts.go`. The `prompts/` directory and these files **must be present at compile time**:

| Embedded file | Go variable | Type |
|---------------|-------------|------|
| `role.bashguard.txt` | `bashguard` | `string` |
| `role.compactor.txt` | `compactor` | `string` |
| `system.v1.md` | `system` | `string` |
| `*.md *.txt` (all matching files in `prompts/`) | `FS` | `embed.FS` |

The `embed.FS` variable `FS` is used by `Get()` and `GetTemplate()` in the `prompts` package to read embedded content at runtime. If the `prompts/` directory is missing or incomplete, compilation will fail.