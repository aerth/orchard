# Orchard Environment Variable Manual

## Overview

Orchard reads configuration from environment variables and an environment file. By default, Orchard loads `~/.config/orchard/env` at startup. The `-e` flag allows using a different environment file:

- `-e testing` → loads `~/.config/orchard/env.testing`
- `-e none` → skips loading any env file entirely
- `-e /path/to/custom.env` → loads an absolute path

The env file format is standard `KEY=VALUE` (dotenv-style), loaded via [`godotenv`](https://github.com/joho/godotenv).

---

## Env File Loading Priority

1. **`-e none`** or `ORCHARD_ENV=none` — no env file is loaded.
2. **`-e <name>`** / `ORCHARD_ENV=<name>` — loads `~/.config/orchard/env.<name>` if `<name>` has no path separator and no dot. If it contains a dot or path separator, it is treated as a path relative to `~/.config/orchard/` or an absolute path.
3. **Default** — loads `~/.config/orchard/env` if it exists (silently skipped if missing).

The config directory is resolved as:
- `$ORCHARD_HOME` if set, otherwise
- `$XDG_CONFIG_HOME/orchard` if set, otherwise
- `~/.config/orchard`

---

## Core Orchard Environment Variables

| Variable | Values | Default | Description |
|---|---|---|---|
| `ORCHARD_PERM` | `read`, `write` | `write` | Session permission mode. `read` removes bash/write tools (read-only mode). |
| `ORCHARD_HOME` | path | `~/.config/orchard` | Override the orchard configuration directory. |
| `ORCHARD_DEPTH` | integer | `1` | Recursion depth for nested orchard invocations. Max depth is 5; exceeding it aborts. Incremented by +1 for toolbox script execution. |
| `ORCHARD_CONFIG` | path or `none` | `orchard.yml` | Path to project `orchard.yml` config. Set to `none` to skip loading. Also checked by `NO_CONFIG`. |
| `NO_CONFIG` | any non-empty | — | If set, skips loading `orchard.yml` entirely. |
| `ORCHARD_DB` | path | — | SQLite database path for conversation history. Required with `-db` flag. `~` is expanded. |
| `ORCHARD_TOOLS` | path | — | Directory containing dynamic toolbox scripts (`.bash`, `.py`, `.lua`, etc.). |
| `ORCHARD_ENV` | name or `none` | — | Selects env file (same as `-e` flag). `none` disables env file loading. |
| `ORCHARD_PRINT` | `1` | — | liborchard: forces output even without a callback. |
| `ORCHARD_WITH_BASH` | `1` | — | Include the `run_bash` tool in orchard-io. |
| `ORCHARD_NO_USAGE` | any non-empty | — | If set, disables LLM usage statistics streaming. |
| `ORCHARD_NO_COLOR` | any non-empty | — | Disables ANSI colorization of think output. |
| `ORCHARD_LOG_BASH_OUTPUTS` | `1` | — | Log bash command outputs to slog. |
| `ORCHARD_ALLOW_UNSUPPORTED_FEATURES` | `1` | — | Allow toolbox features not in the supported list. |
| `ORCHARD_DEBUG_TOOLS` | `1` | — | Enable debug output for toolbox feature parsing. |
| `ORCHARD_WAIT` | `1` | — | Disable background jobs; run tools in foreground. |
| `ORCHARD_TRIM_THINK` | `1` | — | Trim reasoning from older conversation messages (keeps last 3). |
| `ORCHARD_DEBUG_COMPRESSION` | `1` | — | Enable debug logging for conversation compression. |
| `DEBUG_COMPRESSOR` | `1` | — | Enable compressor debug mode (also enabled during Go testing). |
| `ORCHARD_TEST_COMPRESSION` | any non-empty | — | Required to run compression tests (skips test if unset). |
| `DEBUG_SYSTEM_PROMPT` | any non-empty | — | Print system prompt to stdout for debugging. |
| `DEBUG_PROMPT` | `1` | — | Debug system prompt output (test only). |
| `DEBUG_TOOL_GEN` | `1` | — | Debug toolbox script parsing/generation. |
| `NO_IMAGE_ATTACH` | any non-empty | — | Disable automatic image attachment from bracketed paths in prompts. |
| `DISABLE_TOOL_NAMES` | comma/space list | — | Tool names to exclude from the toolbox. |
| `NO_SCRIPTS` | any non-empty | — | Disable execution of Python/Lua scripts in toolboxes. |
| `PRINT_BASH` | any non-empty | — | Echo bash commands being executed. |
| `LLM_THINK` | string | — | Default thinking setting for LLM requests (e.g. `"low"`, `"none"`). |
| `NORMAL_IO` | `1` | — | Skip file-descriptor streams 3,4,5,6 for think/tool/usage output. |
| `NO_CHECK_EMPTY` | any non-empty | — | Skip the empty-input check. |
| `TERM` | any non-empty | — | Detected terminal; enables tty think output (depth 1 only) and colorization. |
| `NO_COLOR` | any non-empty | — | Disable color output (standard convention). |

---

## XDG / System Variables (Safe to Pass to Tools)

The following variables are considered "safe" and are passed through to toolbox script executions via `OKENVNAMES()`:

```
XDG_CONFIG_DIRS, XDG_SESSION_PATH, XDG_MENU_PREFIX, XDG_BACKEND,
XDG_DATA_HOME, XDG_CONFIG_HOME, XDG_SEAT, XDG_SESSION_DESKTOP,
XDG_SESSION_TYPE, XDG_CURRENT_DESKTOP, XDG_SEAT_PATH,
XDG_SESSION_ID, XDG_STATE_HOME, XDG_RUNTIME_DIR, XDG_DATA_DIRS,
GPG_TTY, WINDOWID, PATH, HOME, USER, PWD, SHELL, EDITOR, VISUAL,
LANG, TERM, WAYLAND_DISPLAY, HYPRLAND_INSTANCE_SIGNATURE, DISPLAY,
DBUS_SESSION_BUS_ADDRESS, CUDA_PATH, NVCC_CCBIN, PYTHONPATH,
VIRTUAL_ENV, NODE_ENV, GOWORK, GOPATH, GOBIN, GOCACHE, GOTOOLCHAIN,
GOFLAGS, GO111MODULE, GODEBUG
```

Any environment variable prefixed with `SUBAGENT_` is also passed through to tool calls (with the prefix stripped).

---

## orchard.yml Environment Block

Project-level `orchard.yml` can define environment variables directly:

```yaml
env:
  ORCHARD_TOOLS: /home/user/otools
  LLM_THINK: low
  MY_CUSTOM_VAR: value
```

These are applied via `os.Setenv` at startup, before the env file is loaded. The env file (dotenv) can override them.

---

## Typical `~/.config/orchard/env` Example

```dotenv
# Orchard core
ORCHARD_PERM=write
ORCHARD_DEPTH=1

# LLM settings
LLM_THINK=low
ORCHARD_TRIM_THINK=1

# Tooling
ORCHARD_TOOLS=/home/username/otools
DISABLE_TOOL_NAMES=

# Database
ORCHARD_DB=~/.config/orchard/orchard.db

# Behavior
ORCHARD_WITH_BASH=1
ORCHARD_NO_COLOR=
NO_IMAGE_ATTACH=

# Debugging (set to 1 to enable)
DEBUG_COMPRESSOR=
ORCHARD_DEBUG_COMPRESSION=
ORCHARD_DEBUG_TOOLS=
DEBUG_SYSTEM_PROMPT=
```

---

## Usage Examples

```bash
# Default env file
orchard-io <<< "summarize this code"

# Different env file
orchard-io -e testing <<< "use testing config"

# No env file
orchard-io -e none <<< "no env file loaded"

# Read-only mode
ORCHARD_PERM=read orchard-io <<< "read-only session"

# Custom tool directory
ORCHARD_TOOLS=/opt/my-tools orchard-io <<< "use custom tools"

# Disable background jobs (run synchronously)
ORCHARD_WAIT=1 orchard-io <<< "synchronous tool execution"
```

---

## Notes

- The `-e` flag and `ORCHARD_ENV` are checked early in startup, before `orchard.yml` is loaded.
- `orchard.yml` env block is applied via `os.Setenv` and can be overridden by the dotenv file.
- Environment variables are read at package initialization time (var declarations) and at runtime (function calls), depending on the variable.
- Toolbox scripts receive a sanitized environment consisting of the XDG/system safe vars plus any `SUBAGENT_*` prefixed vars.
