# Orchard.yml Configuration Manual

The `orchardyml` package provides the core functionality for parsing and applying configurations from an `orchard.yml` file within a project directory.

## Overview
`orchard.yml` is used to define environment variables, command-line arguments, and tool hooks that are automatically applied by `orchard-io` when it is executed within a project.

## Configuration Schema
The file should contain the following sections:

### ToolHooks
A map of hook commands triggered by specific tools or actions.
- **Keys**: Tool names (e.g., a specific executable name or `*` for all).
- **Values**: The commands to execute.
- **Special Keys**:
    - `all`: If present, the hooks for `all` will be applied to all tools (represented by `*`).
    - `*`: Applies a hook to all tools.
    - Note: You cannot use both `all` and `*` explicitly; if `all` is present, it automatically populates `*`.

### Env
A map of environment variables to set for the current session.
- **Keys**: Environment variable names.
- **Values**: The values to assign to those variables.

### Args
A map of command-line arguments to append to the execution command.
- **Keys**: Tool names or the name of the executable.
- **Values**: A list of arguments to append.
- **Special Keys**:
    - `all`: Appends arguments to every command.
    - **Executable Name**: If an entry exists for the name of the currently running executable, those arguments will be appended to it.

## How it Works
When `orchard-io` is run:
1. It looks for an `orchard.yml` in the current directory.
2. If `NO_CONFIG` is set in the environment, the configuration is ignored.
3. If `ORCHARD_CONFIG` is set to `none`, the configuration is ignored.
4. If found, the package:
    - Copies `ToolHooks` to the internal `orchard.Custom.PostToolHookCommands` table.
    - Appends `Args` for `all` and the current executable to `os.Args`.
    - Sets the environment variables defined in `Env`.

## Examples

```yaml
# Example configuration
env:
  DATABASE_URL: "postgres://localhost:5432/mydb"
  API_KEY: "secret_key_123"

args:
  all: ["--verbose"]
  go: ["-X", "main.Version=1.0.0"]

tool_hooks:
  all: "echo 'Starting process...'"
  deploy: "echo 'Deploying...'"
```
