# Architecture

This document describes how the step-runner's components connect into a working system. Individual
component specs describe what each piece does; this document describes how they fit together.

## YAML document structure

A function is defined in a `func.yml` file containing two YAML documents separated by `---`:

1. **Spec** — declares the function's interface: typed inputs (with optional defaults and sensitive
   flags), typed outputs (or `"delegate"` to forward a sub-step's outputs), and metadata.
2. **Definition** — describes what the function does: either an `exec` block (system command) or a
   `run` list of nested steps.

Example:

```yaml
spec:
  inputs:
    greeting:
      type: string
      default: "hello"
  outputs:
    message:
      type: string
---
run:
  - name: greet
    script: echo "${{ inputs.greeting }}, world!"
```

When running under GitLab CI, the `STEPS` environment variable contains only the `run:` portion of
a step definition (the nested steps list). The `ci` command wraps this content as the `run` field
before parsing. See [ci-integration.md](ci-integration.md) for details.

## Execution pipeline

The end-to-end flow from input to results:

1. **Input** — a `func.yml` file (local, Git, or OCI), a gRPC `RunRequest`, or the `STEPS`
   environment variable. See [cli/run.md](cli/run.md), [grpc-api.md](grpc-api.md),
   [ci-integration.md](ci-integration.md).
2. **Parse YAML** — the YAML content is parsed into spec and step definition structures. The `ci`
   command parses only the `run` field. The gRPC path parses both spec and step documents with
   strict unknown-field rejection. See [schema-validation.md](schema-validation.md).
3. **Keyword expansion** — syntactic sugar keywords (`script:`, `action:`) are rewritten into
   `func` references with injected inputs before validation runs. This means validation applies to
   the expanded form, not the original YAML. See [schema-validation.md](schema-validation.md).
4. **Validation and compilation** — the expanded definition is validated (identifier rules, type
   correctness, mutual exclusivity) and compiled to protobuf messages.
   See [schema-validation.md](schema-validation.md).
5. **Function reference resolution** — the step's `func` value is resolved to a concrete resource
   location (Git URL, OCI image, local path, builtin name).
   See [func_ref/README.md](func_ref/README.md).
6. **Resource fetching** — the function implementation is fetched from the resolved location and
   parsed into a function descriptor containing the compiled spec and definition.
   See [resource-resolution.md](resource-resolution.md).
7. **Environment setup** — environment scopes are constructed in layers: OS environment → global
   environment → run environment → step environment → sub-step environment.
   See [environment-scoping.md](environment-scoping.md).
8. **Expression evaluation** — `${{ }}` expressions in inputs, environment values, and exec
   commands are interpolated against the current context.
   See [expression-evaluation.md](expression-evaluation.md).
9. **Function dispatch** — the function is dispatched by type: exec functions invoke a system
   command, nested functions execute their sub-steps sequentially, builtin functions run in-process.
   See [func_type/exec.md](func_type/exec.md), [func_type/nested.md](func_type/nested.md),
   [func_type/builtin.md](func_type/builtin.md).
10. **Output collection** — outputs are read from the output file, validated against the spec, and
    made available to subsequent steps via the `steps.<name>.outputs` expression context.
    See [inputs-outputs.md](inputs-outputs.md).
11. **Export propagation** — exported environment variables are read from the export file and
    propagated to the global environment scope.
    See [inputs-outputs.md](inputs-outputs.md), [environment-scoping.md](environment-scoping.md).
12. **Result reporting** — step results (status, outputs, exports, exec details) are serialized to
    a structured file for consumption by CI/CD tooling.
    See [reporting.md](reporting.md).

## Compilation pipeline

Compilation transforms YAML into protobuf messages. The ordering matters because keyword expansion
changes the structure that validation sees.

1. **Parse YAML** — the raw YAML is unmarshalled into Go structs. The deprecated `step` keyword is
   normalized to `func` during parsing.
2. **Keyword expansion** — `script:` and `action:` keywords are rewritten into `func` references
   with injected inputs. This happens before validation, so the validator sees the expanded form.
   For example, a `script: echo hello` step becomes a `func` reference to the builtin `script`
   function with `script` and `parent_export_file` inputs.
3. **JSON Schema validation** — the parsed structure is validated against an embedded JSON Schema
   (`spec.json` or `step.json`).
4. **Field validation** — identifier names, type declarations, and required fields are checked
   programmatically.
5. **Type checking** — default values are compiled to protobuf and their value kinds are verified
   against declared types.
6. **Mutual exclusivity** — a top-level definition must have exactly one of `exec` or `run`. Within
   a nested step, the `script`, `action`, and `func` keywords are mutually exclusive with each
   other (defined in [schema-validation.md](schema-validation.md)).
7. **Compile to protobuf** — the validated structure is converted to its protobuf representation.

Validation errors are descriptive and include context about which field failed. Nested step
validation errors are prefixed with the step index (e.g., `"step[0]: field name: required"`).

## Concurrency model

Three concurrency rules govern the system:

1. **Nested steps are sequential.** Sub-steps within a nested function execute one at a time, in
   order. A failure halts execution immediately — no subsequent sub-steps run.
   See [func_type/nested.md](func_type/nested.md).
2. **Jobs are concurrent.** The gRPC server runs multiple jobs in parallel, each in its own
   goroutine with an independent timeout-bound context. Jobs are tracked in an in-memory concurrent
   map keyed by job ID. See [job-lifecycle.md](job-lifecycle.md).
3. **Git fetches are serialized.** All git operations within a process are serialized behind a
   lock. Concurrent requests for any git resource queue until the current fetch completes. OCI and
   local fetches are not serialized. See [resource-resolution.md](resource-resolution.md).

## Code map

Where each pipeline stage lives in the source tree:

| Pipeline stage | Package | Key entry point |
|---|---|---|
| Parse YAML | `schema/v1` | `ReadSteps()` in `read.go` |
| Keyword expansion | `schema/v1` | `Step.expandKeywords()` in `step.go` |
| JSON Schema validation | `schema/v1` | `validateSpec()`, `validateStep()` in `validate.go` |
| Field validation and compilation | `schema/v1` | `Spec.Compile()`, `Step.Compile()` |
| Function reference resolution | `pkg/runner/resource` | `Parser.Parse()` in `parser.go` |
| Resource fetching | `pkg/runner/resource` | `Git`, `OCI`, `File`, `Function` |
| Environment setup | `pkg/runner` | `Environment` in `environment.go`, `GlobalContext` in `global_context.go` |
| Expression evaluation | `pkg/internal/expression` | `Expand()` in `interpolation.go` |
| Function dispatch | `pkg/runner/function` | `Parser.Parse()` in `step_parser.go` → `Exec`, `Steps`, `Builtin`, `Step` |
| Output and export collection | `pkg/runner` | `StepsContext` in `steps_context.go`, `StepFile` in `step_file.go` |
| Result reporting | `pkg/report` | `StepResultReport.Write()` in `step_result_report.go` |
| Dependency wiring | `pkg/di` | `Container` in `container.go` |

## Key types

The system uses a proto-first architecture. Protobuf messages (`proto.Spec`, `proto.Definition`,
`proto.StepResult`) are the primary data representation throughout the pipeline.
`FunctionDescriptor` is a thin domain wrapper that pairs the proto spec and definition with a
filesystem path.

### Core interfaces (all in `pkg/runner`)

- **`Function`** — a runnable unit. Embeds `Describer` and adds
  `Run(context.Context, *StepsContext) (*proto.StepResult, error)`. Implemented by `Exec`, `Steps`,
  `Builtin`, and `Step` in `pkg/runner/function`.
- **`StepParser`** — converts a `FunctionDescriptor` into a runnable `Function`.
  `Parse(*GlobalContext, *FunctionDescriptor, *StepParams, StepReference) (Function, error)`.
  Implemented by `Parser` in `pkg/runner/function`.
- **`StepResource`** — fetches a `FunctionDescriptor` from a source (Git, OCI, filesystem, or
  builtin registry). `Fetch(context.Context, *InterpolationContext) (*FunctionDescriptor, error)`.
- **`StepFunc`** — the implementation signature for a builtin step function:
  `func(context.Context, BuiltinContext) error`. Registered via `StepFunctionRepository.Register()`.

### Context types (all in `pkg/runner`)

- **`GlobalContext`** — job-level state: working directory, job variables, environment, stdout/stderr.
- **`StepsContext`** — execution context for a function invocation: step inputs, environment,
  output/export files, and result recording.
- **`FunctionDescriptor`** — wraps `proto.Spec` + `proto.Definition` + directory path. Provides
  accessors like `IsTypeExec()`, `Steps()`, `ExecCommand()`, and `SpecInputs()`.

## Context and cancellation

How `context.Context` and `JobCtrl` flow through the system and how cancellation is handled.

### Context lifecycle

1. **Root context** — CLI commands (`cmd/run`, `cmd/ci`) create `context.Background()` and
   immediately decorate it with structured logging via `log.NewContext()`.
2. **Job timeout** — the gRPC service path (`pkg/api/internal/jobs`) wraps the root context with
   `context.WithTimeout()` (default 2 hours). The timeout-bound context is stored in `Job.Ctx`.
3. **Execution** — the context passes unchanged through the step execution hierarchy:
   `Step.Run` → `Steps.Run` → `Exec.Run` / `Builtin.Run`. No intermediate layers derive child
   contexts.

### Cancellation channels

There are two parallel cancellation mechanisms:

1. **`context.Context`** — the forceful path. Cancelling `Job.Ctx` propagates immediately to all
   running steps. The `Close` RPC, job timeout expiry, and `Function.Run` returning all trigger
   this path.
2. **`JobCtrl`** (`pkg/runner/jobctl.go`) — the cooperative path. Each job owns a `*JobCtrl`
   carrying a `sync.Once`-guarded `chan struct{}` and a `GracefulExitDelay` duration. Calling
   `JobCtrl.RequestCancel()` closes the channel; callers of `JobCtrl.ListenCancel(ctx)` receive a
   derived context that is cancelled either when the parent ctx is cancelled or when the channel
   is closed. Steps wire themselves into this by calling `builtinCtx.JobCtrl().ListenCancel(ctx)`
   (builtins) or via `gracefulexitcmd` (exec). The `Cancel` RPC triggers this path.

The `JobCtrl` is shared via `GlobalContext` and exposed to builtins through
`BuiltinContext.JobCtrl()`.

### Exec process termination

Exec functions create commands via `gracefulexitcmd.New()` (`pkg/runner/gracefulexitcmd`), which
hooks into `exec.CommandContext` cancellation:

- **Unix** — sends `SIGTERM` to the process group, then waits up to `JobCtrl.GracefulExitDelay`
  (default 30 seconds, configurable via `RunRequest.graceful_exit_timeout`) before the OS
  hard-kills the process.
- **Windows** — sends `CTRL_BREAK_EVENT` to the process, with the same grace period.

### Job cleanup

`Job.Close()` cancels the job context and waits `GracefulExitDelay + 500ms` for `Run()` to
return before removing the job's temporary directory. The 500ms buffer gives `Function.Run` time
to observe the killed process and return after the grace period fires. `StepsContext.Cleanup()`
removes output and export temp files and does not use a separate context — it runs inline via
`defer`.
