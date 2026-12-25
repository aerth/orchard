# Orchard YAML Configuration Manual

## Overview

The `orchardyml` package reads and applies project-specific configuration from an `orchard.yml` file located in the current working directory. It is loaded automatically when orchard-io starts, unless explicitly disabled.

## Configuration File

**Location:** `./orchard.yml` (project directory)

**Format:** YAML with strict field checking. Fields prefixed with `x_` are allowed for extensibility.

### Example `orchard.yml`

```yaml
tool_hooks:
  build: "go build ./..."
  test: "go test ./..."
  "*": "echo running hook for $TOOL_NAME"

env:
  ORCHARD_DEBUG: "1"
  GOFLAGS: "-mod=mod"

args:
  all:
    - "--verbose"
  orchard:
    - "--config=./orchard.yml"
```

## Configuration Sections

### `tool_hooks`

A map of command names to shell command templates. Commands may contain `$TOOL_NAME` and `$TOOL_ARGS` placeholders which are substituted at runtime.

- The special key `"*"` (or `"all"`) defines a hook that runs for all tools.
- You cannot specify both `"all"` and `"*"` simultaneously — this produces an error. If `"all"` is used alone, it is automatically renamed to `"*"`.

### `env`

Environment variables to set before the application runs. Each key-value pair is set via `os.Setenv`.

### `args`

Command-line arguments to append to `os.Args` at startup:

- `args.all` — arguments appended for every invocation.
- `args.<executable-basename>` — arguments appended only when running that specific executable (e.g., `args.orchard` for the `orchard` binary).

## Usage

### Automatic Loading

Call `orchardyml.Load()` early in your program, before any flag parsing:

```go
import "github.com/aerth/orchard/pkg/orchardyml"

func main() {
    if err := orchardyml.Load(); err != nil {
        log.Fatal(err)
    }
    // ... rest of program
}
```

`Load()` performs the following:
1. Skips loading if `NO_CONFIG` environment variable is set.
2. Skips loading if `ORCHARD_CONFIG` is set to `"none"`.
3. Reads and parses `./orchard.yml`.
4. Merges `tool_hooks` into `orchard.Custom.PostToolHookCommands`.
5. Appends `args.all` and `args.<executable>` to `os.Args`.
6. Sets all environment variables from `env`.

### Manual Parsing

To parse YAML bytes directly without applying them:

```go
y, err := orchardyml.Parse([]byte(yamlContent))
if err != nil {
    // handle error
}
```

To locate and parse `./orchard.yml` automatically:

```go
y, err := orchardyml.LocateParse()
if err != nil {
    // handle error (includes os.ErrNotExist if file missing)
}
```

To serialize a `Y` struct back to YAML:

```go
yamlStr := y.ToYAML()
```

## Environment Variables

| Variable | Effect |
|----------|--------|
| `NO_CONFIG` | If set to any value, `Load()` does nothing. |
| `ORCHARD_CONFIG` | If set to `"none"`, `Load()` does nothing. |

## Errors

- `orchardyml.ErrHasAll` — Returned when both `"all"` and `"*"` keys are present in `tool_hooks`.
- `os.ErrNotExist` — Returned by `LocateParse()` when `./orchard.yml` does not exist (treated as non-fatal by `Load()`).

## Notes

- Unknown YAML fields are rejected (strict mode), except those prefixed with `x_`.
- The `Load()` function modifies `os.Args`, environment variables, and global hook state. Call it before parsing command-line flags.
