# Environment Scoping

## Purpose

Environment scoping provides a lexical scoping system for environment variables across function execution. It ensures that each step sees a consistent, layered view of variables where inner scopes override outer scopes, mutations from exports propagate globally, and all variable values are expanded through expression evaluation before use.

## Behavior

### Scope hierarchy

Environment variables are organized in a parent-child chain of `Environment` nodes. The hierarchy from outermost to innermost is:

1. **OS environment** -- filtered variables from the host process (e.g., `PATH`, `LANG`, `SHELL`). Job variables listed in `RUNNER_JOB_VAR_NAMES` are excluded from this layer.
2. **Global environment** -- system-level variables always set for any step (e.g., `CI_FUNCS_LOG_LEVEL`). Built on top of the OS environment as a new lexical scope.
3. **Run environment** -- variables from the gRPC run request (`request.Env`), layered on top of global environment. In CLI mode, this layer may be absent.
4. **Step environment** -- variables declared in a step definition's `env:` key, expanded and applied when the step begins execution.
5. **Sub-step environment** -- when a step invokes another step, the caller's `env:` entries on the step reference are expanded in the caller's context, then passed as a new lexical scope to the callee.

Each layer is a new `Environment` node whose `parent` pointer references the previous layer. This forms a linked list from innermost scope to outermost.

### Precedence rules

When looking up a variable by name, the system searches from the innermost scope outward:

1. **Mutations** on the current scope (most recent mutation first).
2. **Base variables** of the current scope.
3. Repeat for the parent scope, continuing to the root.

The first match wins. This means: step env overrides run env, which overrides global env, which overrides OS env. Mutations (from exports) at any scope level take precedence over the base variables at that same level.

### Variable expansion

When a step's `env:` map is applied, each value is expanded through the expression evaluation system using `${{ }}` syntax before being stored. The expansion context includes all currently visible environment variables, inputs, step outputs, and other interpolation context fields.

Expansion happens once at the time the env map is applied. Values are not re-expanded on subsequent lookups. This means expansion is non-recursive: if variable `A` expands to `${{ env.B }}`, the literal string `${{ env.B }}` is not expanded again.

### Mutations (exported variables)

Steps can write variables to an export file during execution. After a step completes, exported variables are read and applied as a **mutation** to the global context's environment.

Mutations are appended to an ordered list on the environment node. When multiple steps export variables, later exports take precedence over earlier ones for the same key. Mutations are visible to all subsequent steps because they are applied to the shared global environment node.

### Snapshot consistency

The environment uses locking to ensure consistent snapshots. When variable values are read, locks are acquired on every node in the chain (from deepest to shallowest) before reading. This prevents partial reads when mutations are being applied concurrently.

### Sub-step environment isolation

When a step reference includes an `env:` map, those values are expanded in the calling step's context and applied as a new lexical scope on top of the caller's environment. The resulting environment is passed to the sub-step. The sub-step then creates its own execution context with this environment, establishing a new scope boundary. The sub-step's own `env:` definition adds another layer on top.

This means a sub-step sees: its own env > caller-provided env > global env chain.

## Interface

### YAML syntax

Environment variables can be declared at the step definition level:

```yaml
spec:
  env:
    GREETING: "hello"
    TARGET: ${{ inputs.name }}
```

And at the step reference level (when invoking a sub-step):

```yaml
steps:
  - name: greet
    step: ./greet
    env:
      LANG: en_US
      DEBUG: "true"
```

## Constraints

- Environment variable keys and values are strings. No structured values are supported in the environment itself.
- Variable expansion uses the expression evaluation system and is performed exactly once per env entry. There is no recursive or iterative re-expansion.
- The `RUNNER_JOB_VAR_NAMES` variable (base64+gzip encoded) lists job variable names that must be excluded from the OS environment layer. This prevents CI job variables from leaking into the step execution environment through the OS.
- Adding a lexical scope with an empty map is a no-op, avoiding unnecessary chain growth.
- Mutation locks are acquired in deepest-to-shallowest order to prevent deadlocks.
- A step execution context must always have a non-nil environment (enforced by a precondition check at construction).

## Edge Cases

- **Variable referencing another variable**: If `env.A` is set to `${{ env.B }}` and `B` is `"hello"`, then `A` resolves to `"hello"`. However, if `A` is set to `${{ env.C }}` and `C` is `${{ env.D }}`, `A` gets the literal value of `C` (which is `${{ env.D }}`), not the value of `D`. Expansion is single-pass.
- **Empty value vs unset**: Looking up a variable returns an empty string for both an explicitly empty variable and a variable that does not exist. There is no way to distinguish between the two at the step level. The global context provides a separate lookup that distinguishes existence.
- **Same key at multiple scopes**: The innermost scope wins. If the OS environment has `FOO=1`, global env has `FOO=2`, and step env has `FOO=3`, the step sees `FOO=3`.
- **Export overriding step-level env**: Exports mutate the global environment node, not the step's local scope. A subsequent step will see the exported value when looking up from its own scope chain, because the global node's mutations are checked during traversal.
- **Concurrent mutations**: Multiple threads of execution can safely apply mutations and read variables concurrently due to the locking protocol.
- **Empty env map on lexical scope**: Returns the same environment node without creating a new child, keeping the chain minimal.
- **OS variable filtering**: When building the OS environment for CI mode, an allowlist of safe variable names is used. All other OS variables are excluded. An alternative mode uses rejection predicates for more flexible filtering.

## Dependencies

- **expression-evaluation**: Environment values containing `${{ }}` syntax are expanded through the expression evaluation system before being stored in the environment.
