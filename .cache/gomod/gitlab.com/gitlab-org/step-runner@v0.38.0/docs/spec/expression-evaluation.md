# Expression Evaluation

## Purpose

Expression evaluation provides dynamic value interpolation within step definitions using `${{ }}` syntax. It allows steps to reference environment variables, inputs, outputs from previous steps, and other contextual data at runtime, enabling data flow between steps and dynamic configuration.

## Behavior

### Parsing

Expressions are embedded in strings using the `${{ <expr> }}` template syntax. The parser delegates to the Moa library's template parser, which extracts expression nodes from the surrounding literal text. A string may contain multiple `${{ }}` blocks interspersed with literal text, or consist of a single expression with no surrounding text.

If the entire string is a single expression (no surrounding literal text), the result preserves the expression's native type (number, boolean, map, list, or null). If the expression is embedded within surrounding text, the result is coerced to a string via concatenation.

Parsing errors include positional information (byte offset and length) pointing to the failing portion of the input string.

### Evaluation

Parsed expressions are evaluated against a Moa environment containing context variables and standard library functions. The environment is constructed by:

1. Registering Moa's standard library functions.
2. Adding named contexts as top-level keys in the environment's value map.

Evaluation errors include positional information when available.

### Context variables (step interpolation)

During step execution, the `InterpolationContext` provides the following named contexts:

| Context       | Type              | Description |
|---------------|-------------------|-------------|
| `env`         | map[string]string | Environment variables available to the step. |
| `inputs`      | map[string]value  | Input values passed to the current function. |
| `job`         | map[string]value  | Alias for `vars`. Job-level variables. |
| `vars`        | map[string]value  | Job-level variables. |
| `steps`       | map[string]object | Results from previously executed steps, keyed by step name. Each entry contains an `outputs` map. |
| `export_file` | string            | Path to the file where the step can write exported variables. |
| `output_file` | string            | Path to the file where the step can write output values. |
| `step_dir`    | string            | Directory containing the function definition. Alias for `func_dir`. |
| `func_dir`    | string            | Directory containing the function definition. |
| `work_dir`    | string            | Working directory for the step execution. |

### Context variables (job input evaluation)

When evaluating job-level inputs, a more limited context is available:

| Context       | Type              | Description |
|---------------|-------------------|-------------|
| `job.inputs`  | map[string]value  | The job's input values, potentially marked as sensitive. |

### Type system

Values flow through three type representations:

1. **Moa values** -- the expression engine's native types: null, string, number (float64), boolean, map, list, and function.
2. **Protobuf struct values** -- the serialization format used by gRPC and step definitions: null, string, number, boolean, struct, and list.
3. **Native types** -- used in the interpolation context fields (e.g., string maps for env).

Translation between Moa values and protobuf values is bidirectional. Nil protobuf values translate to Moa null. Function values cannot be translated to protobuf (this produces an error).

### Sensitive value propagation

Values can be marked as sensitive. The Moa value system propagates marks through evaluation: if an input is marked sensitive, any expression result derived from that input retains the sensitive mark. This allows the caller to detect that a result contains sensitive data and handle it accordingly (e.g., masking in logs).

### Recursive expansion

Recursive expansion walks a protobuf value tree (structs, lists, and strings) and interpolates all string values it encounters. Struct keys are also interpolated. Non-string leaf values (numbers, booleans, null) are returned unchanged.

When a string expression evaluates to a non-string type, string expansion serializes the result as JSON.

## Interface

### YAML syntax

Expressions are written inline in step YAML values:

```yaml
inputs:
  name: ${{ inputs.greeting }}
  message: "Hello, ${{ env.USER }}!"
  prev_output: ${{ steps.build.outputs.artifact_path }}
```

### Moa library

The expression engine delegates to the [Moa](https://gitlab.com/gitlab-org/moa) library for parsing and evaluation. Moa provides:

- Template parsing for `${{ }}` syntax.
- Expression evaluation against an environment value.
- A value system with mark propagation for tracking sensitive data.

#### Available operations

| Category | Operators |
|----------|-----------|
| Arithmetic | `+`, `-`, `*`, `/`, `%` (string concatenation via `+`) |
| Comparison | `==`, `!=`, `<`, `<=`, `>`, `>=` |
| Logical | `&&`, `||` (short-circuit), `!` (unary negation) |
| Property access | dot notation (`a.b`) and bracket notation (`a["b"]`, `a[0]`) |

#### Built-in functions

| Function | Description |
|----------|-------------|
| `str(value)` | Convert a value to its string representation |
| `num(value)` | Parse a string to a number |
| `bool(value)` | Convert a value based on truthiness rules |

#### Type system

Moa supports seven types: null, boolean, number (IEEE 754 double-precision), string, array,
object, and function. Function values are non-serializable (they cannot be translated to protobuf).
There is no implicit type conversion -- mixed-type arithmetic (e.g., `"hello" + 42`)
produces an error. Comparisons across types use a strict ordering: null < boolean < number <
string < array < object. Non-empty strings, arrays, and objects are truthy; empty ones, `0`,
`false`, and `null` are falsy.

#### Limitations

- No control flow constructs (no `if`, `for`, `while`).
- No user-defined functions.
- No comments.

For the full language specification, see the
[Moa documentation](https://docs.gitlab.com/ci/functions/moa/) and the
[expression language design document](https://gitlab.com/gitlab-com/content-sites/handbook/-/blob/main/content/handbook/engineering/architecture/design-documents/gitlab_steps/expression-language.md).

## Constraints

- Expressions must be valid Moa syntax. Invalid syntax produces a `ParseError` with positional information.
- Context availability depends on the execution phase: job input evaluation only has access to `job.inputs`, while step interpolation has access to the full `InterpolationContext`.
- Function-typed Moa values cannot be serialized to protobuf. Expressions that evaluate to a function value will produce an error during translation.
- The step results context (`steps`) only contains outputs from steps that have already completed. Referencing a step that has not yet executed yields a missing key.
- Environment variables (`env`) are string-typed. All other contexts may contain structured values (maps, lists, numbers, booleans).

## Edge Cases

- **Empty string input**: An empty string is returned as-is without parsing or evaluation.
- **Undefined context variables**: Accessing a key that does not exist in a context map follows Moa's default behavior for missing map keys (typically returns null).
- **Non-string expression in string context**: When string expansion is performed and the expression evaluates to a non-string value (e.g., a number or map), the result is JSON-encoded to produce a string representation.
- **Sensitive mark inference**: When a job input is marked sensitive and used in an expression, the resulting Moa value retains the sensitive mark. This propagation is handled by Moa's mark system, not by Step Runner.
- **Multiple expressions in one string**: A string like `"${{ a }}-${{ b }}"` is parsed as a template with interleaved literals and expressions. The result is always a string because the expressions are concatenated with literal text.
- **Expression as sole value**: A string that is exactly `${{ expr }}` with no surrounding text preserves the expression's native type. For example, `${{ 42 }}` evaluates to the number 42, not the string `"42"`.
- **Struct key interpolation**: Map/struct keys are also interpolated during `Expand`, so dynamic keys like `${{ inputs.key_name }}` are supported.

## Dependencies

- **environment-scoping**: Provides the `env` context values available to expressions.
- **inputs-outputs**: Defines how `inputs` and step `outputs` are populated and consumed by expressions.
