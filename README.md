# [orchard ai](https://github.com/aerth/orchard)

## **tiny ai agent library** (tool orchestration, agentic harness)

Made for local LLM, such as **ollama** or **llama.cpp**, but works for any `/v1/chat/completions` endpoint.

No telemetry. No advertisements. No phone-home. No auto-updates.

Use the endpoint you want. Bring your own [tools](https://github.com/aerth/orchard-tools).

The short version: a regular script is all it takes to give an AI agent a new ability. Write a few header comments, and orchard turns it into a tool the agent can call — no Go, no rebuild.

>[!NOTE]
>*For the command-line tool readme, see [./cmd/orchard-io](./cmd/orchard-io) and [./docs/](./docs/). The [orchard-io](./cmd/orchard-io/) command lives in this same repo — it is just a small program built on this library.

Built on the lightweight [mllm](https://github.com/aerth/mostly/blob/master/mllm/) package, with GORM (SQL) for optional conversation persistence (set `ORCHARD_DB`). One call runs the whole agent loop:

```go
cfg := orchard.New() // reads LLM_HOST, LLM_MODEL, LLM_API_KEY
cfg.Toolbox = []mllm.Tools{foo, bar}
err := cfg.Run(ctx, mllm.ChatMessages{{Role: "user", Content: "explain this repo"}})
```

This project is new, and implementation details will change. Feedback is welcome — create a [new issue on GitHub](https://github.com/aerth/orchard/issues/new) if you find a bug or have a feature request.

## Features

- **Tools are just scripts.** Write a bash, python, or lua script with a few header comments, drop it in a folder, and your agent can use it — no Go programming, no rebuilding. Secrets stay in a small `.env` file next to the tools that need them. See the [tool script manual](./docs/TOOLMAKER.md) and the [orchard-tools](https://github.com/aerth/orchard-tools) starter pack.
- **Long tasks run in the background.** Slow tools can run as background jobs, and you can cancel them from another program — even a ctrl-c in a TUI kills a running job.
- **Fast on repeat runs.** The conversation is sent whole by default (history trimming is off), and the system prompt is kept byte-stable — date only, no clock — so servers like ollama and llama.cpp can use prompt caching. Turns after the first are much faster.
- **It doesn't forget what matters.** If you do enable history limits, key messages (like the agent's mission) are always kept.
- **It summarizes its own history.** When a conversation gets too long, the model compresses it itself, and can call a `keep_message` tool to save details it doesn't want to lose.
- **You stay in control.** Hooks let your program approve, block, or rewrite every tool call before it happens, and stream output into a UI.
- **Per-project settings.** An [orchard.yml](./orchard.yml) file in a project can set environment, flags, and automatic actions (e.g. run `make lint` after edits, or send a desktop notification on every tool call).
- **Env profiles.** `orchard-io -e work` loads a saved profile (`~/.config/orchard/env.work`) — one flag switches models, servers, or secrets per situation.

## Bring Your Own Tools

Example `grep.bash` — the LLM sees a `grep` tool with typed parameters:

```bash
#!/bin/bash
# Description: Use grep (ripgrep) to find line-numbers and filenames for keywords.
# Param: phrase - The text to search for [string] [required]
# Param: path - Path to the file (if omitted, all subdirectories) [string] [optional]
flags=(--line-number --word-regexp)
rg "${flags[@]}" "${1}" "${2:-.}"
```

Tool calls are fully abstracted — the LLM emits `{"name": "grep", "arguments": {...}}` and orchard handles execution, env loading, and feeding results back into the conversation.

## Programs

- [orchard-io](./cmd/orchard-io/): stdin => stdout agent (persistence, dynamic tools; `--with-bash` opts into the built-in run_bash tool)
- [orchard-tui](https://github.com/aerth/orchard-tui): full-featured bubbletea TUI
- [cmd/liborchard](./cmd/liborchard/): cgo bindings to embed orchard in C apps

## More

- [pkg.go.dev](https://pkg.go.dev/github.com/aerth/orchard) — API reference
- [ENVIRON.md](./docs/ENVIRON.md) — environment variables
- [TOOLMAKER.md](./docs/TOOLMAKER.md) — writing tools
- [ORCHARD_YML.md](./docs/ORCHARD_YML.md) — project config

Contributions welcome — preferably small, easily auditable patches.
