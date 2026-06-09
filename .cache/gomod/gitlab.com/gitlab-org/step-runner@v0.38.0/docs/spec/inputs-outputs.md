# Inputs and Outputs

## Purpose

Inputs and outputs provide a typed interface system for passing data into and collecting results from step functions. Inputs are declared with types and optional defaults, validated at compile time, and resolved at runtime. Outputs are collected from files written by the step during execution, validated against the spec, and made available to subsequent steps.

## Behavior

### Input declaration

Each input is declared in the `spec.inputs` map with three optional fields:

| Field       | Type    | Description |
|-------------|---------|-------------|
| `type`      | string  | Required. One of: `string`, `number`, `boolean`, `array`, `struct`. |
| `default`   | any     | Optional default value. Must match the declared type. |
| `sensitive`  | bool    | When true, the runtime should prevent accidental disclosure. |

At compile time, the schema layer validates that:
1. The `type` field is present and is one of the five supported types.
2. If a `default` is provided, its protobuf value kind matches the declared type (e.g., a `number` input must have a `NumberValue` default, not a `StringValue`). A mismatch produces a compile error.

### Output declaration

Outputs are declared in one of two forms:

1. **Explicit outputs** -- a map of named outputs in `spec.outputs`, each with `type`, `default`, and `sensitive` fields (same structure as inputs).
2. **Delegate** -- the string literal `"delegate"` as the value of `spec.outputs`, indicating that this function's outputs are produced by a sub-step rather than directly.

When `spec.outputs` is omitted or null, it defaults to explicit output mode with an empty output map.

### Input resolution at runtime

When a function executes, final input values are resolved:

1. For each input declared in the spec, check whether the caller provided a value.
2. If a caller-provided value exists, use it.
3. Otherwise, use the spec's default value (which may be nil if no default was declared).

Only inputs declared in the spec are included in the resolved map. Caller-provided inputs not in the spec are silently dropped.

### Output collection (explicit mode)

When `OutputMethod` is `outputs`, the step writes its outputs to the output file as JSON lines. Each line is a JSON object with two fields:

```json
{"name": "output_name", "value": <any JSON value>}
```

The output reader reads and validates outputs:

1. Parse each non-empty line as a JSON object with `name` and `value` fields.
2. Verify every output key exists in the spec. An output not declared in the spec produces an error.
3. Verify each output's protobuf value kind matches the declared type. A mismatch produces an error.
4. For any spec-declared output not present in the file, apply the default value if one exists.
5. If a spec-declared output is missing and has no default, produce an error.

### Output collection (delegate mode)

When the output method is `delegate`, the output file contains a single JSON document (not JSON lines) representing a `StepResult` protobuf message. The runtime reads this file and returns the outputs map from the deserialized result. No per-field type validation is performed against the spec in delegate mode.

### Export collection

Exports are environment variables that a step makes available to subsequent steps at the job level. The step writes exports to the export file as JSON lines (same format as outputs: `{"name": "...", "value": ...}`). The export reader reads these lines and converts values to strings:

- Boolean values are formatted as their string representation (e.g., `"true"`, `"false"`).
- Number values are formatted as their decimal string representation.
- String values are used as-is.
- Array, struct, and null values produce an error (they cannot be converted to environment variable strings).

## Interface

### YAML syntax

```yaml
spec:
  inputs:
    greeting:
      type: string
      default: "hello"
    count:
      type: number
    verbose:
      type: boolean
      sensitive: true
    tags:
      type: array
    config:
      type: struct
  outputs:
    result:
      type: string
    items:
      type: array
      default: []
```

Delegate form:

```yaml
spec:
  inputs:
    name:
      type: string
  outputs: delegate
```

## Constraints

- Every input must have an explicit `type` declaration. Omitting `type` produces a compile error.
- Every output must have an explicit `type` declaration (in explicit mode).
- Default values must match their declared type exactly. There is no implicit type coercion.
- The `outputs` field in YAML accepts only a map of output declarations or the literal string `"delegate"`. Any other string value is a validation error.
- Output names and input names must be valid identifiers.
- Export values must be scalar types (string, number, boolean). Structured types (array, struct) and null cannot be exported as environment variables.

## Edge Cases

- **Missing required input with no default**: The input resolution returns nil for that key. The caller receives a nil value in the inputs map, which downstream code must handle.
- **Type mismatch on output**: If a step writes an output with a type that does not match the spec (e.g., writes a string for a declared number output), output reading returns an error with a message describing the mismatch.
- **Null value in output file**: A JSON line with `"value": null` produces an error because the `value` field is checked for null after parsing.
- **Missing name or value in output line**: Explicitly checked. A line missing the `"name"` key, having a null name, or having an empty name string each produce distinct errors. Same for missing or null `"value"`.
- **Unexpected output key**: An output key written by the step that is not declared in the spec produces an error instructing the user to either remove it from the step or declare it in the spec.
- **Missing spec-declared output with default**: The default value is used transparently.
- **Missing spec-declared output without default**: Produces an error instructing the user to either write the output or remove it from the spec.
- **Delegate with malformed step result**: If the output file cannot be unmarshaled as a `StepResult` protobuf message, an error is returned.
- **Empty lines in output file**: Blank lines are silently skipped during parsing.
- **Duplicate output keys**: Later lines overwrite earlier lines for the same key (standard map insertion behavior).

## Dependencies

- **expression-evaluation**: Expressions reference `inputs` and `steps.<name>.outputs` contexts, which are populated by this system.
- **schema-validation**: Input/output type declarations and identifier validation are enforced during spec compilation.
