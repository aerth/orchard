# [orchard-io](https://github.com/aerth/orchard/tree/master/cmd/orchard-io)

agentic command line shell (stdin => stdout)

- `LLM_MODEL`, `LLM_HOST`, `LLM_API_KEY` environmental variables
- Uses optional ORCHARD_TOOLS, ORCHARD_DB, LLM_THINK
- Reads `~/.config/orchard/env` by default, or `orchard-io -e work` for `env.work` profiles
- Command-line flags to customize behavior and printing options

See also: [orchard-tui](https://github.com/aerth/orchard-tui).

## Handy flags

- `-e work`: load `~/.config/orchard/env.work` (or `-e /path/to/file`) — per-context profiles
- `--with-bash`: enable the built-in `run_bash` tool (toolbox tools are used by default)
- `--cancel-job <uuid>` / `--print-jobs` / `--wait-for-job <uuid|all>`: control background jobs from any process
- `--print-tools`, `--print-model`, `--verify-tools`, `--check-config`: inspect config/tools and exit
- `--dumb`: no tools, no loop; `--generate`: plain completion, no think
- `--no-run` + `--fd-tool <fd>`: get raw tool-call JSON without executing anything
- `-tool foo,bar` / `--no-bash`: whitelist tools

## Quick Start

Clone the repository, run `make` to build the `orchard-io` command, then install to somewhere in `$PATH`.

Then, either on the command-line or in `~/.config/orchard/env`, set the required environment variables.

```bash
export LLM_HOST=http://localhost:9931
export LLM_MODEL=some-model
export LLM_API_KEY=some-key
export ORCHARD_TOOLS=~/src/otools
export ORCHARD_DB=~/.local/state/orchard/orchard.db
```

```bash
orchard-io <<<"what can i build with this library?"
```

>[!note]
>Without `--with-bash`, only `$ORCHARD_TOOLS` tools are available. With `--with-bash`, the agent also gets the default `run_bash` tool, likely running `ls` and `cat` to read files.

After reading a few files, the agent will have enough information to generate a response to stdout.

## How it works

The `orchard-io` command reads stdin (a single message) and starts an [**orchard run**](https://github.com/aerth/orchard). The LLM then decides to call tools, or output text. The run ends when assistant message has no tool calls, or when the `--limit-rounds` is reached.

As far as tools, `$ORCHARD_TOOLS` provides [dynamic toolboxes](https://github.com/aerth/orchard-tools) that you create with scripts (bash, python, lua). Add `--with-bash` (or `ORCHARD_WITH_BASH=1`) to also enable the built-in `run_bash` tool.

Extensive command line flags are provided to customize the behavior and printing options.

```
stdin => user message => llm message w/ tool call => tool => llm w/ tool call => tool => llm => stdout
```

>[!note]
>To use `$ORCHARD_DB` sqlite database file for persistence, **add the `-db` boolean switch**.

## **Warnings**

This example program is very basic, and also powerful.

- Runs shell commands, sends system information to the LLM provider you choose.
- Executes code provided by LLM with no confirmations.
- Has the bash tool behind `--with-bash` (or `ORCHARD_WITH_BASH=1`); by default only `$ORCHARD_TOOLS` tools are available.

## Complex example

Start a multi-turn agentic run, piping the reasoning, fd 3 here, to a grey-colored output,
redirecting stderr structured logs to jq -c, and teeing the final result for later.

Without `--fd-think` flag, reasoning goes to stdout before content.

Without `--fd-tool` flag, tool calls are sent to stderr (json object)

```bash
wow=$(orchard-io -v --think medium --think-newline --fd-think 3 3> >(sed 's/.*/\x1b[90m&\x1b[0m/' 1>&2) 2> >(jq -c 1>&2) <<<"hi" | tee -a /dev/tty)
# logs begin..
# reasoning is shown..
# thinking stops and content is printed to /dev/tty
echo ${wow}
```

## example usage

Each of these 4 different snippets should essentially _do_ the same thing.
The agent should read the file and (only) a summary printed to stdout.

```bash
# redirect stderr logs to jq (or your preferred JSON log prettifier)
# stream output to stdout
bin/orchard-io --system "You are a file summarizer. Plaintext, No Markdown." <<<"./README.md" 2> >(jq -c)

# hide stderr logs
# stream output to stdout
bin/orchard-io <<<"summarize ./README.md in plain text no markdown" 2>/dev/null

# capture and use output, print toolcalls to stderr
summary=$(bin/orchard-io <<<"summarize ./README.md in one sentence")
echo $summary

# use -qqq for super-quiet
bin/orchard-io -qqq <<<"summarize ./README.md in plain text no markdown"
```

### Pipe output

```bash
# html output
orchard-io -qqq <<<"show me fenced code blocks. sql,bash,c,go,js" | md2html >/tmp/example.html
```

### Capture output

```bash
# stream raw, capture and then render:
output="$(orchard-io -qqq <<<"show me fenced code blocks. sql,bash,c,go,js" | tee -a /dev/tty)"
#do something with output, such as render it to terminal
echo "$output" | glow
# glow reads until close, then outputs colored text for terminal
```

### Advanced use case: provide tool specs from toolbox, without running them

```bash
orchard-io --no-run --fd-tool 3 3> >(jq -C) <<<"read README.md and summarize"
```

Since --no-run is used, the last message is the tool call, which was sent to fd 3.

Output looks something like this:

_The user wants me to read the `README.md` file and summarize it.
I need to check if `README.md` exists in the current directory and then read it._

```json
{
  "mllm_tool_call": {
	"id": "call_xleixoo9",
	"index": 0,
	"type": "function",
	"function": {
	  "name": "find_file",
	  "arguments": "{\"name\":\"README.md\"}"
	}
  }
}
```

### Advanced use case: capture output, tool call, structured logs, and color thinking to 4 different streams

Everything is visible, separated, and $wow contains the final message.Content

```bash
wow="$(orchard-io -v --think medium --think-newline --no-run \
  --fd-tool 4 --fd-think 3 \
  4> >(jq -C 1>&2) 3> >(sed 's/.*/\x1b[90m&\x1b[0m/' 1>&2) \
  2> >(jq -c 1>&2) <<<"hi, read testdata/testrand.txt" | tee -a /dev/tty)"
```
