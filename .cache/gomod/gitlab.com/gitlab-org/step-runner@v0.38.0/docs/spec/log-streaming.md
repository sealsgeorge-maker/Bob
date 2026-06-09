# Log Streaming

## Purpose

Log streaming provides real-time delivery of stdout and stderr output from running jobs to gRPC clients. It uses a file-backed buffer so that log data survives in-process failures and can be read from any byte offset, enabling clients to resume or replay log output.

## Behavior

### Log capture

When a job is created, a temporary log file is opened in write-only mode (permissions `0600`) inside the job's temporary directory. Both stdout and stderr from step execution are directed to this single file through a streamer. Every write is serialized to ensure data integrity, and any waiting followers are notified that new data is available.

### Log formatting

Log messages are written by the `log` package, which provides four severity levels: `debug`, `info`, `warn`, and `error`. Each message is formatted as a single line:

1. An optional ANSI color escape sequence based on severity (grey for debug, yellow for warn, red for error) or message type (green for notice messages).
2. A level prefix for warn (`WARNING: `) and error (`ERROR: `) messages. Debug and info messages have no prefix.
3. The message text.
4. Optional key-value arguments appended as ` key=value` pairs.
5. An ANSI reset sequence if a color was applied.
6. A newline terminator.

The log level is set per-context and defaults to `info` if unspecified or unparseable. Messages below the configured level are silently dropped.

### Following logs

The `FollowLogs` RPC streams log output to a client in real time:

1. The client provides a job `id` and a byte `offset`. If no job with that ID exists, a `NotFound` error is returned.
2. A second file handle is opened on the same log file in read-only mode and seeked to the requested byte offset.
3. A buffered scanner reads lines from the file. When the scanner reaches EOF and the streamer has not been stopped, the reader blocks until new data is written or the streamer is stopped.
4. Each non-empty line is sent as a `FollowLogsResponse` message containing the line bytes followed by a newline.
5. Streaming ends when:
   - The streamer is stopped (job execution finishes) and all remaining data has been read.
   - The client cancels the stream context.
   - A write to the gRPC stream fails.

### Stopping the streamer

When job execution completes (success, failure, or cancellation), the streamer is stopped, which sets a stop flag and notifies all waiting followers. The write-side file handle is then released. Followers that are blocked wake up, observe EOF combined with the stop flag, and terminate gracefully.

## Interface

### gRPC method

```protobuf
rpc FollowLogs(FollowLogsRequest) returns (stream FollowLogsResponse);
```

- **FollowLogsRequest**: `id` (string) -- the job ID; `offset` (int64) -- byte offset to start reading from.
- **FollowLogsResponse**: `data` (bytes) -- a chunk of log output (one line including its trailing newline).

### Offset semantics

The offset is a raw byte position in the log file. Offset `0` reads from the beginning. The offset is not validated against the current file size; if it is beyond the end of the file, the follower blocks until enough data is written to reach that position (or the streamer stops, in which case the stream ends with no data).

## Constraints

- **File-based storage**: Log data is always written to a file on disk, never held solely in memory. This bounds memory usage regardless of log volume.
- **Single merged stream**: stdout and stderr are interleaved into one log file. There is no way to distinguish between them in the streamed output.
- **ANSI codes preserved**: Color and formatting escape sequences are included in the streamed output as-is. Clients are responsible for interpreting or stripping them.
- **Serialized writes**: All writes to the log file are serialized. This ensures data integrity but means concurrent writers (stdout and stderr from the same job) take turns.
- **Line-oriented delivery**: The scanner splits on newlines, so each gRPC message contains exactly one complete line. Partial lines are buffered until a newline is written.
- **No persistent storage**: Log files are deleted when the job is closed via the `Close` RPC.

## Edge Cases

- **Following a completed job**: If the job has already finished when `FollowLogs` is called, the streamer's stop flag is set. The follower reads all available data from the file and terminates. No blocking occurs.
- **Offset beyond file end**: The follower blocks at EOF waiting for data. If the streamer is already stopped, the follow returns immediately with no data sent.
- **Concurrent followers**: Multiple clients can follow the same job simultaneously. Each opens an independent read-only file handle with its own seek position. The condition variable broadcasts to all waiters.
- **Concurrent writers**: Both stdout and stderr write to the same streamer. Writes are serialized, preventing interleaved bytes within a single write call.
- **Empty lines**: Lines that scan as empty (zero bytes) are skipped and not sent to the client.
- **Job closed while following**: If `Close` is called on a job while a client is following, the streamer is stopped and the underlying file may be removed. The follower receives remaining buffered data and then terminates.
- **Context cancellation during block**: If the client's context is cancelled while the follower is waiting for new data, the condition variable check detects the cancelled context and returns the context error.

## Dependencies

- **grpc-api**: `FollowLogs` is one of the four RPCs on the `StepRunner` gRPC service.
- **job-lifecycle**: Job creation sets up the log file; job completion stops the streamer; job close deletes the log file.
