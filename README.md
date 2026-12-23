# [orchard ai](https://github.com/aerth/orchard)

>[!NOTE]
>*For the command-line tool readme, see [./cmd/orchard-io](./cmd/orchard-io) and [./docs/](./docs/).

## **tiny ai agent library** (tool orchestration, agentic harness)

Made for local LLM, such as **llama.cpp** or **ollama**, but should work for any `/v1/chat/completions` endpoint (too many to list here).

No telemetry, No advertisements, No phone-home, No auto-updates. Use the API endpoint you want, Bring your own [tools](https://github.com/aerth/orchard-tools).

Uses the lightweight [mllm](https://github.com/aerth/mostly/blob/master/mllm/) package for LLM client, and GORM for optional persistence.

This project is new, and implementation details will change. Feedback is welcome, create a [new issue on GitHub](https://github.com/aerth/orchard/issues/new) if you find something that is missing or needs improvement.

## Programs that use Orchard

- [orchard-io](./cmd/orchard-io/): simple but useful demo. read stdin, print to stdout (persistence,dynamic tools)
- [orchard-lite](./cmd/orchard-lite/): minimal example. read command line, print to stdout (dynamic tools, no persistence)
- [orchard-tui](https://github.com/aerth/orchard-tui): full-featured TUI agent interface using bubbletea UI library

- [orchard_test.go](./orchard_test.go): example library usage.

## Library

Use the `err := cfg.Run(ctx, convo)` which begins loop, calling tools until finished.

Typically, after the loop finishes, a new user message might be added to the `convo`, and then `Run` is called again.

Minimal Example (bash tool only), LLM_HOST and LLM_MODEL are required environmental variables, streams to stdout:

```go
	err := orchard.New().Run(ctx, mllm.ChatMessages{{Role: "user", Content: prompt}})
```

By default, streams to `stdout`, logs to default `slog` logger. This can be customized for each application.

Adding native tools is easy:

```go
	cfg := orchard.New() // uses LLM_MODEL, LLM_HOST, etc
	cfg.Toolbox = []mllm.Tools{foo, bar} // exactly two tools will be available
	err := cfg.Run(ctx, mllm.ChatMessages{ // run until a) no-tool-calls or b) limit-rounds was reached
	  {Role: "user", Content: "explain this repo"},
	})
```

## Runtime Configuration

Environmental variables configure LLM endpoint/model at runtime (see [mllm](https://github.com/aerth/mostly/blob/master/mllm/) package).

See [ENVIRON.md](./docs/ENVIRON.md) for a complete list of these that are used in the library.

Use `mllm.Flags()` and `orchard.Flags()` to add more runtime configuration via command-line flags.

### orchard.yml

Adds env, flags, or tool hooks per-project. See example [orchard.yml](./orchard.yml).

## Tools

Tools are easy to implement, in either Go, Bash, or Python.

Orchard uses "dynamic toolboxes". See [orchard-tools](https://github.com/aerth/orchard-tools) for the starter pack toolbox repo.

The examples use a simple [bash tool](https://github.com/aerth/orchard/blob/master/pkg/builtintools/bash.go) (`run_bash`) that is convenient but limited. Your program may omit/replace the default tool entirely.

### Dynamic Tools

Dynamic toolboxes are **collections of scripts** and are scanned at runtime, using the list of paths in `ORCHARD_TOOLS` env (separated by `:` similar to how `$PATH` works).

For tools that use API keys or other secrets, the dynamic toolbox directory may contain `.env` files that will be used for tools in that particular toolbox.

For now, Dynamic toolboxes are read from the filesystem, normally once when the program starts. In the future, we will also be able to load read-only tools from a zip file or embedded into custom builds.

The tool spec is created by [parsing the comments](./pkg/toolboxes/toolboxes.go) at the top of the script (`# Description:`, `# Param:`, `# Feature:`).

For now, in the example programs, the toolbox subdirectories ("basic","web") are for organization only and all toolboxes are combined into one bucket for LLM. 

### ORCHARD_TOOLS directory structure

```bash
# example file tree
${ORCHARD_TOOLS}/toolboxes/files/grep.bash
${ORCHARD_TOOLS}/toolboxes/web/web_search.bash
```

### Tool Env Vars

Some tools will inevitably require secrets of some kind (for example, `SEARCH_API_KEY`).
For now, env files in a toolbox (`web/.env`) is only used for scripts in that toolbox (`web/`),
If no .env file exists in the inner toolbox, the main toolbox .env is used (`${ORCHARD_TOOLS}/.env`)

```bash
# optional env files
# used for 'web' toolbox
${ORCHARD_TOOLS}/toolboxes/web/.env
# used for any toolbox without their own .env file
${ORCHARD_TOOLS}/.env
```

### Example Tool Script

This may be named `grep.bash` and will be seen by the LLM as a tool function named `grep` with 3 parameters (1 required). The command's stderr and stdout streams are combined and added to the conversation as a "tool" message.

For other examples, see the [orchard-tools](https://github.com/aerth/orchard-tools) repo, or the [test toolbox](./testdata/testtools) directory.

```bash
#!/bin/bash
# Description: Use grep (ripgrep) to find line-numbers and filenames for keywords..
# Param: phrase - The text to search for [string] [required]
# Param: path - Path to the file (if omitted, all subdirectories) [string] [optional]
# Param: case_insensitive - Show case-insensitive matches [boolean] [optional]
flags=(--line-number --word-regexp)
if [[ "$3" == "true" ]]; then # boolean is "true" or "false", optional may be empty string.
	flags+=("--ignore-case")
fi
rg "${flags[@]}" "${1}" "${2:-.}" # arg 2 (path) is optional and may be empty string.
```

If the script spec is formatted correctly, the tool will be available to use.
LLM tool call might be something like `{"name": "grep", "arguments": {"phrase": "foo", "case_insensitive": true}}`
The tool calling is fully abstracted, isolating the llm from the execution logic and tool implementation.

## Hooks

Using Hook functions in `Config`, the application can customize the loop, providing real-time streaming to UI or confirmation of tool calls.

For further customization, main components such as the `Generator` and `ToolRunner` can be replaced by modifying the `Custom` container.

### Config hooks (purely optional)

- `PreTextHook`: Runs before generating the message (useful for UI to push a new empty message to the view for streaming into).
- `PreToolHook`: Can modify or deny tool arguments before execution.
- `PostToolHook`: Can modify or deny tool outputs.
- `NonTextHook`: A UI-specific hook for tool output messages to pop into the view.
- `FinishHook`: Runs after the entire loop is finished (either: hit rounds limit or final message contained no tool calls).
- `PreTextHookEditP1`: Able to shrink/modify/replace the entire conversation before generation (see compression.V1)
- `PreTextHookEditP2`: Runs just before generation, after truncating (if truncating enabled)

### Custom (**advanced**, to overload main loop components)

*(Warning: these signatures in `Custom` may change in the future)*

-  **GeneratorFunc**: `func(ctx context.Context, cfg Config, convo mllm.ChatMessages) (mllm.ChatMessages, mllm.ChatMessage, error)`
    - Generates a `[mllm.ChatMessage]` from the conversation.
-  **ToolRunnerFunc**: `func(ctx context.Context, cfg Config, caller mllm.ChatMessage, index int) (mllm.ChatMessages, error)`
    - Runs a `[mllm.Tool.Exec]` function, returning a message. Errors end the loop.

## Work In Progress

Contributions are welcome, preferably small patches that are easily auditable.

This package, like [mllm](https://github.com/aerth/mostly), will remain lightweight and versatile.

## More Info

[github](https://github.com/aerth/orchard) 
[pkg.go.dev](https://pkg.go.dev/github.com/aerth/orchard)

>[!NOTE]
>Generated documentation is available in the [./docs](./docs) directory.
