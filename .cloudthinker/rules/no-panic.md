---
name: no-panic
description: Library code returns errors; `panic` is reserved for unrecoverable programming
  bugs
status: active
slug: no-panic
paths:
- '**/*'
priority: normal
source: migration
---

# Don't panic in library code

Code under `executors/`, `commands/`, `common/`, `helpers/`, `network/`, etc. must not call `panic`, `log.Fatal`, or `os.Exit`. Return an `error` and let `main` decide.

## Why

`gitlab-runner` is long-running. A panic in one job kills the worker process and every other job it was managing. An error returned up the stack lets the executor mark the one job failed and keep serving others.

## How

- Replace `panic(err)` with `return fmt.Errorf("...: %w", err)`
- Replace `log.Fatalf("…")` with returning the error from the call site
- Recover at the goroutine boundary if you spawn one: `defer func() { if r := recover(); r != nil { ... } }()`

## Allowed

- `main()` in `cmd/*` may `log.Fatal` after a top-level error
- `panic` is acceptable for "this should be unreachable" invariants — but pair it with a code comment explaining why
- Tests may use `t.Fatal` freely
