# Nested Functions

## Purpose

Nested functions compose multiple sub-steps into a single function by executing them sequentially. They are the mechanism for building higher-level functions out of existing step references, with results from earlier steps available to later steps via expression interpolation.

## Behavior

### Execution flow

When a nested function (definition type `steps`) runs, it proceeds through these phases in order:

1. **Environment expansion**: The function's `env` map is expanded against the current steps context and applied to the environment. If expansion fails, the step returns a failure result.
2. **Sequential step execution**: Each sub-step in the `steps` list is executed in order. For each sub-step:
   a. The step reference is resolved: the function definition is fetched, inputs are expression-expanded, and environment variables are expanded against the parent steps context.
   b. A new `StepsContext` is created for the sub-step with its own inputs, a cloned environment (with lexical scoping), and its own output/export files.
   c. The resolved function is executed within that context.
   d. The sub-step's result is recorded in the parent steps context regardless of success or failure.
   e. If the sub-step returns an error, execution halts immediately -- no subsequent sub-steps run. The parent returns a failure result with the sub-step's error.
3. **Output collection**: After all sub-steps complete successfully, outputs are collected using one of two strategies:
   - **Interpolated outputs**: Each output defined in the function's `outputs` map is expression-expanded against the steps context. This allows outputs to reference sub-step results (e.g., `${{steps.build.outputs.artifact}}`).
   - **Delegated outputs**: If the spec's output method is `delegate`, the outputs are taken directly from the sub-step whose name matches the `delegate` field. If no matching sub-step is found, the function fails.

### Result accumulation

As each sub-step completes, its `StepResult` is recorded by name in the parent `StepsContext`. This makes prior step results available to subsequent steps through the expression context under `steps.<name>.outputs.<key>`. A sub-step result is recorded even when the step fails, so that partial results are preserved for error reporting.

### Sub-step resolution

Each sub-step:

1. Fetches the step's function definition from its resource (local path, remote reference, etc.).
2. Validates that all provided inputs are declared in the function's spec.
3. Expression-expands each input value and environment variable against the parent context.
4. Merges the parent environment with the sub-step's env overrides using lexical scoping.
5. Parses the fetched definition into a function (which may itself be another nested function, an exec function, etc.).
6. Creates a fresh execution context and delegates execution to the parsed function.

### Cancellation

A nested function checks for cancellation *between* sub-steps: before launching each sub-step, it tests a context that
is cancelled by either Cancel (via `JobCtrl.RequestCancel`) or Close (via the job's main context). If cancellation was
requested, the sequence halts without launching further sub-steps.

Cancellation *during* a running sub-step depends on the sub-step:

- Exec and cancellation-aware builtins observe cancellation and return an error; the nested function halts via the
  same early-exit path used for any sub-step failure.
- A builtin that does not watch its context or `JobCtrl.Cancelled()` runs to completion. Its result is recorded
  normally, and the between-step check then halts the sequence before the next sub-step is launched.

There is no mechanism to skip remaining sub-steps mid-flight beyond what the currently-running sub-step chooses to
honor.

## Interface

### YAML syntax

In a `func.yml` definition document, a nested function declares a list of sub-steps:

```yaml
spec:
  inputs:
    name:
      type: string
  outputs:
    greeting:
      type: string
definition:
  steps:
    - name: greet
      step: ./greet
      inputs:
        who: ${{inputs.name}}
    - name: log
      step: ./log
      inputs:
        message: ${{steps.greet.outputs.greeting}}
  outputs:
    greeting: ${{steps.greet.outputs.greeting}}
```

Each entry in `steps` has:

- `name` (required): A unique identifier used to reference this sub-step's results.
- `step` (required): A step reference (local path, remote URI, etc.).
- `inputs` (optional): A map of input values, supporting expression interpolation.
- `env` (optional): A map of environment variable overrides.

Outputs can alternatively use the delegate pattern:

```yaml
spec:
  output_method: delegate
definition:
  delegate: build
  steps:
    - name: build
      step: ./build
```

### Protobuf

```protobuf
message Definition {
  repeated Step steps;
}

enum DefinitionType {
  steps;
}
```

The `Definition.type` field is set to `steps` for nested functions.

## Constraints

- Sub-steps execute sequentially. Parallel execution is not supported.
- A failure in any sub-step halts the sequence immediately. Subsequent sub-steps are skipped.
- Sub-step names must be unique within a sequence. The name is used as the key when recording results, so duplicate names would overwrite earlier results.
- Input names provided to a sub-step must match inputs declared in that sub-step's spec. Providing an undeclared input is an error.
- Expression expansion failures in inputs, environment variables, or outputs cause an immediate failure.
- Each sub-step gets its own execution context with an independent environment clone. Environment mutations inside a sub-step do not leak back to sibling steps (lexical scoping).
- Cancellation is checked between sub-steps: Cancel or Close halts the sequence before the next sub-step is launched.
  A non-cancellation-aware sub-step cannot be interrupted mid-execution, but the sequence still halts at the following
  between-step check.

## Edge Cases

- **Empty steps list**: A nested function with no sub-steps succeeds immediately. Output collection still runs, so outputs must resolve without referencing any step results.
- **Single step**: Behaves identically to a multi-step sequence with one element. The step runs, its result is recorded, and outputs are collected.
- **All steps fail**: Only the first failing step is observed. Execution stops at the first error, so subsequent steps never run.
- **Output collisions**: If multiple sub-steps produce outputs with the same key names, this does not cause a conflict at the sequence level because outputs are namespaced by step name in expressions (e.g., `${{steps.a.outputs.x}}` vs `${{steps.b.outputs.x}}`).
- **Delegate step not found**: When using `output_method: delegate`, if no sub-step result matches the `delegate` name, the function returns an error.
- **Recursive nesting**: A nested function's sub-steps can themselves be nested functions. Each level creates its own execution context, so there is no depth limit beyond system resources.
- **Cancellation while a non-participating sub-step runs**: Cancel cannot interrupt a sub-step that does not opt into
  cooperative cancellation. The sub-step runs to completion and its result is recorded, but the between-step
  cancellation check then halts the sequence before the next sub-step is launched.

## Dependencies

- **exec-functions**: Sub-steps within a nested function are often exec functions.
- **expression-evaluation**: Inputs, environment variables, and outputs are expression-expanded against the steps context.
- **environment-scoping**: Each sub-step receives a lexically scoped environment clone. The parent's env is inherited but sub-step env overrides do not propagate to siblings.
- **inputs-outputs**: Inputs are validated against the sub-step spec and expanded. Outputs are collected via interpolation or delegation after all sub-steps complete.
