# Schema Validation

## Purpose

The schema validation layer validates and compiles YAML step definitions and spec declarations into protobuf messages. It enforces identifier naming rules, type correctness, mutual exclusivity of step kinds, and structural constraints before any step can be executed.

## Behavior

### Validation pipeline

Validation proceeds in phases during compilation:

1. **Parse YAML** -- the YAML document is parsed into spec or step structures. During parsing, the `step` keyword is normalized to `func` (the `step` field is a deprecated alias for `func`).
2. **JSON Schema validation** -- the parsed structure is round-tripped to produce an untyped value, then validated against an embedded JSON Schema (`spec.json` or `step.json`).
3. **Field validation** -- identifier names, type declarations, and required fields are checked programmatically.
4. **Type checking** -- default values are compiled to protobuf and their value kinds are verified against declared types.
5. **Mutual exclusivity** -- for step definitions, exactly one step kind must be set.
6. **Compile to protobuf** -- the validated struct is converted to its protobuf representation.

### Identifier validation

All identifiers (step names, input names, output names, env keys) must match the pattern `^[a-zA-Z_][a-zA-Z0-9_]*$`. That is: start with a letter or underscore, followed by zero or more letters, digits, or underscores. Hyphens, dots, spaces, and other characters are rejected.

### Spec validation

When compiling a spec:

1. If `spec` is nil, an empty spec with no inputs or outputs is produced.
2. Each input name is validated as an identifier.
3. Each input type is checked against the allowed set: `string`, `number`, `boolean`, `array`, `struct`. An unrecognized type produces an error.
4. Each input is compiled to protobuf. If a default value is provided, its value kind must match the declared type (e.g., a `number` input must have a numeric default). A mismatch produces a compile error.
5. The `outputs` field is inspected:
   - If it is a map of named outputs, each output name is validated as an identifier, each output type is checked, and each output is compiled with the same default-type verification as inputs.
   - If it is the string `"delegate"`, the output method is set to `delegate`.
   - If it is any other string, a validation error is produced.
   - If it is nil/omitted, the output method defaults to `outputs` with an empty output map.

### Step validation

When compiling a top-level step definition:

1. **Name requirement**: If the step has a `script`, `action`, or `func` field set, the `name` field is required and must be a valid identifier.
2. **Env keys**: Every key in the `env` map must be a valid identifier.
3. **Input keys**: Every key in the `inputs` map must be a valid identifier.
4. **Output keys**: Every key in the `outputs` map must be a valid identifier.
5. **Exec command**: If `exec` is set, the `command` list must be non-empty.
6. **Function reference validation**: If `func` is a structured reference, exactly one of `git` or `oci` must be set:
   - `git` requires both `url` and `rev` fields.
   - `oci` requires `registry`, `repository`, and `tag` fields.
7. **Sub-step validation**: If `run` is set, each sub-step is validated recursively.
8. **Mutual exclusivity**: Exactly one of `exec` or `run` must be provided. Zero or more than one produces an error.

### Keyword compilation

Before a sub-step is compiled to protobuf, syntactic sugar keywords are expanded:

- **`script` keyword**: Rewritten to a `func` reference pointing to the built-in `script` function, with the script text and `parent_export_file` passed as inputs. Cannot be combined with `func`, `action`, or explicit `inputs`.
- **`action` keyword**: Rewritten to a `func` reference pointing to `gitlab.com/components/action-runner`, with the action identifier and original inputs nested under the `action` and `inputs` input keys. Cannot be combined with `func` or `script`.

## Interface

### YAML syntax (spec)

```yaml
spec:
  inputs:
    name:
      type: string
      default: "world"
    count:
      type: number
    verbose:
      type: boolean
      sensitive: true
  outputs:
    result:
      type: string
```

### YAML syntax (step definition)

```yaml
name: my_function
exec:
  command: ["echo", "hello"]
  work_dir: /tmp
env:
  MY_VAR: value
```

```yaml
name: my_sequence
run:
  - name: greet
    script: echo "hello"
  - name: build
    func: "gitlab.com/my/step@v1"
    inputs:
      target: linux
outputs:
  greeting: ${{ steps.greet.outputs.result }}
```

### Validation errors

All validation errors include descriptive messages with context about which field failed (e.g., `"input name \"bad-name\": invalid identifier"`, `"input type string and default value type must match"`).

## Constraints

- Identifiers must match `^[a-zA-Z_][a-zA-Z0-9_]*$`. No hyphens, dots, or spaces.
- Every input and output must declare an explicit `type`. Omitting it produces a compile error.
- Default values must match their declared type exactly. No implicit coercion.
- The `outputs` field in a spec accepts only a map of output declarations or the literal string `"delegate"`. Any other string value is rejected.
- Exactly one step kind must be set in a definition: either `exec` or `run`. Setting both or neither is an error.
- The `script` keyword cannot be combined with `func`, `action`, or `inputs`.
- The `action` keyword cannot be combined with `func` or `script`.
- A structured function reference must use exactly one of `git` or `oci`, not both.
- Git references require `url` and `rev`. OCI references require `registry`, `repository`, and `tag`.
- Steps with `script`, `action`, or `func` must have a non-empty `name` field.
- If `exec` is used, `command` must be non-empty.

## Edge Cases

- **Nil spec**: A `Spec` with a nil `Spec` field compiles successfully to an empty protobuf spec with no inputs, no outputs, and `outputs` output method.
- **Invalid identifier characters**: Names like `"my-input"`, `"123start"`, or `"has space"` are rejected with an `"invalid identifier"` error.
- **Default value type mismatch**: Providing `default: "hello"` on a `type: number` input produces a compile error because the value kind (string) does not match the declared type (`number`).
- **Multiple step kinds set**: Setting both `exec` and `run` produces an error. The check counts the number of step kind fields that are non-nil.
- **Deprecated `step` keyword**: The `step` field is treated as an alias for `func`. During YAML unmarshaling, if `step` is set and `func` is not, the value is moved to `func` and `step` is cleared.
- **Unknown output string**: Setting `outputs: "something"` (not `"delegate"`) on a spec produces a validation error.
- **Recursive sub-step validation**: Validation errors in nested `run` steps are wrapped with the step index (e.g., `"step[0]: field name: required"`).
- **String vs structured func reference**: The `func` field accepts either a short string reference (e.g., `"gitlab.com/my/step@v1"`) or a structured object with `git`/`oci` fields. Both are compiled to a reference protobuf message.

## Dependencies

- **inputs-outputs**: The spec validation layer validates input and output type declarations and default values that the inputs-outputs system relies on at runtime.
- **function-references**: Structured `Reference` objects (git, OCI) and short string references are validated and compiled as part of step compilation.
