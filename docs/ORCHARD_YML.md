# orchardyml — User Manual

`orchardyml` is the Go package (`github.com/aerth/orchard/pkg/orchardyml`) that powers **orchard.yml** project configuration. It reads a YAML config file from your project directory and applies its settings when orchard-io starts.

## The `orchard.yml` File

The default config file is `orchard.yml` in the current working directory. Its schema has three top-level sections:

| Field | Type | Purpose |
|---|---|---|
| `tool_hooks` | `map[string]string` | Per-tool hook commands; values may contain `$TOOL_NAME` and `$TOOL_ARGS` placeholders. The special keys `all` and `*` are treated as equivalent (`all` is normalized to `*`). |
| `env` | `map[string]string` | Environment variables to set for the process. |
| `args` | `map[string][]string` | Extra command-line arguments to append, keyed by command name. The key `all` (or the executable's base name, e.g. `orchard-io`) appends args unconditionally. |

Example:

```yaml
tool_hooks:
  "*" : echo "hook ran for $TOOL_NAME with $TOOL_ARGS"
env:
  MY_VAR: hello
args:
  all: ["--extra-flag"]
```

You can also prefix extension keys with `x_` (allowed field prefixes), and unknown fields are rejected (strict parsing).

## How It Loads (User-Facing Behavior)

When `orchard-io` starts, it calls `orchardyml.Load()`, which:

1. **Skip checks**: If `NO_CONFIG` env var is set (any value), or `ORCHARD_CONFIG=none`, config loading is skipped entirely.
2. **Config file override**: If `ORCHARD_CONFIG` is set to a path, that file is used instead of `orchard.yml`.
3. **CLI flags**: `-c <path>` sets an explicit config file path; `-C <dir>` sets a directory that a relative config path is resolved against.
4. **Missing file**: A missing `./orchard.yml` is *not* an error — it's silently ignored. But a missing **explicitly requested** config file (via `ORCHARD_CONFIG` or `-c`) is an error, and orchard-io exits with "Loading yml failed".
5. **Side effects**: On success, it copies hooks into orchard's hook map, appends `args` entries (for `all` or the running executable's name) to `os.Args`, and sets `env` variables in the process environment.

## Environment Variables

| Variable | Effect |
|---|---|
| `ORCHARD_CONFIG=<path>` | Use `<path>` as the config file instead of `orchard.yml` (missing file is fatal). |
| `ORCHARD_CONFIG=none` | Disable config loading. |
| `NO_CONFIG=<any>` | Disable config loading. |

## Command-Line Flags

| Flag | Effect |
|---|---|
| `-c <file>` | Explicit config file path (overrides `orchard.yml`). |
| `-C <dir>` | Directory to resolve a relative config path against. |

## API (for Library Users)

```go
import "github.com/aerth/orchard/pkg/orchardyml"
```

- **`Load(outHooks map[string]string) error`** — Main entry point. Call it *before* your first `flag.Func`/`flag.Parse`. Honors `NO_CONFIG` / `ORCHARD_CONFIG`, applies hooks (merged into `outHooks`), appends args to `os.Args`, and sets env vars.
- **`LocateParse() (Y, error)`** — Locates the config file (accounting for `-C` and `-c`) and parses it. Returns `os.ErrNotExist` if the file is absent.
- **`Parse(b []byte) (Y, error)`** — Parses raw YAML bytes. Strict: unknown fields error out, except keys prefixed with `x_`. Normalizes a `tool_hooks` `all` key to `*`; returns `ErrHasAll` if both `all` and `*` are present.
- **`Flag(s string) error`** — No-op flag function kept so `-c` can be registered as a flag value hook (parsing happens earlier).
- **`ToYAML() string`** — Serialize a `Y` back to YAML (panics on marshal error).
- **`ErrHasAll`** — Sentinel error for the `all` + `*` conflict.

## Notes & Gotchas

- YAML decoding errors are logged via `slog.Error` and returned; parsing continues with a zero-valued config for other fields.
- `tool_hooks` values support `$TOOL_NAME` / `$TOOL_ARGS` substitution by the caller (orchard-io applies these when running tools).
- Args keyed by the executable's base name let you ship per-binary config (e.g., an `args: orchard-io:` section).