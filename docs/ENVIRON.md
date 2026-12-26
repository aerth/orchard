# Orchard Environment Variables Manual

Orchard is configured primarily through environment variables loaded from an env file at startup. This manual documents every variable read by the codebase (`os.Getenv` usage), where it matters, and how env files are resolved.

## Env Files

The env file is loaded at boot via `pkg/orchardenv` (`LoadEnv`, `godotenv` format, i.e. `KEY=value` lines).

| Situation | Result |
|---|---|
| No `-e` flag, no `ORCHARD_ENV` | `~/.config/orchard/env` |
| `-e testing` (or `ORCHARD_ENV=testing`) | `~/.config/orchard/env.testing` |
| `-e` value with a dot (e.g. `foo.env`, `.env`) | treated as a filename inside `~/.config/orchard/` |
| `-e /abs/path` or existing file | used as-is (absolute path) |
| `-e none` or `ORCHARD_ENV=none` | no env file loaded at all |

Related:

- **`ORCHARD_ENV`** — sets the default env-file name (same effect as the `-e` flag). `none` disables env file loading.
- **`ORCHARD_HOME`** — overrides the base config directory. When set, `~/.config/orchard` is replaced by this path (env files, config, etc.).
- **`XDG_CONFIG_HOME`** — if `ORCHARD_HOME` is unset and `XDG_CONFIG_HOME` is set, the orchard dir becomes `$XDG_CONFIG_HOME/orchard`; otherwise it falls back to `$HOME/.config/orchard`.

Example `~/.config/orchard/env`:

```sh
ORCHARD_TOOLS=~/src/mytools
ORCHARD_DB=~/.local/share/orchard/orchard.db
LLM_THINK=high
```

## Core Configuration

| Variable | Values | Effect |
|---|---|---|
| `ORCHARD_HOME` | path | Overrides the orchard config dir (default `~/.config/orchard`) |
| `ORCHARD_CONFIG` | path, or `none` | Overrides the `orchard.yml` project config file; `none` skips it |
| `NO_CONFIG` | any non-empty | Disables `orchard.yml` loading entirely |
| `ORCHARD_PERM` | `read` or `write` | Default permission mode; defaults to `write`. `read` makes orchard read-only |
| `ORCHARD_DB` | path (may start with `~/`) | SQLite database path. Requires the `-db` command-line flag to actually be used |
| `LLM_THINK` | e.g. `high` | Sets the default think/reasoning effort sent to the model |

## Tools

| Variable | Values | Effect |
|---|---|---|
| `ORCHARD_TOOLS` | directory path | Directory of toolboxes (dynamic tools) to load; falls back for the bash/python runner (`.venv/bin/python3`) |
| `DISABLE_TOOL_NAMES` | comma/space-separated list | Tools to remove from the available toolset |
| `ORCHARD_WITH_BASH` | `1` | Default for the `-with-bash` flag: include the `run_bash` tool allowing agent shell access |
| `ORCHARD_ALLOW_UNSUPPORTED_FEATURES` | `1` | Allow toolbox features that would otherwise be filtered at parse time |
| `ORCHARD_LOG_BASH_OUTPUTS` | `1` | Log bash tool outputs |
| `NO_SCRIPTS` | any non-empty | Disable script generation/execution in the bash tooler |

## Output & Display

| Variable | Values | Effect |
|---|---|---|
| `NO_COLOR` | any non-empty | Standard no-color convention; disables colorized think output |
| `ORCHARD_NO_COLOR` | any non-empty | Same, orchard-specific |
| `ORCHARD_NO_USAGE` | any non-empty | Don't request usage stats from the model (`include_usage` disabled) |
| `NORMAL_IO` | any non-empty | Skip the special fd streams 3–6, use normal stdout/stderr |
| `ORCHARD_PRINT` | `1` | Always print (used by liborchard export/print paths) |
| `NO_IMAGE_ATTACH` | any non-empty | Disable bracketed image path attachment in vision |
| `ORCHARD_TRIM_THINK` | `1` | Trim thinking output |

## Behavior & Flow

| Variable | Values | Effect |
|---|---|---|
| `ORCHARD_DEPTH` | integer | Recursion depth tracker; each nested orchard invocation increments it. Nested (depth > 1) instances don't write think output to `/dev/tty` |
| `ORCHARD_WAIT` | `1` | Disable background jobs (run jobs in foreground/wait) |
| `NO_CHECK_EMPTY` | any non-empty | Skip the empty-input check at startup |
| `SUBAGENT_*` | any | Any env var prefixed `SUBAGENT_` is passed through to tool calls (prefix stripped for the tool) |

## Debug Variables (mostly tests)

| Variable | Values | Effect |
|---|---|---|
| `DEBUG_SYSTEM_PROMPT` | any non-empty | Debug system prompt handling |
| `DEBUG_PROMPT` | `1` | Debug prompt (tests) |
| `DEBUG_TOOL_GEN` | `1` | Debug toolbox parsing/tool generation |
| `ORCHARD_DEBUG_TOOLS` | `1` | Debug tool feature requirements |
| `DEBUG_COMPRESSOR` | `1` | Debug conversation compression |
| `ORCHARD_DEBUG_COMPRESSION` | `1` | Debug compression formatting |
| `ORCHARD_TEST_COMPRESSION` | any non-empty | Required to run compression tests (otherwise skipped) |
| `TERM` | e.g. `xterm-256color` | Standard terminal variable; presence gates `/dev/tty` think output and color |

## Notes

- Many standard environment variables (`XDG_*`, `HOME`, `USER`, `PATH`, `SHELL`, Go toolchain vars like `GOPATH`, `GOCACHE`, etc.) are whitelisted (`okkeys` in `pkg/orchardenv/env.go`) and passed through to spawned tool processes; everything else is stripped unless declared in a toolbox `.env` file or prefixed with `SUBAGENT_`.
- Env file precedence: the env file can override per-tool settings, but per-tool `.env` values win over the global env file for tool calls.
- Quick sanity check of your setup: `orchard-io -check-config`.