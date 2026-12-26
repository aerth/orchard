# Orchard YAML Configuration Manual

## Overview

The `orchardyml` package parses the project-level `orchard.yml` configuration file. It is loaded early—before command-line flag parsing—and can inject environment variables, extra command-line arguments, and tool hooks into the running Orchard application.

## Configuration File

By default, Orchard looks for `orchard.yml` in the current project directory.

### Overriding the config file

- `-c <path>` — use a custom config file path instead of `orchard.yml`
- `-C <dir>` — change to `<dir>` before locating the config file (relative paths are resolved against this directory)
- `ORCHARD_CONFIG=<path>` — environment variable to set the config file path
- `ORCHARD_CONFIG=none` — skip config loading entirely
- `NO_CONFIG` (any value) — skip config loading entirely

## YAML Schema

```yaml
toolhooks:
  <tool-name>: <hook command>
env:
  <VAR>: <value>
args:
  <command>:
    - <arg1>
    - <arg2>
```

### `toolhooks`

A map of tool names to hook command strings. Hook strings may contain the placeholders `$TOOL_NAME` and `$TOOL_ARGS`.

The special key `all` is an alias for `*` (wildcard). If both `all` and `*` are present, loading fails with an error. Otherwise, `all` is automatically renamed to `*`.

### `env`

A map of environment variable names to values. These are set via `os.Setenv` when the config is loaded.

### `args`

A map of command names to slices of extra arguments. These are appended to `os.Args` before flag parsing:

- `all` — arguments appended to every invocation (aliased to `*`)
- `<executable basename>` — arguments appended only when running that specific binary (e.g. `orchard-tui`)

## API

### `Load(outHooks map[string]string) error`

Loads and parses `orchard.yml`. Must be called before `flag.Parse`.

Effects:
- Reads the config file (location controlled by `ORCHARD_CONFIG`, `-c`, `-C`)
- Copies `toolhooks` into `outHooks` if non-nil
- Appends `args["all"]` and `args[<exe basename>]` to `os.Args`
- Sets all `env` variables in the process environment

Returns `nil` if no config file exists (default path). Returns an error if the specified file cannot be read or parsed, or if both `all` and `*` toolhooks are defined.

### `Parse(b []byte) (Y, error)`

Parses raw YAML bytes into a `Y` struct. Unknown fields are rejected; fields prefixed with `x_` are allowed.

### `Flag(s string) error`

Sets the config filename. No-op in practice because parsing happens before `flag.Parse`.

### `Y.ToYAML() string`

Serializes a `Y` struct back to YAML.

## `Y` Struct

| Field | YAML Key | Type | Description |
|-------|----------|------|-------------|
| `ToolHooks` | `toolhooks` | `map[string]string` | Tool name → hook command (may contain `$TOOL_NAME` `$TOOL_ARGS`) |
| `Env` | `env` | `map[string]string` | Environment variables to inject |
| `Args` | `args` | `map[string][]string` | Command name → extra arguments |

## Usage Notes

- Config loading is intentionally early: it mutates `os.Args` and the environment before your application's own flag parsing runs.
- If you want no config at all, set `NO_CONFIG=1` or `ORCHARD_CONFIG=none`.
- Tool hooks use `*` as the wildcard key; `all` is accepted as a convenience alias.