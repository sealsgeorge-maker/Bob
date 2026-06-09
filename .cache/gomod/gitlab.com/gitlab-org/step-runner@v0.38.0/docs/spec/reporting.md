# Reporting

## Purpose

Reporting serializes step execution results to files for consumption by CI/CD systems. After a job completes, the runner writes a structured report containing the outcome of every step -- status, outputs, exported environment variables, and execution details -- so that downstream tooling can inspect what happened without re-running the job.

## Behavior

### Result construction

Step results are built incrementally during execution. As a step executes, the result builder accumulates data through setters and observer methods:

1. The builder is created with the step's loaded reference, input parameters, and function descriptor.
2. During execution, the runner calls observer methods to record data as it becomes available:
   - `ObserveEnv` captures the resolved environment variables.
   - `ObserveExecutedCmd` captures the exec result (command, working directory, exit code).
   - `ObserveOutputs` captures the step's output values.
   - `ObserveExports` captures exported environment variables.
   - `ObserveStepResult` captures a sub-step result for composite (nested) steps.
3. When execution completes, either `Build()` (success) or `BuildFailure()` (failure) is called to produce a `StepResult` protobuf message.

The observer methods follow a pass-through pattern: they accept a value and an error, store the value on the builder, and return the error unchanged. This allows them to wrap function calls inline without disrupting error propagation.

### Serialization

The `StepResultReport` writer serializes a `StepResult` protobuf message to a file in one of two formats:

1. **JSON**: Produces a JSON representation of the protobuf message following the standard protobuf-to-JSON mapping.
2. **Prototext**: Produces a human-readable text protobuf representation.

### File output

The report is written to a file with permissions `0640`. The filename is determined by:

1. If a filename was provided when constructing the report, that filename is used as-is.
2. If no filename was provided, a default is chosen based on the format:
   - JSON: `step-results.json`
   - Prototext: `step-results.txtpb`

An unsupported format value causes an error before any file I/O occurs.

## Interface

### Result message structure

```protobuf
message StepResult {
  Step step;
  SpecDefinition specDefinition;
  enum Status { unspecified; running; success; failure; cancelled; }
  Status status;
  map<string, google.protobuf.Value> outputs;
  map<string, string> exports;
  map<string, string> env;
  message ExecResult {
    repeated string command;
    string work_dir;
    int32 exit_code;
  }
  ExecResult exec_result;
  repeated StepResult sub_step_results;
}
```

### Output file format

The JSON output follows the protobuf JSON mapping (field names are camelCase, enums are strings, maps are JSON objects). The prototext output follows the canonical text format defined by the Go protobuf library.

## Constraints

- **All fields included**: Every field from `StepResult` must be populated by the builder when data is available. The builder initializes maps to empty (not nil) so that the serialized output always contains consistent structure.
- **Atomic write**: The file is written in a single write call, so the output is either fully written or not present. There is no partial-write concern from the report writer itself.
- **No append mode**: Each call to `Write` overwrites the target file. There is no accumulation across multiple writes.
- **Format validation**: Only `"json"` and `"prototext"` are supported. Any other format string produces an error.
- **File permissions**: Output files are created with mode `0640` (owner read/write, group read, others none).

## Edge Cases

- **Partial results (step cancelled mid-execution)**: The builder captures whatever data has been observed up to the point of cancellation. Fields that were never observed remain at their zero values (empty maps, no exec result). The `cancelled` status is a valid enum value, though the builder only exposes `success` and `failure` terminals -- the job lifecycle layer is responsible for setting `cancelled` on the result when context cancellation or timeout is detected (see [job-lifecycle](job-lifecycle.md)).
- **Nested step results**: Composite steps that contain sub-steps accumulate child `StepResult` messages in the `sub_step_results` field, preserving execution order. Each sub-step result is itself a complete `StepResult` with its own status, outputs, and potentially further nesting.
- **Nil sub-step results**: Nil values are silently ignored when adding sub-step results, so a failed sub-step resolution that produces no result does not corrupt the parent's result list.
- **Nil exec result**: Nil values are silently ignored when setting the exec result, so non-exec steps produce results with no `exec_result` field.
- **Empty filename with unsupported format**: If no filename is provided and the format is unsupported, the marshal error is returned before the filename default logic is reached.

## Dependencies

- **job-lifecycle**: Job completion triggers result building and report writing.
- **inputs-outputs**: Step outputs and exported environment variables flow into the result builder.
