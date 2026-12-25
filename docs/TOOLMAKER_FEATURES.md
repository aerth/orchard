# Orchard Toolbox Features Manual

For tool makers writing scripts in an Orchard toolbox (`$ORCHARD_TOOLS`). Features let a script declare runtime requirements or request injected values — Orchard validates and injects them automatically.

## How Features Work

A feature is a single comment line at the top of your tool script (use `--` instead of `#` for `.lua` files):

```bash
# Feature: <name>:<args>
```

Two syntaxes are accepted:

```bash
# Feature: env:FOO
# Feature: env FOO
```

The first word before `:` becomes the feature **Name**; the remainder becomes its **Args** (comma-separated lists for `env` and `path`).

At **scan/load time**, Orchard checks each feature (see `checkFeatureRequirements`):
- `path`: verifies each listed command exists in `$PATH`.
- `env`: verifies each listed variable is available — from the process environment, a neighboring `.env` (`toolboxes/web/.env`), or the main toolbox `.env`.
- Any other feature name is passed through (it's unknown until run time).

If a requirement fails, the tool is **skipped** — it simply won't be offered to the LLM.

At **run time** (see `processFeature`), most features inject extra arguments into the tool call, which are then passed to your script as positional arguments (in parameter order) and as environment variables prefixed with `TOOLARG_`.

## Supported Features

Full list from `SupportedFeatures()`: `env`, `path`, `background`, `database`, `thread_id`, `bgdir`, `jobs_list`, `wait`, `job_id`, `perm`.

### `env` — require environment variables

The tool is only offered when all listed variables are available (set in the shell, a toolbox `.env`, or the main `.env`):

```bash
#!/bin/bash
# Description: Search the web with a search API.
# Feature: env:SEARCH_API_KEY
curl -s "https://api.example.com?q=${1}" -H "Authorization: Bearer $SEARCH_API_KEY"
```

Multiple variables: `# Feature: env:FOO,BAR`

Note: env checking happens at load time, but `env` values are *not* injected as positional args (`env`, `path`, and `job_id` are "requirement" features handled elsewhere).

### `path` — require executables in `$PATH`

Comma-separated list; the tool is skipped unless **all** commands are found:

```bash
#!/bin/bash
# Description: Convert markdown to HTML.
# Feature: path:pandoc
pandoc -f markdown -t html <<EOF
${1}
EOF
```

```bash
# Feature: path:ffmpeg,curl
```

### `database` — inject the chat database path

Adds a `database` argument (JSON string) to the tool call:

```bash
# Feature: database
sqlite3 "$TOOLARG_DATABASE" "SELECT role, content FROM messages LIMIT ${1}"
```

### `thread_id` — inject the conversation thread ID

```bash
# Feature: thread_id
echo "thread: $TOOLARG_THREAD_ID"
```

### `bgdir` — inject the background-jobs directory

```bash
# Feature: bgdir
cp "${1}" "$TOOLARG_BGDIR"
```

### `jobs_list` — inject the list of background jobs

```bash
# Feature: jobs_list
echo "$TOOLARG_JOBS_LIST"   # JSON list of running jobs
```

### `background` / `wait` — run as a background job

Both take **no arguments** (the feature errors if given any). With `background`, the tool run is wrapped so the LLM isn't blocked. Prefer `background`; `wait` is legacy (it disables blocking-wait behavior, `wait:false` form).

```bash
#!/bin/bash
# Description: Train a model (long running).
# Feature: background
train.sh "${1}"   # runs as a background job
```

### `job_id`

A requirement-style feature handled at run time (Orchard always provides a job ID regardless). Declaring it doesn't inject a positional arg the way ordinary features do.

### `perm`

Listed as supported (passes load-time checks); currently a placeholder — unknown features are ignored at run time with a warning unless `ORCHARD_ALLOW_UNSUPPORTED_FEATURES=1`.

## Rules and Gotchas

- Don't name a `Param:` the same as a feature name (e.g. don't declare a `bgdir` param) — Orchard injects those args itself and errors on collision.
- `path`, `env`, and `job_id` features do **not** become positional args; other features do — declare a matching optional `Param:` in the same order if you want to read it as `"$1"`, etc.
- Unknown features are ignored with a log warning (set `ORCHARD_DEBUG_TOOLS=1` to make them hard errors while developing).
- `ORCHARD_ALLOW_UNSUPPORTED_FEATURES=1` skips the unknown-feature rejection at load time.
- Feature args arrive in the script as `TOOLARG_<UPPERCASE_NAME>` env vars and positional args; booleans/strings arrive as plain values (`true`/`false`).
- A JSON spec file (`tool.spec.json`) can also declare features: `"features": [{"Name": "env", "Args": "FOO,BAR"}]`.

## Full Example

```bash
#!/bin/bash
# Description: Check a URL, running in background if it is slow.
# Feature: env:MY_API_TOKEN
# Feature: path:curl
# Feature: background
# Param: url - The URL to fetch [string] [required]
curl -s -H "Authorization: Bearer $MY_API_TOKEN" "$1"
```

At load time, Orchard skips this tool unless `MY_API_TOKEN` exists (shell or `.env`) and `curl` is in `$PATH`. At run time, `background` runs the script as a background job.
