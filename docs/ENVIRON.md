# Orchard Environment Variable Manual

## How Orchard Loads Environment Files

Orchard reads its configuration from a dotenv file at startup (via `pkg/orchardenv`):

- By default, the env file is `~/.config/orchard/env` (respects `XDG_CONFIG_HOME`, falling back to `$HOME/.config`).
- The `-e` flag (or `ORCHARD_ENV`) selects an alternate env: `-e testing` loads `~/.config/orchard/env.testing`.
- A value containing a path separator, or an existing absolute path, is used as-is.
- A word without a dot (e.g. `testing`) maps to `~/.config/orchard/env.<word>`.
- A word with a dot (e.g. `.env`, `foo.env`) maps to `~/.config/orchard/<word>`.
- `-e none` or `ORCHARD_ENV=none` disables env-file loading.
- The orchard base directory can be relocated with `ORCHARD_HOME` (overrides XDG/HOME resolution).

## Core Orchard Variables

| Variable | Effect |
|---|---|
| `ORCHARD_ENV` | Same as the `-e` flag; selects the env file word (e.g. `testing` → `env.testing`). `none` disables loading. |
| `ORCHARD_HOME` | Relocate the orchard config directory (overrides `XDG_CONFIG_HOME`/`HOME` resolution). |
| `ORCHARD_TOOLS` | Directory of toolboxes (oetls) loaded as dynamic tools. Also used to locate the python venv (`.venv/bin/python3`). |
| `ORCHARD_DB` | SQLite conversation database path (`~/` is expanded). Required when using the `-db` flag. |
| `ORCHARD_CONFIG` | Alternate orchard.yml config file; `none` skips config loading. |
| `NO_CONFIG` | Set to any value to skip orchard.yml config loading entirely. |
| `NO_CHECK_EMPTY` | Set to anything to skip the empty-prompt check. |
| `NORMAL_IO` | Set to any value to skip fd streams 3–6; use normal stdout/stderr. |
| `LLM_THINK` | Default value for the `Think` option (thinking/reasoning effort), e.g. `low`, `high`. |
| `ORCHARD_TRIM_THINK` | `1` trims thinking output. |
| `ORCHARD_WITH_BASH` | `1` includes the `run_bash` tool (agent shell access), equivalent to `-with-bash`. |
| `ORCHARD_NO_USAGE` | Skip requesting token usage stats (`include_usage`) from the LLM stream. |
| `ORCHARD_PRINT` | `1` always print mode. |
| `ORCHARD_WAIT` | `1` run jobs in the foreground instead of the background. |
| `ORCHARD_DEPTH` | Recursion depth counter; incremented by nested orchard invocations so children can detect they are subagents. |
| `ORCHARD_NOW` | Internal (inherited like `ORCHARD_CONFIG`). |
| `DISABLE_TOOL_NAMES` | Comma- or space-separated list of tool names to remove from the toolbox. |
| `ORCHARD_ALLOW_UNSUPPORTED_FEATURES` | `1` permits tools with unsupported feature requirements. |
| `SUBAGENT_`* | Any env var prefixed `SUBAGENT_` is passed through to tool calls (with the prefix stripped). |

## Output, Color & Terminal

| Variable | Effect |
|---|---|
| `TERM` | Terminal type; enables colored/dimmed "think" output and terminal-aware writers when set. |
| `NO_COLOR` | Standard no-color convention; disables think coloring. |
| `ORCHARD_NO_COLOR` | Orchard-specific color disable. |
| `PRINT_BASH` | Echo bash tool commands. |
| `NO_SCRIPTS` | Disable script handling in bashtooler. |
| `ORCHARD_LOG_BASH_OUTPUTS` | `1` logs bash tool outputs. |

## Debugging Variables

| Variable | Effect |
|---|---|
| `DEBUG_PROMPT` | `1` debug prompt construction (tests). |
| `DEBUG_SYSTEM_PROMPT` | Any value dumps the system prompt. |
| `DEBUG_TOOL_GEN` | `1` debug tool-generation metadata parsing. |
| `ORCHARD_DEBUG_TOOLS` | `1` debug toolbox loading. |
| `DEBUG_COMPRESSOR` | `1` debug conversation compression. |
| `ORCHARD_DEBUG_COMPRESSION` | `1` debug compression routine message formatting. |

## Test-Only Variables

| Variable | Effect |
|---|---|
| `ORCHARD_TEST_COMPRESSION` | Must be non-empty to run compression tests. |

## Inherited / Passed-Through Variables

Only the following are considered safe to pass into tool calls (plus all `XDG_*` and `SUBAGENT_*` vars). Adding more is done by creating a `.env` file inside an `ORCHARD_TOOLS` directory:

- Display/session: `DISPLAY`, `WAYLAND_DISPLAY`, `HYPRLAND_INSTANCE_SIGNATURE`, `DBUS_SESSION_BUS_ADDRESS`, `WINDOWID`, `GPG_TTY`
- XDG: `XDG_CONFIG_DIRS`, `XDG_SESSION_PATH`, `XDG_MENU_PREFIX`, `XDG_BACKEND`, `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, `XDG_SEAT`, `XDG_SESSION_DESKTOP`, `XDG_SESSION_TYPE`, `XDG_CURRENT_DESKTOP`, `XDG_SEAT_PATH`, `XDG_CACHE_HOME`, `XDG_SESSION_CLASS`, `XDG_VTNR`, `XDG_SESSION_ID`, `XDG_STATE_HOME`, `XDG_RUNTIME_DIR`, `XDG_DATA_DIRS`
- Basic: `PATH`, `HOME`, `USER`, `PWD`, `SHELL`, `EDITOR`, `VISUAL`, `LANG`, `TERM`
- Runtime/GPU: `CUDA_PATH`, `NVCC_CCBIN`, `PYTHONPATH`, `VIRTUAL_ENV`, `NODE_ENV`
- Go toolchain: `GOWORK`, `GOPATH`, `GOBIN`, `GOCACHE`, `GOTOOLCHAIN`, `GOFLAGS`, `GO111MODULE`, `GODEBUG`

## Example

`~/.config/orchard/env`:

```sh
export ORCHARD_TOOLS="$HOME/src/mytools"
export ORCHARD_DB="$HOME/.config/orchard/convs.sqlite"
export ORCHARD_WITH_BASH=1
export LLM_THINK=low
```

Then `orchard -e testing` loads `~/.config/orchard/env.testing` instead.
