# Panic Recovery

## Purpose

Panic recovery prevents crashes in step execution from bringing down the step runner process. When
a step function panics during job execution, the panic is caught, the job is marked as failed, and
the status carries a structured error with kind "internal" so the client can distinguish
infrastructure failures from step failures.

## Behavior

### Recovery layers

There are two independent recovery layers, each guarding a different boundary:

1. **Job execution recovery**: Wraps the step function call during job execution. If the step
   function panics, the panic is recovered, the error is captured as an internal error
   (infrastructure fault), and the job transitions to the failure state.

2. **gRPC handler recovery**: Wraps every gRPC handler via interceptors. If a handler itself panics
   (outside of job execution), the panic is recovered and returned as an error. This layer is a
   safety net for bugs in service code.

### Job execution recovery via function wrapping

Panic recovery for job execution is implemented as a decorator around the step function, not as
logic within the job itself. The decorator wraps a function and exposes the same interface, adding
only panic recovery behavior.

#### Wrapping

Before a job executes a step function, the function is wrapped in a panic-safe decorator. The
decorator:

1. Calls the inner function's run method.
2. If the inner function returns normally, the decorator returns the result and error unchanged.
3. If the inner function panics, the decorator recovers the panic and:
   - Captures the panic value and a stack trace at the point of recovery.
   - Returns a failure result and an internal error that carries the panic value and stack trace.

The job receives the error through the normal return path and processes it like any other step
execution error. It does not need special handling for panics.

#### Error reporting

Job execution outcomes — including panics — are reported through the job status response, not as
gRPC errors. The job maps the error type to a structured error kind: internal errors become
"internal", context cancellations become "cancelled", and other errors become "step_failure". The
client reads the status to learn the outcome.

### Builtin step function recovery

Builtin step functions (compiled-in functions that run in-process) have a separate recovery
boundary. When a builtin function panics, the panic is recovered and wrapped as a standard error
(not an internal error), since the fault is in client-supplied code rather than infrastructure.

## Interface

### Internal error type

Infrastructure faults are represented by wrapping an error with an internal error marker. The
marker carries no gRPC knowledge — it identifies the error as an infrastructure fault. It supports:

- **New**: Creates an internal error from a format string and arguments.

### Structured job error (proto)

The job status response carries a structured error with a kind field:

| ErrorKind | Meaning |
|-----------|---------|
| unknown | Unclassified error |
| step_failure | A step failed (non-zero exit, step error) |
| internal | Infrastructure fault (panic, bug) |
| cancelled | Job was cancelled or timed out |

The client checks the error kind to distinguish infrastructure failures from step failures without
parsing error message strings.

## Constraints

- The decorator does not modify the function interface.
- Stack traces are included in the error message for infrastructure errors.
- The job does not distinguish panics from other errors in its state machine. A panic produces a
  failure status like any other step error. The error kind is set based on the error type.
- Each recovery layer is independent.
- Domain error types carry no gRPC knowledge.
- Job execution outcomes are reported via the status response, not as gRPC errors.

## Edge Cases

- Panic with nil value: recovered like any other panic.
- Panic after partial result: side effects remain, job result is failure.
- Double panic: runtime terminates the process. Recovery handlers are minimal to avoid this.
- Non-panic error from wrapped function: passed through unchanged.

## Dependencies

- job-lifecycle: The job stores the error and maps it to a structured error kind in the status.
- grpc-api: The service layer translates request-processing errors to gRPC status codes.
