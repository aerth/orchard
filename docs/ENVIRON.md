# Orchard Environment Variable Manual

## Overview

Orchard reads environment variables from a shell environment file and from `os.Getenv` calls throughout the Go codebase. The default environment file is `~/.config/orchard/env`.

## Environment File Loading

### Default File

- `~/.config/orchard/env` (via XDG_CONFIG_HOME or HOME fallback)

### The `-e` Flag

The `-e` flag selects a different environment file:
- `-e testing` => `~/.config/orchard/env.testing`
- `-e dev` => `~/.config/orchard/env.dev`
- `-e none` => no environment file is loaded
- `-e ./path/to/file` or `-e /abs/path` => loads that specific path

### Resolution Order

1. If `ORCHARD_ENV` is set, use it as the env file path.
2. If `-e <name>` is a bare name (no slash), resolve to `~/.config/orchard/env.<name>` (or `$XDG_CONFIG_HOME/orchard/env.<name>`).
3. Fallback locations: `$XDG_CONFIG_HOME/orchard/env`, `$HOME/.config/orchard/env`, `/etc/orchard/env`.

### Code Reference

`pkg/orchardenv/loader.go` — `LoadEnv(envFile string)`

---

## Environment Variables Reference

### Configuration & Control

| Variable | Description | Default / Behavior |
|----------|-------------|---------------------|
| `ORCHARD_ENV` | Path to the environment file to load | Defaults to `~/.config/orchard/env` |
| `ORCHARD_CONFIG` | If set to `"none"`, skips loading `./orchard.yml` | — |
| `NO_CONFIG` | If set to any value, skips loading `./orchard.yml` | — |
| `ORCHARD_DEPTH` | Recursion depth limit. If `"5"`, the program exits with an error. Otherwise defaults to `1`. | `1` |
| `ORCHARD_TOOLS` | Path to a directory containing custom toolboxes | — |
| `ORCHARD_DB` | Path to the SQLite database file (used with `-db` flag) | — |
| `ORCHARD_NOW` | Internal timestamp override | — |
| `ORCHARD_PRINT` | If `"1"`, forces output even without a callback/writer | — |

### Debugging

| Variable | Description | Behavior |
|----------|-------------|----------|
| `DEBUG_PROMPT` | Enables prompt debugging | If `"1"`, sets `debugging = true` |
| `DEBUG_SYSTEM_PROMPT` | Enables system prompt debugging | If non-empty, prints the system prompt |
| `DEBUG_COMPRESSOR` | Enables compactor/conversation compression debugging | If `"1"`, enables debug output |
| `DEBUG_TOOL_GEN` | Enables tool generation debugging | If `"1"`, enables debug output |
| `ORCHARD_TEST_COMPRESSION` | Test compression flag | If empty, skips compression in tests |

### Tooling & Scripting

| Variable | Description | Behavior |
|----------|-------------|----------|
| `NO_SCRIPTS` | Disables script execution in bash tool | If non-empty, scripts are disabled |
| `DISABLE_TOOL_NAMES` | Comma/space-separated list of tool names to disable | Used by `toolboxes.New()` to filter tools |

### LLM / Output

| Variable | Description | Behavior |
|----------|-------------|----------|
| `LLM_THINK` | Sets the thinking mode for LLM requests | If non-empty, sets `defaults.Think` |
| `TERM` | Terminal type | If non-empty, enables colored thinking |
| `NO_COLOR` | Disables colored output | If empty and `TERM` is set, dim colors are enabled |
| `ORCHARD_NO_USAGE` | Disables usage statistics | If empty, usage stats are included in stream output |

### Environment Pass-Through to Tools (OKENVNAMES)

The following environment variables are considered "OK" and may be passed through to tool executions. They are collected by `pkg/orchardenv/env.go` via `OKENVNAMES()`:

```
XDG_CONFIG_DIRS, XDG_SESSION_PATH, XDG_MENU_PREFIX, XDG_BACKEND,
XDG_DATA_HOME, XDG_CONFIG_HOME, XDG_SEAT, XDG_SESSION_DESKTOP,
XDG_SESSION_TYPE, XDG_CURRENT_DESKTOP, XDG_SEAT_PATH, XDG_CACHE_HOME,
XDG_SESSION_CLASS, XDG_VTNR, XDG_SESSION_ID, XDG_STATE_HOME,
XDG_RUNTIME_DIR, XDG_DATA_DIRS, GPG_TTY, WINDOWID, PATH, HOME, USER,
PWD, SHELL, EDITOR, VISUAL, LANG, TERM, WAYLAND_DISPLAY,
HYPRLAND_INSTANCE_SIGNATURE, DISPLAY, DBUS_SESSION_BUS_ADDRESS,
CUDA_PATH, NVCC_CCBIN, PYTHONPATH, VIRTUAL_ENV, NODE_ENV,
GOWORK, GOPATH, GOBIN, GOCACHE, GOTOOLCHAIN, GOFLAGS, GO111MODULE,
GODEBUG, ORCHARD_DEPTH
```

Additional internal names included in extended map:
- `ORCHARD_NOW`
- `ORCHARD_CONFIG`

---

## Examples

### Basic Usage

```bash
# Create default env file
cat > ~/.config/orchard/env << 'EOF'
ORCHARD_TOOLS=/home/user/otools
ORCHARD_DB=/home/user/orchard.db
LLM_THINK=true
EOF

# Run orchard-io
orchard-io "write a hello world program"
```

### Using a Different Env File

```bash
# Load testing environment
orchard-io -e testing "run tests"

# Load custom env file
orchard-io -e ./deploy.env "deploy application"

# Load no env file
orchard-io -e none "run without env file"
```

### Setting via Shell Environment

```bash
export ORCHARD_ENV=~/.config/orchard/env.staging
export ORCHARD_DEPTH=3
export NO_COLOR=1
orchard-io "analyze this code"
```

---

## Source Files Referenced

- `cmd/orchard-io/main.go` — main entry point, env file flag `-e`, `ORCHARD_ENV`, `ORCHARD_DEPTH`, `ORCHARD_TOOLS`, `ORCHARD_DB`, `NO_USAGE`, `TERM`, `NO_COLOR`
- `pkg/orchardenv/loader.go` — `LoadEnv()`, env file resolution logic
- `pkg/orchardenv/env.go` — `OKENVNAMES()`, `OKENVMAP()`, `ExtendedOKENVMAP()`, `ORCHARD_DB` database path
- `pkg/orchardyml/orchardyml.go` — `NO_CONFIG`, `ORCHARD_CONFIG`, `./orchard.yml` loading
- `orchard.go` — `LLM_THINK`
- `pkg/systemprompts/systemprompt.go` — `DEBUG_SYSTEM_PROMPT`
- `pkg/compactor/v1.go` — `DEBUG_COMPRESSOR`
- `pkg/toolboxes/parse.go` — `DEBUG_TOOL_GEN`
- `pkg/toolboxes/manager.go` — `DISABLE_TOOL_NAMES`, `ORCHARD_TOOLS`
- `pkg/bashtooler/bashtooler.go` — `NO_SCRIPTS`, `ORCHARD_TOOLS`
- `pkg/builtintools/bash.go` — OKENVNAMES pass-through
- `cmd/liborchard/orchard_export.go` — `ORCHARD_TOOLS`, `ORCHARD_PRINT`
- `cmd/orchard-lite/main.go` — `ORCHARD_TOOLS`, default env file load
- `prompt_test.go` — `DEBUG_PROMPT`
- `pkg/compactor/compactor_test.go` — `ORCHARD_TEST_COMPRESSION`

*This document was generated by running `make genhelp`*
