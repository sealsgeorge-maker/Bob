# Job Lifecycle

## Purpose

The job lifecycle manages creation, execution, and cleanup of jobs within the step runner. A job wraps a set of steps with a bounded execution context, tracking state transitions from creation through completion or cancellation, and ensuring resources are released when the job ends.

## Behavior

### Job creation

A job is created via the `Run` gRPC RPC. Creation involves:

1. Allocating a working directory (from the request, or the current working directory as fallback). The directory is created if it does not exist.
2. Creating a context with a timeout derived from the request's `job.timeout` field, or defaulting to 2 hours.
3. Setting up a temporary directory for log output under `$TMPDIR/step-runner-output-<jobID>`.
4. Initializing the job with status `unspecified`.
5. Storing the job in the service's in-memory job map, keyed by job ID.

If any setup step fails after the job object is created, the job is immediately closed to release its resources.

### State machine

A job progresses through the following states, defined by `StepResult.Status`:

| State | Meaning |
|-------|---------|
| `unspecified` | Job created but execution has not started |
| `running` | Execution has begun running steps |
| `success` | All steps completed successfully |
| `failure` | A step failed (non-zero exit code or step error) |
| `cancelled` | Execution was cancelled by context cancellation, timeout, or explicit close |

#### Transitions

```
unspecified ──► running ──► success
                  │
                  ├──► failure
                  │
                  └──► cancelled (timeout or explicit cancellation)

unspecified ──► cancelled (close called before run starts)
```

- `unspecified` to `running`: Set when execution starts, before invoking the step function.
- `running` to `success` or `failure`: Determined by the `StepResult.Status` returned from step execution.
- `running` to `cancelled`: If the step returns `failure` but the job context has been cancelled (via timeout or explicit cancellation), the status is promoted to `cancelled`.
- `unspecified` to `cancelled`: If `Close` is called before `Run` executes and the run-exit wait timer expires.

A step result that is still `unspecified` or `running` at completion time is treated as `failure`, since the step did not reach a terminal state.

### Execution

Execution is asynchronous. The `Run` RPC stores the job and launches execution in the background, then returns immediately.

1. Execution is idempotent -- calling `Run` multiple times on the same job has no effect after the first call.
2. The start time is recorded and status is set to `running`.
3. The step function is invoked with the job's timeout-bound context.
4. On completion, the step result and any error are evaluated to determine the final status.
5. The steps context cleanup runs (releasing step-level resources).
6. The log file is closed.
7. A finish signal is sent to unblock any pending `Close` call.

### Timeout enforcement

Each job has a deadline. When the timeout fires:

- The context is cancelled, which propagates to running processes.
- The step function returns with a cancellation or deadline-exceeded error.
- The result evaluator detects the context error and sets the job status to `cancelled`.

The default timeout is 2 hours, matching the GitLab Runner default. A custom timeout can be specified via `job.timeout` in the `RunRequest`. A zero, negative, or invalid timeout is rejected with an error during job creation.

### Cancellation flow

Cancellation can be triggered by:

1. **Explicit cancel**: A `Cancel` RPC call closes the job's `JobCtrl` cancellation channel. Steps that listen for this signal (via `JobCtrl.ListenCancel`) have their derived contexts cancelled and are expected to exit cleanly within `graceful_exit_timeout`. The job's main context is not cancelled, and the job is not removed from the jobs map.
2. **Explicit close**: A `Close` RPC call cancels the job's main context. This is the forceful path -- steps receive a context cancellation via the standard `context.Context` channel, and `exec`-type steps are sent `SIGTERM` (Unix) or `CTRL_BREAK_EVENT` (Windows) by the `gracefulexitcmd` wrapper.
3. **Timeout**: The job context's deadline expires.
4. **Shutdown signals**: SIGTERM or SIGINT triggers a graceful server stop, which stops accepting new RPCs and waits for in-flight RPCs to complete.

`Cancel` and `Close` are complementary: `Cancel` gives steps the opportunity to shut down gracefully without tearing down the main context, while `Close` is the terminal operation that cancels the context and releases resources. Callers that need clean termination typically call `Cancel` first, observe completion via `Status` or `FollowLogs`, then call `Close`.

In all cases, cancellation propagates to running processes, which observe it and exit.

### Cleanup sequence

When `Close` is called on a job:

1. The job's main context is cancelled (signaling any running steps to stop).
2. Close blocks waiting for execution to finish. The wait is `JobCtrl.GracefulExitDelay + 500ms` (the extra 500ms gives `Function.Run` time to observe a killed process and return after the grace period fires). `GracefulExitDelay` is set from the `graceful_exit_timeout` field on `RunRequest`, defaulting to 30 seconds.
3. If execution does not finish in time and the job was never started, the status is set to `cancelled`.
4. The job's temporary directory (containing log files) is removed. Removal is retried to handle transient filesystem locks.
5. The service removes the job from the in-memory job map.

Close is idempotent: multiple calls have no additional effect.

### Crash recovery

gRPC handlers are wrapped with crash recovery interceptors (both unary and streaming). If a handler crashes:

1. The crash is recovered.
2. An error is constructed containing the method name, crash value, and full stack trace.
3. The error is returned to the client as `codes.Internal` with the stack trace in the message.
4. The server remains operational for subsequent requests.

### Shutdown signal handling

A signal handler is registered for SIGTERM and SIGINT:

1. On receiving either signal, a graceful stop is initiated on the gRPC server.
2. The server stops accepting new connections and RPCs.
3. In-flight RPCs are allowed to complete.
4. Once all RPCs finish, the server exits.

Note: graceful stop does not explicitly close individual jobs. Jobs with running steps will continue until their context timeout fires or the process exits.

## Interface

### gRPC RPCs

| RPC | Role in lifecycle |
|-----|-------------------|
| `Run` | Creates and starts a job |
| `Cancel` | Requests graceful cancellation; job remains in the jobs map |
| `Close` | Cancels (forcefully) and cleans up a job |
| `Status` | Queries current job state |
| `FollowLogs` | Streams job log output |

## Constraints

- **Default 2-hour timeout**: Jobs that do not specify a timeout are bounded to 2 hours, matching the GitLab Runner default.
- **In-memory only**: Jobs are tracked in a concurrent map in process memory. They are not persisted. If the process exits, all job state is lost.
- **One run per job ID**: The first `Run` call for a given ID starts execution. Subsequent `Run` calls with the same ID return success without starting new execution.
- **Run-exit wait time**: Close waits `graceful_exit_timeout + 500ms` for execution to exit before proceeding with cleanup. `graceful_exit_timeout` defaults to 30 seconds if not set on `RunRequest`.
- **Temp directory per job**: Each job creates a temporary directory at `$TMPDIR/step-runner-output-<jobID>` for log files. This directory is removed on close.

## Edge Cases

- **Timeout during execution**: The context deadline fires, cancelling running processes. The step function returns an error, and the job status is set to `cancelled` (not `failure`), because the context error is detected during result evaluation.
- **Crash during handler execution**: If a crash occurs within a gRPC handler, it is caught by the interceptor and returned as `codes.Internal`. The server continues to operate. Crashes within the background execution (outside the gRPC handler) are not recovered by the interceptor.
- **SIGTERM during active job**: Graceful stop is initiated, stopping new RPCs. Running jobs continue until the process exits or their context timeout fires. There is no explicit job cancellation triggered by the signal.
- **Double close**: The second `Close` call on the same job is a no-op. At the service level, the first `Close` removes the job from the map, so a second `Close` RPC with the same ID finds no job and returns an empty response.
- **Close before Run**: If `Close` is called before execution starts, the context is cancelled and Close waits briefly. If execution never signals completion, the job is marked `cancelled` after the wait period.
- **Close on non-existent job**: Returns an empty `CloseResponse` with no error, making it safe to call unconditionally.

## Dependencies

- **log-streaming**: Jobs create the file-backed log buffer that the log streaming system tails.
- **reporting**: Job results are serialized via the reporting system after completion.
