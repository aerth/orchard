# Toolbox Feature Manual

A guide for script writers (tool makers) who use features in their orchard toolbox tool scripts.

## Overview

Features are optional metadata declared in a tool script's header comments. They let a tool declare requirements (e.g., "needs `rg` in PATH", "needs `API_KEY` env var"), request runtime context (e.g., the conversation database path, thread ID, background job directory), or control execution behavior (e.g., run in the background).

Features are declared with header comments like:

```bash
# Feature: env:FOO,BAR
# Feature: path:rg,fd
# Feature: perm:read
```

Two syntax forms are accepted:

```bash
# Feature: name:args        # colon form: Name="name", Args="args"
# Feature: name args        # space form: Name="name", Args="args"
```

For Lua scripts, use `--` instead of `#` as the comment prefix.

## Supported Features

The full list of supported features is:

```
env, path, background, database, thread_id, bgdir, jobs_list, wait, job_id, perm
```

### Requirement Features

These are checked when the tool is loaded. If a requirement is not met, the tool is silently skipped (not registered) or skipped with a warning for unknown features.

#### `env:VAR1,VAR2`

Declares that the named environment variables must be present at runtime. Values are looked up in:

1. The process environment (`OS.Getenv`)
2. A `.env` file next to the tool script
3. A `.env` file in the parent toolbox directory

If any required variable is missing, the tool is not loaded.

Example — a tool requiring an API key:

```bash
#!/bin/bash
# Description: Query the weather API.
# Feature: env:WEATHER_API_KEY
# Param: city - City name [string] [required]
curl "https://api.weather.example.com/v1?q=${city}&key=${WEATHER_API_KEY}"
```

#### `path:cmd1,cmd2`

Declates that the named commands must exist in the system `PATH` (checked via `exec.LookPath`). If any command is missing, the tool is not loaded.

Example — a tool requiring `rg` and `fd`:

```bash
#!/bin/bash
# Description: Search files using ripgrep and fd.
# Feature: path:rg,fd
# Param: pattern - Search pattern [string] [required]
rg "${pattern}"
```

#### `perm:read` or `perm:write`

Declares the tool's permission level. `read` is always allowed. `write` is rejected if the orchard session is in read-only mode (`orchardenv.IsReadOnly()`), causing the tool to be skipped.

Example — a write tool:

```bash
#!/bin/bash
# Description: Append a note to a file.
# Feature: perm:write
# Param: text - Text to append [string] [required]
echo "${text}" >> notes.txt
```

### Context-Injecting Features

These inject a value into the tool's argument map at execution time. They are **not** visible as parameters in the LLM-facing tool spec. Your script receives them as environment variables prefixed with `TOOLARG_` (e.g., `TOOLARG_DATABASE`, `TOOLARG_THREAD_ID`).

#### `database`

Injects the path to the chat/conversation database as the `database` argument.

Useful for introspection tools that need to read the conversation history.

#### `thread_id`

Injects the current conversation thread ID as the `thread_id` argument.

#### `bgdir`

Injects the main background jobs directory path as the `bgdir` argument.

#### `jobs_list`

Injects the list of current background jobs as the `jobs_list` argument.

### Execution-Control Features

#### `background`

Marks the tool to run in the background (non-blocking). Requires no arguments.

> NOTE: In the current build, the background job-runner is not fully implemented; tools with this feature will still wait for completion, but the feature is accepted and reserved for future use.

#### `wait`

Controls waiting behavior. If `Args` is `"false"`, the tool does not wait. Otherwise it waits.

> TODO: Prefer `background` over `wait`; `wait` may be removed in a future version.

### Auto-Injected Feature

#### `job_id`

A unique job ID is always injected for every tool invocation as the `job_id` argument, and also passed to the script as `TOOLARG_JOB_ID`.

Your tool script **must not** declare a parameter named `job_id`, as it is reserved.

## Unknown Features

Features not in the supported list cause the tool to be skipped at load time, unless the environment variable `ORCHARD_ALLOW_UNSUPPORTED_FEATURES=1` is set, in which case a warning is logged but the tool is still loaded.

## How Features Reach Your Script

At execution time, the orchard tool runner:

1. Parses the tool script header comments to extract `Feature:` declarations.
2. Validates requirement features (`env`, `path`, `perm`) — skips the tool if unmet.
3. Builds an argument map from the LLM's tool call plus injected feature values.
4. Converts each argument into an environment variable prefixed with `TOOLARG_` (e.g., `TOOLARG_PHRASE`, `TOOLARG_PATH`, `TOOLARG_DATABASE`, `TOOLARG_JOB_ID`).
5. Loads `.env` files from the tool's directory and parent toolbox directory into the script's environment.
6. Executes your script (bash, python, lua, or executable) with those environment variables and positional arguments.

So inside your bash script, you can read feature-injected values like:

```bash
echo "Database path: ${TOOLARG_DATABASE}"
echo "Thread ID: ${TOOLARG_THREAD_ID}"
echo "Job ID: ${TOOLARG_JOB_ID}"
```

## Complete Example

```bash
#!/bin/bash
# Description: Search logs using ripgrep, requires an API key and the rg binary.
# Feature: env:LOG_API_KEY
# Feature: path:rg
# Feature: perm:read
# Param: pattern - Search pattern [string] [required]
# Param: path - Log file or directory [string] [optional]
rg --line-number "${pattern}" "${path:-.}"
```

At runtime, `TOOLARG_LOG_API_KEY`, `TOOLARG_PATTERN`, `TOOLARG_PATH`, and `TOOLARG_JOB_ID` are all available as environment variables.

## Parameter Syntax Quick Reference

While not a feature itself, parameters work alongside features. Declared with `Param:`:

```bash
# Param: name - Description [type] [required|optional]
# Param: name - Description [hidden]
```

- Types: `string`, `integer`/`int`, `boolean`/`bool`, `number`/`float`/`double`/`decimal`, `array`/`list`
- `[required]` adds the parameter to the required list
- `[optional]` makes it optional (default if neither specified)
- `[hidden]` marks the parameter as synthetic (not exposed to the LLM, but still injected as `TOOLARG_*`)
- If no bracketed type is given, defaults to `string`

## Environment Variables

| Variable | Meaning |
|---|---|
| `ORCHARD_ALLOW_UNSUPPORTED_FEATURES=1` | Allow unknown features without skipping the tool |
| `ORCHARD_DEBUG_TOOLS=1` | Enable debug logging for tool processing |
| `DEBUG_TOOL_GEN=1` | Enable debug logging during tool script parsing |
| `TOOLARG_*` | Prefix for all tool arguments injected into the script's environment |
| `TOOLARG_JOB_ID` | Always set; the unique job ID for this invocation |
