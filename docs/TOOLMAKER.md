# Orchard Tool Script Manual

This manual is for "tool makers" who want to create dynamic tools for Orchard using Bash, Python, or Lua scripts. Orchard automatically parses your scripts to define how the LLM perceives and interacts with them.

## Overview
Orchard scans directories defined in the `ORCHARD_TOOLS` environment variable. It looks for script files and parses their metadata to build a `ToolSpec`.

## Metadata Parsing
Orchard supports two ways to define your tool's metadata:

### 1. Comment-based (Inline)
You can define the tool's description and parameters using comments at the top of your script.

**Bash/Python:** Use `#`
**Lua:** Use `--`

**Format:**
- `# Description: [A brief description of what the tool does, visible to the LLM]`
- `# Param: [name] - [description] [[type]] [[optional|required]]`
- `# Feature: [feature_name] [arguments]`

### 2. JSON Specification (Separate File)
Alternatively, you can create a `.spec.json` file with the same name as your script (e.g., `my_tool.py` and `my_tool.spec.json`). Orchard will prefer the JSON file's contents.

## Supported Types & Requirements
- **Types:** `string`, `integer`, `boolean`
- **Requirements:** If you don't specify `[optional]`, the parameter is treated as `[required]`.

## Features
Features are additional metadata used for internal Orchard logic (e.g., "wait" behavior). 
- **Wait Behavior:** If you define a `wait` feature, the LLM's interaction with `wait:true` will cause Orchard to wait for the tool to finish before continuing.

## Environment Variables
- **Secrets:** If a toolbox directory contains a `.env` file, those variables are loaded into the script's environment.
- **Tool Selection:** Use `DISABLE_TOOL_NAMES` (comma-separated) to exclude specific tools from the LLM's view.

## Examples

### Bash Example
This script provides a `grep` tool.

```bash
#!/bin/bash
# Description: Use grep (ripgrep) to find line-numbers and filenames for keywords.
# Param: phrase - The text to search for [string] [required]
# Param: path - Path to the file (if omitted, all subdirectories) [string] [optional]
# Param: case_insensitive - Add -i flag if we aren't sure about spelling. [boolean] [optional]

flags=(--line-number --word-regexp)
if [[ "$3" == "true" ]]; then
    flags+=("--ignore-case")
fi
rg "${flags[@]}" "${1}" "${2:-.}"
```

### Python Example
```python
# Description: A simple python tool to calculate the area of a rectangle.
# Param: width - The width of the rectangle [integer] [required]
# Param: height - The height of the rectangle [integer] [required]

import sys

def main():
    width = int(sys.argv[1])
    height = int(sys.argv[2])
    print(f"Area: {width * height}")

if __name__ == "__main__":
    main()
```

### Lua Example
```lua
-- Description: A simple lua tool to greet a user.
-- Param: name - The name of the person to greet [string] [required]

local name = args[1]
print("Hello, " .. name .. "!")
```
