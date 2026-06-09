# CLI: bootstrap

## Purpose

Copies the step-runner binary to a destination directory.

## Behavior

1. **Arguments**: Requires exactly one positional argument: the destination directory path.
2. **Directory creation**: Creates the destination directory (and parents) with mode `0755` if it does not exist.
3. **Copy**: Opens the currently-running executable, creates `<destination>/step-runner`, and copies the contents.
4. **Permissions**: Sets the destination file to mode `0755`.

## Interface

### Command signature

| Command | Usage | Positional args |
|---------|-------|----------------|
| `bootstrap` | `step-runner bootstrap <destination>` | Required destination directory |

### Exit codes

A command error causes a non-zero exit code (1). No error causes exit code 0. Usage errors are silenced.

## Constraints

- **Requires exactly one argument**: The destination directory is mandatory. The command fails if the directory cannot be created or the binary cannot be copied.

## Edge Cases

- **Destination already contains `step-runner`**: The file is overwritten (the existing file is truncated).
