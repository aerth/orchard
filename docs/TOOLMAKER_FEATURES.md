# Orchard Toolbox Features — Manual for Script Writers

Orchard toolbox scripts can declare **Features** — special parameters that are automatically injected by the Orchard runtime when your tool is called. Features let your script access contextual information (database path, thread ID, job IDs, etc.) and control execution behavior (synchronous vs. background).

Features are declared in the comment header at the top of your tool script:

```bash
#!/bin/bash
# Description: My tool description
# Param: name - The name to greet [string] [required]
# Feature: wait
# Feature: job_id
```

## Declaring Features

Use `# Feature:` lines in your script's header comment block:

```bash
# Feature: wait
# Feature: database
# Feature: thread_id
# Feature: job_id
# Feature: jobs_list
```

A feature can also take arguments after its name:

```bash
# Feature: foo:bar baz
```

This parses into `Name="foo"` and `Args="bar baz"`.

## Built-in Features

The following feature names are recognized and automatically processed by Orchard:

| Feature | What it injects | Notes |
|---------|----------------|-------|
| `database` | `argsmap["database"]` = path to the Orchard database file | Useful for tools that need to read/write persisted state |
| `thread_id` | `argsmap["thread_id"]` = the current conversation thread ID | Identifies the ongoing chat/session |
| `job_id` | `argsmap["job_id"]` = a newly generated UUID | Registers a background job; pairs with `wait: false` |
| `jobs_list` | `argsmap["jobs_list"]` = list of all registered background jobs | Query running/queued jobs |
| `wait` | No injection; controls sync vs. background execution | See Execution Mode below |

### Example: database feature

```bash
#!/bin/bash
# Description: Read from the orchard database
# Param: query - SQL query to run [string] [required]
# Feature: database
echo "Database path: ${ARG_DATABASE}"
sqlite3 "${ARG_DATABASE}" "${ARG_QUERY}"
```

### Example: job_id + wait (background job)

```bash
#!/bin/bash
# Description: Start a long-running task
# Param: prompt - Prompt for the sub-agent [string] [required]
# Param: wait - Wait for task to finish [boolean] [required]
# Param: job_id - job id uuid given by manager [string] [required]
# Feature: wait
# Feature: job_id
echo "Job started: ${ARG_JOB_ID}"
# ... do work ...
```

## Execution Mode: `wait` Feature

The `wait` feature controls whether the tool runs synchronously or in the background:

- **`# Feature: wait`** (no args) — checks `argsmap["wait"]` for `"true"` or `"false"`.
- **`# Feature: wait: true`** — always runs synchronously (waits for completion).
- **`# Feature: wait: false`** — always runs in the background (returns immediately).
- If `job_id` feature is present and `wait` is not explicitly `true`, the tool runs in the **background**.

When running in the background, Orchard wraps the execution function so the tool call returns immediately while work continues.

## How Features Are Passed to Your Script

All feature parameters are passed to your script as environment variables with the prefix `ARG_` followed by the UPPERCASE parameter name:

- `ARG_DATABASE`
- `ARG_THREAD_ID`
- `ARG_JOB_ID`
- `ARG_JOBS_LIST`
- `ARG_WAIT`

They are also available as positional arguments in the order they appear in your `# Param:` declarations.

## Hiding Features from the LLM Tool Spec

Features other than `wait` are automatically **removed** from the JSON tool specification sent to the LLM. This means:

- The LLM does **not** see `database`, `thread_id`, `job_id`, or `jobs_list` as parameters it needs to supply.
- Orchard injects these values automatically at runtime.
- Only `wait` remains visible to the LLM (so the LLM can choose synchronous vs. background execution).

## Complete Example Script

```bash
#!/bin/bash
# Description: Search the web and save results to a background job
# Param: query - Search query [string] [required]
# Param: wait - Wait for search to finish [boolean] [optional]
# Param: job_id - job id uuid given by manager [string] [optional]
# Feature: wait
# Feature: job_id
# Feature: database

echo "Starting search for: ${ARG_QUERY}"
echo "Job ID: ${ARG_JOB_ID}"
echo "Database: ${ARG_DATABASE}"

if [[ "${ARG_WAIT}" == "true" ]]; then
    echo "Running synchronously..."
    # perform search here
else
    echo "Running in background, job registered: ${ARG_JOB_ID}"
fi
```

## Feature Requirements

The `wait` feature expects a `job_id` parameter to be present when used for background jobs. This is declared via `featureRequirements` in the runtime, though enforcement is currently a TODO.

## Script File Support

Features work with all supported script extensions:
- `.bash`
- `.py`
- `.lua`
- `.js` (planned)

Feature declaration syntax is the same across all languages — use the appropriate comment prefix (`#` for bash/python, `--` for lua).

## Summary

1. Add `# Feature: name` lines to your script header.
2. Use `ARG_NAME` environment variables to access injected values in your script.
3. Use `# Feature: wait` (with `wait` param) to control sync vs. background execution.
4. Non-`wait` features are hidden from the LLM and injected automatically by Orchard.


*This document was generated by running `make genhelp`*
