# gRPC API

## Purpose

The gRPC API is the service interface for executing and managing function runs within the step runner. It exposes RPCs for starting jobs, following their log output, querying their status, and cleaning up resources. Clients connect over a Unix domain socket.

## Behavior

### Service overview

The `StepRunner` service provides five RPCs: `Run`, `Cancel`, `Close`, `FollowLogs`, and `Status`. Each job is identified by a unique string ID (typically a CI job ID). Jobs are stored in an in-memory concurrent map keyed by this ID.

### Run

`Run` starts asynchronous execution of a set of steps.

1. **Duplicate check**: If a job with the given `id` already exists, the RPC returns an empty `RunResponse` immediately (idempotent). No error is returned and no new execution starts.
2. **Step parsing**: The `steps` field (a string containing YAML) is parsed into a spec and definition. If parsing or compilation fails, the RPC returns an error.
3. **Working directory resolution**: `work_dir` from the request is used, unless `job.build_dir` is set, in which case that takes precedence.
4. **Job timeout**: If `job.timeout` is provided and valid, it is used. If absent, a default of 2 hours applies, matching the default set by runner. A negative or zero duration returns an error.
5. **Graceful exit timeout**: If `graceful_exit_timeout` is provided and valid, it is used to configure how long a step has to exit after receiving a cancellation signal before being force-killed. If absent, a default of 30 seconds applies. A negative or zero duration returns an error.
6. **Variable preparation**: Job variables are materialized. Variables marked as `file` are written to temporary files.
7. **Environment construction**: A global environment is built by layering the service environment, job variables, and request-level `env` map.
8. **Asynchronous execution**: The job is stored in the jobs map and execution starts in the background. The RPC returns an empty `RunResponse` without waiting for completion.
9. **Cleanup on error**: If any step between job creation and execution start fails, the job is closed and its resources are released before the error is returned.

#### Job state transitions during Run

- Initial state: `unspecified`
- When execution starts: `running`
- On successful completion: `success`
- On non-zero exit code or step failure: `failure`
- On context cancellation or timeout: `cancelled`

### Cancel

`Cancel` requests graceful cancellation of a running job without removing it.

1. If no job exists with the given `id`, the RPC returns an empty `CancelResponse` immediately. No error is returned.
2. The job's `JobCtrl` cancellation channel is closed. Steps observing the channel (via `JobCtrl.ListenCancel`) see their derived context cancelled and are expected to exit within `graceful_exit_timeout`.
3. The RPC returns immediately. It does not wait for the job to finish; callers should observe completion via `Status` or `FollowLogs`.
4. The job remains in the jobs map until `Close` is called. Its status transitions to `cancelled` once execution exits.
5. Cancel is idempotent -- the underlying `JobCtrl` signal is a `sync.Once`-guarded channel close, so repeated calls have no additional effect.

### Close

`Close` cancels a running job and releases its resources.

1. If no job exists with the given `id`, the RPC returns an empty `CloseResponse` immediately. No error is returned.
2. The job's context is cancelled, which signals running steps to stop via `context.Context`.
3. The RPC blocks briefly waiting for execution to finish. The wait is `graceful_exit_timeout + 500ms` (the extra 500ms gives `Function.Run` time to observe a killed process and return after the timeout fires).
4. If execution does not finish in time and the job was never started (`unspecified` status), the status is set to `cancelled`.
5. Temporary directories and log files are removed.
6. The job is removed from the jobs map.
7. Close is idempotent -- calling it multiple times on the same job (before removal) has no additional effect.

### FollowLogs

`FollowLogs` is a server-streaming RPC that tails a job's log output.

1. If no job exists with the given `id`, the RPC returns a `NotFound` error.
2. The `offset` field specifies the byte offset in the log stream to start reading from.
3. Log data is streamed as `FollowLogsResponse` messages, each containing a `bytes data` payload.
4. The stream blocks when no new data is available, resuming when more is written.
5. The stream ends when the job finishes execution and all log data has been sent.
6. If the client cancels the stream context, following stops.

### Status

`Status` returns the current state of one or all jobs.

1. **Single job**: If `id` is non-empty, the RPC returns the status of that specific job. If the job does not exist, a `NotFound` error is returned.
2. **All jobs**: If `id` is empty, the RPC iterates over all tracked jobs and returns their statuses.
3. Each `Status` message contains: `id`, `status` (the step result status enum), `message` (error text, deprecated), `error` (structured `StatusError` with `message` and `kind`), `start_time`, and `end_time`. Times are only populated after the job has started or finished, respectively. The `error` field is only populated when the job has an error.

## Interface

### Protobuf service definition

```protobuf
service StepRunner {
  rpc Run(RunRequest) returns (RunResponse);
  rpc Cancel(CancelRequest) returns (CancelResponse);
  rpc Close(CloseRequest) returns (CloseResponse);
  rpc FollowLogs(FollowLogsRequest) returns (stream FollowLogsResponse);
  rpc Status(StatusRequest) returns (StatusResponse);
}
```

### Request and response messages

| RPC | Request fields | Response fields |
|-----|---------------|-----------------|
| Run | `id`, `work_dir`, `env` (map), `job` (Job), `steps` (YAML string), `graceful_exit_timeout` (Duration) | (empty) |
| Cancel | `id` | (empty) |
| Close | `id` | (empty) |
| FollowLogs | `id`, `offset` (int64) | `data` (bytes), streamed |
| Status | `id` (optional) | `jobs` (repeated Status) |

### Key data model types

- **Job**: `variables` (repeated Variable), `build_dir`, `timeout` (Duration)
- **Variable**: `key`, `value`, `file` (bool), `masked` (bool)
- **Status**: `id`, `message` (deprecated), `status` (StepResult.Status), `start_time`, `end_time`, `error` (StatusError)
- **StatusError**: `message`, `kind` (ErrorKind)
- **ErrorKind**: `unknown`, `step_failure`, `internal`, `cancelled`
- **StepResult.Status**: `unspecified`, `running`, `success`, `failure`, `cancelled`

### gRPC status codes

These codes apply to request-processing errors, not job execution outcomes. Job outcomes are reported through the `Status` response's `StatusError` field.

| Code | Condition |
|------|-----------|
| `OK` | Successful operation |
| `NotFound` | Job ID does not exist (FollowLogs, Status with specific ID) |
| `Internal` | Panic recovered by interceptor |
| `InvalidArgument` | (implicit) Malformed request fields such as invalid timeout |

### Transport

The server listens on a Unix domain socket. The default path is `$TMPDIR/step-runner.sock`. A custom directory can be provided, in which case the socket is created at `<dir>/step-runner.sock`. The directory must exist and be a valid directory.

## Constraints

- **Unix socket transport only**: The server does not support TCP or other network transports.
- **Job ID uniqueness**: Each job ID must be unique within the lifetime of the server process. A duplicate `Run` call with an existing ID is silently ignored (returns success without starting a new job).
- **Crash recovery**: Unary and streaming RPCs are wrapped with crash recovery interceptors. A crash in any handler is caught and returned as `codes.Internal` with the stack trace in the error message.
- **Concurrent access**: The jobs map is thread-safe. Multiple RPCs can safely operate on different jobs simultaneously. Operations on the same job are serialized to prevent data races.
- **Job timeout**: Defaults to 2 hours if not specified. Must be a positive duration if provided.
- **Close does not require prior Run**: Closing a non-existent job ID returns success. Closing a job that was created but never ran (e.g., due to a race) sets its status to `cancelled`.
- **Cancel vs Close**: `Cancel` is a cooperative, graceful signal that leaves the job in the jobs map; steps are given `graceful_exit_timeout` to exit cleanly. `Close` is the terminal operation: it cancels the job context, waits briefly, and always removes the job. Typical use is `Cancel` first (to allow clean exit), then `Close` once the client has observed completion.
- **Graceful exit timeout**: Defaults to 30 seconds if omitted. Must be a positive duration if provided. This bounds how long a cancelled step has to exit cleanly before being force-killed, and also bounds the time `Close` will wait for execution to finish.
- **Job outcomes in status**: Job execution outcomes (failures, cancellations, panics) are reported through the Status response's structured error field, not as gRPC errors. gRPC errors indicate infrastructure or request-processing failures.

## Edge Cases

- **Duplicate job IDs**: A `Run` request with an ID that already exists returns an empty success response without starting new execution. The original job continues unaffected.
- **Close on non-existent job**: Returns an empty `CloseResponse` with no error. This makes Close safe to call unconditionally during cleanup.
- **FollowLogs on completed job**: If the job has finished, the stream delivers any remaining buffered log data and then ends. The log file is available until `Close` is called.
- **FollowLogs on non-existent job**: Returns `NotFound`.
- **Status on non-existent job**: Returns `NotFound` when a specific ID is requested. Returns an empty list when no ID is specified and no jobs exist.
- **Concurrent Run and Close**: Close cancels the job context. The background execution observes the cancellation and records the job as `cancelled`. Close blocks briefly to allow execution to finish before cleaning up resources.
- **Cancel on non-existent job**: Returns an empty `CancelResponse` with no error, making it safe to call unconditionally.
- **Cancel followed by Close**: Cancel signals graceful cancellation and returns immediately. A subsequent Close cancels the job's context (forceful) and cleans up resources. If the step exited cleanly in response to Cancel, Close's wait returns quickly.
- **Crash in handler**: Recovered by interceptors and returned as `codes.Internal`. The server remains operational for subsequent requests.
- **Job timeout expiry**: The job context deadline fires, causing running exec processes to receive cancellation. The job status transitions to `cancelled`.

## Dependencies

- **job-lifecycle**: Job creation, state transitions, and cleanup are managed by the internal jobs package.
- **log-streaming**: Log following uses a file-based streamer that supports concurrent writes and tailing reads.
