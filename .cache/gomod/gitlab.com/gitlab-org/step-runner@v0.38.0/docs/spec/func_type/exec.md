# Exec Functions

## Purpose

Exec functions execute a system command as the implementation of a step. They are the primary mechanism for running shell scripts, compiled binaries, and other executables within the step runner. An exec function maps directly to an OS-level process invocation (not a shell pipeline).

## Behavior

### Execution flow

When an exec function runs, it proceeds through these phases in order:

1. **Environment expansion**: The step's `env` map is expanded (expressions resolved) and applied to the steps context. If expansion fails, the step returns a failure result.
2. **Command execution**: The `exec.command` list is expression-expanded and executed as a system process. The first element is the executable; remaining elements are arguments. No shell is implicitly invoked -- if shell features are needed, the command must explicitly invoke a shell (e.g., `["/bin/bash", "-c", "..."]`).
3. **Output collection**: Outputs are read either from the output file (standard mode) or from a delegate step result (delegate mode).
4. **Export collection**: Exported environment variables are read and merged into the global environment.

### Cancellation

An exec function participates automatically in both cancellation paths described in architecture.md. The forceful path
(Close, job timeout) cancels the incoming context, which the command wrapper translates into SIGTERM (Unix) or
CTRL_BREAK_EVENT (Windows) to the process group, followed by SIGKILL after the configured graceful-exit delay. The
cooperative path (Cancel) triggers the same signal sequence via a cancellation-aware context derived from the job.

If the command returns a non-zero exit code or a spawn error after cancellation has fired, the cancellation is folded
into the error so the job is classified as cancelled rather than failure. A process that handles the termination signal
by exiting cleanly with code 0 is reported as success: a clean exit after a cancel is indistinguishable from a clean
exit without one.

### Expression expansion

Every element in `exec.command` and the `exec.work_dir` field undergoes expression expansion against the current steps context before use. This supports expressions like `${{inputs.name}}`, `${{env.VAR}}`, and `${{output_file}}`.

### Working directory resolution

- If `exec.work_dir` is specified, it is expression-expanded and used as the working directory.
- If `exec.work_dir` is empty, the steps context's current working directory is used.

### Exit code extraction

- If the process runs and terminates, its exit code is captured.
- If the process fails to start (e.g., command not found), the exit code is `-1`.
- A non-zero exit code results in a failure status on the step result.

### stdout/stderr handling

stdout and stderr are piped to the steps context's pipe, which connects them to the log-following infrastructure. The exec function does not capture or interpret these streams itself.

### Windows path conversion

On Windows, the first argument (the executable path) is automatically converted from Unix-style path separators (`/`) to OS-native separators (`\`). Specifically:

- A `./` prefix is preserved as `.\` followed by the cleaned path.
- Other paths containing `/` are cleaned and converted to OS-native separators.
- Arguments after the first are **not** converted. Non-executable arguments that need OS-native paths should use expression values like `${{func_dir}}` which are already OS-native.

## Interface

### YAML syntax

In a `func.yml` definition document:

```yaml
exec:
  command:
    - /bin/bash
    - -c
    - echo 'hello ${{inputs.who}}'
  work_dir: ${{func_dir}}
```

`command` is required and must be a list of strings. `work_dir` is optional.

### Protobuf

```protobuf
message Definition {
  Exec exec;
  message Exec {
    repeated string command;
    string work_dir;
  }
}
```

The `Definition.type` field is set to `exec` for exec functions.

## Constraints

- The `command` list must have at least one element (the executable).
- No implicit shell is invoked. Shell features (pipes, redirects, globbing) require an explicit shell in the command list.
- On Windows, only the first command argument (the executable path) undergoes automatic path separator conversion. All other arguments are passed as-is.
- Expression expansion failures in command arguments or `work_dir` cause an immediate failure result.

## Edge Cases

- **Command not found**: When the executable does not exist, process execution returns an error. The exit code is recorded as `-1` and the step result status is `failure`.
- **Non-zero exit code**: The step result is `failure`. The exit code is preserved in `StepResult.ExecResult.exit_code`.
- **Delegate outputs**: When the spec's output method is `delegate`, outputs are read from the output file as a serialized `StepResult` rather than individual output values. This allows an exec function to produce outputs on behalf of sub-steps.
- **Simple command names**: Command names without path separators (e.g., `nonexistent-command`) bypass the Windows path conversion logic entirely, relying on PATH lookup.
- Graceful exit on SIGTERM: A command that traps SIGTERM and exits with code 0 is classified as success, not cancelled.
Cancellation is only surfaced when the process exits with an error or is force-killed after the grace period.

## Dependencies

- **environment-scoping**: Exec functions expand and apply env vars from the step definition before execution, and collect exported env vars after execution.
- **inputs-outputs**: Inputs are available during expression expansion. Outputs are collected from the output file (or delegate) after command completion.
