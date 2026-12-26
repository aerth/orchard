# Orchard Tool Features Manual

*For tool makers — script writers who give the AI agent new abilities.*

Tools are just scripts with header comments. orchard parses them, checks the **Features** you declare, and exposes the tool to the agent. No Go, no rebuild.

## Quick Start

A tool is a script (`.bash`, `.py`, `.lua`, `.js`) inside a **toolbox** directory (each subdirectory becomes a toolbox). Header comments define the description, parameters, and features:

```bash
#!/bin/bash
# Description: Search the web with DuckDuckGo.
# Param: query - The search text [string] [required]
# Feature: env:DDG_API_KEY
# Feature: path:curl
curl -s "https://duckduckgo.com/?q=${TOOLARG_QUERY}"
```

- `# Description:` — what the LLM sees about the tool.
- `# Param: name - description [type] [required|optional]` — typed parameters. Types: `string`, `integer`, `number`, `boolean`, `array`. In Lua scripts, use `--` instead of `#`.
- `# Feature: name:args` — declares a feature the tool needs or receives.

A JSON spec (`name.bash.spec.json`) is also accepted, with a `features` field.

## How Features Work

1. **Parse time:** orchard checks each feature (`checkFeatureRequirements`). If a requirement fails (missing env var, missing binary), the tool is **skipped** — the agent simply doesn't see it.
2. **Run time:** when the agent calls the tool (`processFeature`), orchard injects feature data — as extra arguments or environment variables — before running your script.

Feature names are case-insensitive. Parameters named `path`, `env`, `job_id`, or `perm` are reserved and never set as plain tool arguments.

## The Features

| Feature | Syntax | What your script gets |
|---|---|---|
| `env` | `Feature: env:FOO,BAR` | Requires env vars `FOO` and `BAR` to be set (else tool is skipped). Vars come from the process env, the tool's box `.env`, or the toolbox-root `.env`. |
| `path` | `Feature: path:curl,jq` | Requires each listed command to be in `$PATH` (else tool is skipped). |
| `perm` | `Feature: perm:write` | Marks the tool's permission level. A `write` tool is skipped when the orchard session is read-only. |
| `database` | `Feature: database` | Injects a `database` argument: JSON string with the conversation DB path. |
| `thread_id` | `Feature: thread_id` | Injects a `thread_id` argument: JSON string with the current conversation thread ID. |
| `bgdir` | `Feature: bgdir` | Injects a `bgdir` argument: JSON string with the background-jobs directory. |
| `jobs_list` | `Feature: jobs_list` | Injects a `jobs_list` argument: JSON array of running background jobs. |
| `background` | `Feature: background` | Runs the tool as a background job (no arguments allowed). |
| `wait` | `Feature: wait:false` | Disables waiting for completion. `wait:false` makes the tool fire-and-forget; bare `wait` (no args) is a deprecated alias for `background`. |
| `job_id` | `Feature: job_id` | Marks job tracking — every tool actually receives `TOOLARG_JOB_ID` regardless. |

Notes:

- **`env`** is checked at parse time against process env plus `.env` files, but the values are re-checked at runtime too. Comma-separate multiple vars: `# Feature: env:OPENAI_API_KEY,GITHUB_TOKEN`.
- **`path`** takes a comma-separated list; every binary must exist or the tool is dropped.
- **`perm`** must be exactly `read` or `write`; anything else (or a missing value) is an error.

## Secrets with .env Files

Put secrets in a `.env` next to your tools — either beside the script's toolbox (`toolboxes/web/.env`) or at the toolbox root (`toolboxes/.env`):

```bash
# toolboxes/web/.env
DDG_API_KEY=sk-...
```

Then require them in your script:

```bash
#!/bin/bash
# Description: Summarize a URL.
# Param: url - The URL to summarize [string] [required]
# Feature: env:DDG_API_KEY
curl -s -H "Authorization: Bearer $DDG_API_KEY" "$TOOLARG_URL"
```

## Reading Tool Arguments

Parameters arrive **both** ways:

1. **Environment variables** prefixed with `TOOLARG_` (uppercased parameter name): `query` → `$TOOLARG_QUERY`.
2. **Positional arguments**, in the order declared — optional-but-unset params still occupy a position (as empty strings).

Prefer `TOOLARG_*` env vars; they're unambiguous. Note: a bare `path` feature name would collide with `PATH`, so orchard uses the `TOOLARG_` prefix for feature-injected values like `TOOLARG_JOB_ID`.

```bash
#!/bin/bash
# Description: Greet someone.
# Param: name - Who to greet [string] [required]
echo "Hello, ${TOOLARG_NAME}! (job ${TOOLARG_JOB_ID})"
```

## Feature Examples

### Requiring a binary and env vars

```bash
#!/bin/bash
# Description: Convert audio to text with whisper.
# Param: file - Path to the audio file [string] [required]
# Feature: path:whisper
# Feature: env:WHISPER_MODEL
whisper --model "$WHISPER_MODEL" "$TOOLARG_FILE"
```

### Background job (long task, no waiting)

```bash
#!/bin/bash
# Description: Start a long video transcode in the background.
# Param: input - Input video path [string] [required]
# Feature: background
# Feature: jobs_list
ffmpeg -i "$TOOLARG_INPUT" -t 60 out.mp4 &
echo "Started. Current jobs: ${TOOLARG_JOBS_LIST}"
```

### Introspecting the conversation

```python
# Description: Report the current conversation thread and database path.
# Feature: thread_id
# Feature: database
print(f"thread={TOOLARG_THREAD_ID} db={TOOLARG_DATABASE}")
```

## Escape Hatches (environment variables)

```bash
# Allow tools to declare features orchard doesn't know yet
# (otherwise unknown features cause the tool to be skipped)
export ORCHARD_ALLOW_UNSUPPORTED_FEATURES=1

# Turn unknown features into hard errors during tool runs
export ORCHARD_DEBUG_TOOLS=1

# See tool scanning/parsing happen
export DEBUG_TOOL_GEN=1
```

## Rules of Thumb

- Declare `env` and `path` features so tools only appear when they can actually run — agents never see a broken tool.
- Don't name any of your `Param:` entries `path`, `env`, `job_id`, or `perm`; those names are reserved for feature machinery.
- Use `background` + `jobs_list` together for fire-and-forget tools that report the job queue.
- Keep secrets in a toolbox-level `.env`, never hardcoded in scripts.