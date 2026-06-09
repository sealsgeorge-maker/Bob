# Script Steps

## Purpose

Script steps are a first-class step type for executing shell scripts inline within a step definition. They provide a concise `script:` YAML key that the compiler transforms into a builtin function invocation, handling shell selection, environment propagation, and export file plumbing automatically.

## Behavior

### Compilation

When the YAML parser encounters a `script:` key on a step, it is rewritten into a builtin function call before execution:

1. The step's `func` is set to a function reference with protocol `function` and path `["script"]`.
2. Two inputs are injected:
   - `script` -- the literal script string from the YAML.
   - `parent_export_file` -- set to `${{ export_file }}`, which resolves to the parent step's export file at evaluation time.
3. The original `script` field is cleared.

Compilation rejects a `script:` step if it also specifies `func`, `action`, or `inputs` -- these are mutually exclusive.

### Validation

A step with a `script:` key must have a `name` field. The name must be a valid identifier. An empty script string is treated as absent and skipped during compilation (no function rewrite occurs).

### Execution

When the `script` builtin function runs:

1. **Input retrieval**: The `script` and `parent_export_file` inputs are read from the steps context.
2. **Export file substitution**: All occurrences of the parent export file path in the script string are replaced with the current step's own export file path. This allows `${{ export_file }}` references within the script body to write to the correct export file, so that exported variables are accessible to subsequent sibling steps.
3. **Shell selection**: The runner searches for an available shell by probing a fixed list of paths in order: `/usr/local/bin/bash`, `/usr/bin/bash`, `/bin/bash`, `/usr/local/bin/sh`, `/usr/bin/sh`, `/bin/sh`. The first path that exists and is executable (regular file with any execute bit set) is used.
4. **Script execution**: The script string is passed to the selected shell via `shell -c <script>`. The command inherits the step's environment variables, runs in the step's working directory, and has its stdout/stderr connected to the step's output pipe.
5. **Exit code propagation**: The shell's exit code propagates through process execution. A non-zero exit causes the step to fail with the corresponding error.

### Export file handling

The export file substitution in step 2 is a workaround for expression evaluation ordering. During compilation, `${{ export_file }}` in the script body gets captured as the literal input value. At evaluation time, expressions are resolved against the *run step* context, so `${{ export_file }}` resolves to the run step's export file -- not the script step's. The substitution corrects this by replacing the run step's export file path with the script step's own path at runtime.

## Interface

### YAML syntax

```yaml
run:
  - name: greet
    script: echo "Hello, world!"

  - name: multiline_example
    script: |
      echo "line one"
      echo "line two"

  - name: with_env
    env:
      MY_VAR: "value"
    script: echo $MY_VAR

  - name: export_example
    script: echo '{"name":"MY_VAR","value":"hello"}' > ${{ export_file }}
```

The `script:` key accepts a string value. Multiline scripts use standard YAML block scalars (`|` or `>`).

### Inputs spec

The builtin function declares two inputs:

| Input | Type | Default | Description |
|-------|------|---------|-------------|
| `script` | string | (none, required) | The shell script to execute |
| `parent_export_file` | string | `${{ export_file }}` | The parent step's export file path, used for export file substitution |

## Constraints

- **Not supported on Windows.** Shell selection returns an error on Windows. The search paths are Unix-only.
- **Shell selection is automatic and not configurable.** The runner picks the first available shell from the search list. Bash is preferred over sh.
- **No temp file is used.** The script string is passed directly to the shell via the `-c` flag, not written to a temporary file.
- Validation rules including mutual exclusivity and name requirements are defined in [schema-validation.md](../schema-validation.md).

## Edge Cases

- **Empty script string**: Treated as absent. No compilation rewrite occurs, and the step must have some other type (`run`, `exec`, etc.) or validation fails.
- **Non-zero exit code**: The shell's exit code surfaces as an error from process execution. The step result is a failure with exit code `1` (execution error) at the builtin function level.
- **No shell found**: If none of the search paths resolve to an executable file, shell selection returns an empty string with no error. The subsequent process execution will fail with a "no such file or directory" error (or equivalent) because the command is empty, and the step result will record exit code `-1`. This surfaces as a generic exec failure rather than a specific "no shell available" message.
- **Script contains parent export file path literally**: The substitution replaces all occurrences of the parent export file path string, including any that appear coincidentally (not from `${{ export_file }}`). In practice this is safe because export file paths are unique temp file paths.
- **Multiline scripts**: Work naturally because the entire string (including newlines) is passed as a single `-c` argument to the shell.

## Dependencies

- **builtin-functions**: Script steps execute as a builtin function registered under the name `script`. The builtin function machinery handles environment expansion, panic recovery, and output collection.
- **environment-scoping**: The step's `env` map is expanded and applied before the script runs. The script command inherits the full environment from the step's execution context.
