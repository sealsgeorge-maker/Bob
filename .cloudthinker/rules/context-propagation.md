---
name: context-propagation
description: Pass `context.Context` as the first arg to any function that does I/O,
  and honour its cancellation
status: active
slug: context-propagation
paths:
- '**/*'
priority: normal
source: migration
---

# Propagate `context.Context`

Any function that does network I/O, disk I/O, exec, or a long-running computation must accept `ctx context.Context` as its first parameter and pass it through. Do not store contexts in structs. Do not use `context.Background()` inside library code.

## Why

The runner needs to cancel jobs cleanly when a user aborts or a timeout fires. A function that ignores the caller's context silently runs to completion even when the orchestrator wants it stopped, which leaks processes and holds runner slots.

## How

- Signature: `func DoThing(ctx context.Context, args ...) (..., error)`
- For exec: `exec.CommandContext(ctx, name, args...)` instead of `exec.Command`
- For HTTP: build the request with `http.NewRequestWithContext(ctx, ...)`
- For waits: `select { case <-ctx.Done(): return ctx.Err(); case ... }`

## Skip

- Pure functions (no I/O, no sleeps, no goroutines)
- Constructors that only assemble structs
- Test setup helpers
