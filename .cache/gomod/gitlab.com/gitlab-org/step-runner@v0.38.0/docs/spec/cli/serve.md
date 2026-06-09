# CLI: serve

## Purpose

Starts the step-runner gRPC server on a Unix domain socket.

## Behavior

1. **Service initialization**: Dependencies are initialized and the step runner service is created.
2. **Socket resolution**: The socket address is determined from an optional positional argument. If provided, it must be an existing directory; the socket file `step-runner.sock` is created inside it. If omitted, the default path `$TMPDIR/step-runner.sock` is used.
3. **Signal handling**: A background listener watches for `SIGTERM` and `SIGINT`. On receipt, it initiates a graceful stop on the gRPC server.
4. **Crash recovery**: The gRPC server is created with crash recovery interceptors.
5. **Serving**: The `StepRunner` gRPC service is registered and the server begins accepting connections. The command blocks until the server stops.

## Interface

### Command signature

| Command | Usage | Positional args |
|---------|-------|----------------|
| `serve` | `step-runner serve [socket-dir]` | Optional socket directory |

### Environment variables

| Variable | Description |
|----------|-------------|
| `TMPDIR` | Base directory for default socket path |

### Exit codes

A command error causes a non-zero exit code (1). No error causes exit code 0. Usage errors are silenced.

## Constraints

- **Requires a Unix domain socket**: TCP and other transports are not supported. The socket directory must exist and be a valid directory when a custom path is specified.

## Edge Cases

- **Invalid socket directory**: Both `serve` and `proxy` validate that the positional argument is an existing directory. A non-existent or non-directory path returns `invalid socket dir <path>`.
- **Empty socket directory argument**: An argument that is empty or whitespace-only returns `invalid empty socket dir`.
- **Concurrent instances on the same socket**: The second instance fails with a socket-in-use error because the address is already bound.

## Dependencies

- **grpc-api**: The `serve` command registers the `StepRunner` gRPC service and relies on the API's service implementation, panic recovery interceptors, and socket address resolution.
