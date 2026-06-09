# Builtin Functions

## Purpose

Builtin functions are compiled-in Go implementations of steps that run in-process rather than as external commands. They provide core capabilities (like `script` execution and OCI image building) that ship with the step runner binary and require no external fetch or resolution.

## Behavior

### Registration

At startup, builtin functions are registered into a function repository. Each registration associates a string name with a spec (declaring inputs/outputs) and an implementation. The following builtins are registered by default:

- `script` -- inline script execution
- `function/oci/build` and `step/oci/build` (legacy name) -- OCI image building
- `function/oci/publish` and `step/oci/promote` (legacy name) -- OCI image publishing

Registration rejects empty names, nil specs, nil implementations, and duplicate names.

### Lookup

When a step references a builtin function, the spec is fetched from the repository by name. A function descriptor is constructed with definition type `function_def` and the function name is stored in the delegate field. The function implementation itself is not serialized -- it is re-looked-up by name at execution time.

### Execution flow

When a `Builtin` function runs, it proceeds through these phases in order:

1. **Environment expansion**: The step's `env` map is expanded and applied to the steps context. If expansion fails, the step returns a failure result.
2. **Function lookup**: The registered function is located by name.
3. **Context isolation**: A `BuiltinContext` is created from the steps context. This snapshots only the data the builtin needs (pre-expanded inputs, environment, file paths, I/O writers) and excludes access to previously executed step results or internal runner state.
4. **Invocation**: The function is called with the isolated `BuiltinContext` and crash recovery wrapping. If the function crashes, it is caught and returned as an error rather than terminating the process.
5. **Output collection**: Outputs are read either directly from the output file (standard mode) or from a delegate step result (delegate mode), depending on the spec's output configuration.
6. **Export collection**: Exported environment variables are read and merged into the global environment.

### Cancellation

Unlike exec functions, builtins do not participate in cancellation automatically. The Builtin wrapper forwards the
incoming context unchanged to the function implementation; the cooperative cancellation path (the Cancel RPC) does not
cancel that context on its own. Individual builtin implementations are responsible for opting in by consulting the job's
cancellation signal (exposed on BuiltinContext) and deriving a cancellation-aware context for any long-running work they
dispatch.

- script, function/oci/build, and function/oci/publish opt in: they derive a cancel-aware context and thread it through
their subprocess and network calls, so both the forceful (Close) and cooperative (Cancel) paths abort in-flight work.
- A builtin that does not opt in will not observe Cancel. It runs to completion and only reacts to the forceful path
when Close cancels the underlying context.

Because this is opt-in, a new builtin must explicitly add cancellation handling; it is not inherited from the Builtin
wrapper.

### Exit code mapping

The exec result records an integer exit code:

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Execution error (the `StepFunc` returned an error) |
| 2 | Working directory error (could not determine current directory) |
| 3 | Function not found (lookup failed) |

### Crash recovery

Function invocation is wrapped with crash recovery. If the function crashes, the crash value and a full stack trace are captured and returned as an error. This prevents a misbehaving builtin from terminating the entire runner process.

## Interface

### BuiltinContext

Builtin functions receive a `BuiltinContext` interface rather than the full steps context. This restricts access to only what builtins need:

- **Inputs**: `GetInput`, `GetInputWithDefault` -- all expressions pre-expanded
- **Environment**: `GetEnv`, `GetEnvs`, `GetEnvList` -- snapshot of the expanded environment at invocation time
- **Environment lookup**: `LookupEnv` -- delegates to the live global environment so builtins can see variables exported by prior steps
- **Paths**: `WorkDir`, `ProjectDir`, `GetOutputFile`, `GetExportFile`
- **I/O**: `Pipe` -- stdout/stderr writers

Builtins cannot access `View()`, `StepResults()`, `RecordResult()`, `AddGlobalEnv()`, or other internal runner state.

### Protobuf

The `Definition.type` field is set to `function_def` for builtin functions. The `Definition.delegate` field carries the function name so it can be re-resolved at execution time.

## Constraints

- All builtin functions must be registered at startup before any step execution begins. There is no mechanism for runtime registration after initialization.
- Registration and lookup are thread-safe, allowing concurrent step execution to resolve builtins without contention.
- A function name cannot be registered twice; the second registration returns an error.
- Function implementations are not serializable. The `FunctionDescriptor` stores only the function name; the implementation is re-looked-up each time the step executes.

## Edge Cases

- **Crash during execution**: The crash is caught by the recovery wrapper. The error includes the crash value and a stack trace. The exit code is `1` (execution error).
- **Function not found**: If the function cannot be located by name, the exit code is `3` and the step result is a failure.
- **Delegate output vs direct output**: When the spec declares delegate outputs, the builtin reads a serialized step result from the output file rather than reading individual output values. This allows a builtin to produce outputs on behalf of sub-steps it orchestrates.
- **Working directory unavailable**: If the current working directory cannot be determined (e.g., the directory was deleted), the exit code is `2` and the step result is a failure.
- **Cancellation of a non-participating builtin**: Cancel is a no-op for a builtin that does not observe the cooperative
cancellation signal. Such a builtin only terminates when its work completes naturally or when Close cancels the
underlying context.

## Dependencies

- **inputs-outputs**: Builtin functions receive inputs via expression expansion and produce outputs via the output file or delegate mechanism.
- **function-references**: Steps reference builtins using the `function` protocol, which routes resolution through the function repository.
