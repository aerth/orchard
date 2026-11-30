# orchard-io

agentic command line shell (stdin => stdout)

## Complex example

Start a multi-turn agentic run, piping the reasoning, fd 3 here, to a grey-colored output,
redirecting stderr structured logs to jq -c, and teeing the final result for later.

Without `--think-fd` flag, reasoning goes to stdout before content.

Without `--tool-fd` flag, tool calls are sent to stderr (json object)

```bash
wow=$(orchard-io -v --think medium --think-newline --think-fd 3 3> >(sed 's/.*/\x1b[90m&\x1b[0m/' 1>&2) 2> >(jq -c 1>&2) <<<"hi" | tee -a /dev/tty)
# logs begin..
# reasoning is shown..
# thinking stops and content is printed to /dev/tty
echo ${wow}
```

## **Warnings**

The example program is very basic.

- Runs shell commands, sends system information to the LLM provider you choose.
- Executes code provided by LLM with no confirmations.
- Uses ORCHARD_TOOLS, ORCHARD_DB, LLM_MODEL, LLM_HOST, LLM_API_KEY environmental variables
- Reads ~/.config/orchard/env file
- Always has bash tool. Use `--no-bash` to restrict only to the toolbox tools.

## example usage

Each of these different ways should essentially _do_ the same thing. The agent should read the file and (only) a summary printed to stdout.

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

Advanced use case: provide tool specs from toolbox, without running them

```bash
orchard-io --no-run --tool-fd 3 3> >(jq -C) <<<"read README.md and summarize"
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
