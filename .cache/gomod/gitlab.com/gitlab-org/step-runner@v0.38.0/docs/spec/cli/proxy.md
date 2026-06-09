# CLI: proxy

## Purpose

Tunnels gRPC requests and responses between stdin/stdout and a Unix domain socket.

## Behavior

1. **Socket resolution**: Same as `serve` -- the optional positional argument specifies a directory containing the socket, defaulting to `$TMPDIR/step-runner.sock`.
2. **Connection**: Dials the Unix socket.
3. **Proxying**: Bidirectionally copies data between stdin/stdout and the socket connection.

## Interface

### Command signature

| Command | Usage | Positional args |
|---------|-------|----------------|
| `proxy` | `step-runner proxy [socket-dir]` | Optional socket directory |

### Environment variables

| Variable | Description |
|----------|-------------|
| `TMPDIR` | Base directory for default socket path |

### Exit codes

A command error causes a non-zero exit code (1). No error causes exit code 0. Usage errors are silenced.

## Constraints

- **Requires a running `serve` instance**: The proxy dials the Unix socket and fails immediately if no server is listening.

## Edge Cases

- **Invalid socket directory**: The positional argument must be an existing directory. A non-existent or non-directory path returns `invalid socket dir <path>`.
- **Empty socket directory argument**: An argument that is empty or whitespace-only returns `invalid empty socket dir`.
- **No running server**: Dialing the socket returns a connection-refused error immediately.

## Dependencies

- **grpc-api**: The `proxy` command relies on the socket address resolution shared with `serve`.
