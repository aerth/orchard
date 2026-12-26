# Orchard Toolmaker Manual

Write a Bash, Python, or Lua script with a few header comments, drop it in a toolbox folder, and your AI agent can call it as a tool — no Go programming, no rebuild.

## How It Works

Orchard scans your tool directory (`ORCHARD_TOOLS`) for subdirectories called **toolboxes**. Each toolbox contains scripts. Every script with a supported extension (`.bash`, `.py`, `.lua`) becomes one tool. The tool name is the script filename minus its extension (e.g. `grep.bash` → tool `grep`).

Tool metadata (description, parameters, features) is read from header comments at the top of the script, or from an optional `<script>.spec.json` sidecar file.

## File Layout

```
$ORCHARD_TOOLS/
  web/
    grep.bash          # → tool: grep  (toolbox: web)
    fetch.py           # → tool: fetch
    .env               # secrets for this toolbox
  utils/
    list_dir.lua       # → tool: list_dir
```

## Header Comments

Metadata lines must appear before any non-comment, non-shebang code. Once the parser hits real code, it stops looking for metadata (unless a description was already found).

### Bash / Python (`#`)

```bash
#!/bin/bash
# Description: Search files with ripgrep.
# Param: phrase - The text to search for [string] [required]
# Param: path - Directory to search (default: current) [string] [optional]
# Feature: env:API_KEY
```

### Lua (`--`)

```lua
-- Description: List files in a directory.
-- Param: dir - The directory path [string] [required]
-- Feature: path:ls
```

### Metadata Directives

| Directive | Meaning |
|-----------|---------|
| `# Description: ...` | Tool description shown to the LLM. Can span multiple consecutive lines. |
| `# Param: name - desc [type] [optional\|required]` | Defines a typed parameter. |
| `# Feature: name:args` | Declares a tool feature (see Features below). |

### Param Syntax

```
# Param: <name> - <description> [<type>] [optional|required]
```

- **name** — the parameter name passed to the script.
- **description** — human-readable description for the LLM.
- **type** — one of: `string`, `integer`, `int`, `number`, `float`, `double`, `decimal`, `boolean`, `bool`, `array`, `list`. Defaults to `string`.
- **optional** / **required** — whether the LLM must supply it. Defaults to optional if omitted.

**Special tags:**
- `hidden` — parameter is synthetic (injected by features, not shown to the LLM).

If no brackets are provided, the type defaults to `string` and a warning is logged.

### Examples

**Bash — grep tool:**

```bash
#!/bin/bash
# Description: Use ripgrep to find line-numbers and filenames for keywords.
# Param: phrase - The text to search for [string] [required]
# Param: path - Path to the file or directory (default: all subdirectories) [string] [optional]
flags=(--line-number --word-regexp)
rg "${flags[@]}" "${1}" "${2:-.}"
```

**Python — read_file tool:**

```python
# Description: Read the contents of a file.
# Param: path - Path to the file to read [string] [required]
# Feature: path:cat
import sys
path = sys.argv[1]
print(open(path).read())
```

**Lua — list_dir tool:**

```lua
-- Description: List entries in a directory.
-- Param: dir - Directory path [string] [required]
-- Feature: path:ls
local dir = arg[1]
-- ...
```

## JSON Spec Sidecar

Instead of header comments, you can place a `<scriptname>.spec.json` file next to your script:

```json
{
  "name": "grep",
  "description": "Search files with ripgrep.",
  "parameters": {
    "type": "object",
    "required": ["phrase"],
    "properties": {
      "phrase": { "type": "string", "description": "The text to search for" },
      "path": { "type": "string", "description": "Directory to search" }
    }
  },
  "features": [
    { "Name": "env", "Args": "API_KEY" }
  ]
}
```

## Features

Features modify tool behavior or inject values. Supported feature names:

| Feature | Args | Meaning |
|---------|------|---------|
| `env` | `VAR1,VAR2` | Requires these environment variables to be set (checked against `.env` files and process env). |
| `path` | `cmd1,cmd2` | Requires these executables to be in `$PATH`. |
| `perm` | `read` or `write` | Declares read/write permission. `write` is rejected in read-only sessions. |
| `background` | (none) | Runs the tool as a background job (not yet fully implemented; waits synchronously in this build). |
| `wait` | `true`/`false` | Whether to wait for completion. |
| `database` | (none) | Injects the conversation database path as `database` arg. |
| `thread_id` | (none) | Injects the conversation thread ID as `thread_id` arg. |
| `bgdir` | (none) | Injects the background jobs directory as `bgdir` arg. |
| `jobs_list` | (none) | Injects the list of background jobs as `jobs_list` arg. |
| `job_id` | (none) | Reserved — always injected automatically; do not use as a param name. |

Unknown features cause the tool to be skipped unless `ORCHARD_ALLOW_UNSUPPORTED_FEATURES=1`.

## Environment & Secrets

Each toolbox directory may contain a `.env` file. Variables from it are loaded when the tool executes, alongside relevant process environment variables. Tool arguments are passed to the script as environment variables prefixed with `TOOLARG_` (e.g. `TOOLARG_PHRASE=...`) and as positional command-line arguments in the order declared.

The `ORCHARD_DEPTH` variable is also set (incremented from the parent session).

## Execution

Scripts are executed by extension:
- `.bash` → `bashtooler.RunBash`
- `.py` → `bashtooler.RunPy`
- `.lua` → `bashtooler.RunLua`

Positional arguments are passed in parameter declaration order. The script's stdout is captured and returned to the LLM as the tool result. If the output is an image (`image/` content type), it is returned as an image attachment.

## Debugging

- `DEBUG_TOOL_GEN=1` — logs tool parsing details.
- `ORCHARD_DEBUG_TOOLS=1` — logs tool execution details.
- Unknown bracket words or missing required env/path features cause tools to be skipped with a log warning.

## Python & Lua Quick Examples

**Python:**

```python
# Description: Echo a message back.
# Param: msg - Message to echo [string] [required]
import sys
print(sys.argv[1])
```

**Lua:**

```lua
-- Description: Echo a message back.
-- Param: msg - Message to echo [string] [required]
print(arg[1])
```
