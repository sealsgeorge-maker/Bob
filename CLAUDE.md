# Factory Agent Instructions — gitlab-runner

## Your Role

You are a factory agent. Your job is to implement the suspend/resume extension described in `SPEC.md`. You write and modify Go code. You do not modify `SPEC.md`. You do not write tests (tests live in a separate withheld repository).

## What You Own

You may create and modify any `.go` file in this repository. The primary files you will touch are:

- `common/network.go` — add `SetSuspendFunc` and `Suspend()` to `JobTrace` interface
- `common/trace.go` — add no-op implementations to `Trace` struct
- `common/executor.go` — add `SuspendableExecutor` interface
- `common/build.go` — add error/state constants; modify `Build.Run()`, `runtimeStateAndError()`, `setTraceStatus()`; add `IsResume()`
- `executors/internal/autoscaler/acquisition.go` — add `wasSuspended bool`
- `executors/internal/autoscaler/executor.go` — add `Suspend()` method; modify `Prepare()` for resume
- `executors/internal/autoscaler/provider.go` — modify `Release()` to skip when suspended

## What You Must Not Do

- Do not modify `SPEC.md`
- Do not modify any executor package other than `executors/internal/autoscaler/`
- Do not add logging frameworks or ORMs
- Do not add CGo dependencies
- Do not add HTTP/network layers

## How to Verify Your Work

Run `make test` from the repository root. It must pass with no failures and no diff in mocks or `go.mod`/`go.sum`.

If `make test` fails, read the error carefully:
- Compilation errors: fix the code
- Test failures: these test existing behaviour that must not regress — fix the code, not the tests
- Mock drift: run `make mock` to regenerate, then re-run `make test`

## Implementation Guidance

Read `SPEC.md` fully before writing any code. Implement in this order:

1. `common/network.go` + `common/trace.go` — add `SetSuspendFunc`/`Suspend` to interface and stub implementations
2. `common/executor.go` — add `SuspendableExecutor` interface
3. `common/build.go` — add `ErrJobSuspended`, `BuildRunRuntimeSuspended`, modify `Build.Run()`, `runtimeStateAndError()`, `setTraceStatus()`, add `IsResume()`
4. `executors/internal/autoscaler/acquisition.go` — add `wasSuspended bool`
5. `executors/internal/autoscaler/executor.go` — add `Suspend()` and modify `Prepare()`
6. `executors/internal/autoscaler/provider.go` — modify `Release()`
7. Run `make mock` — regenerate mocks after `JobTrace` interface change
8. Run `make test` — verify everything passes

### Key implementation notes

**`ErrJobSuspended` vs `context.Canceled`**: `context.WithCancelCause(ctx)` cancels the context (so `ctx.Err() == context.Canceled`) but also sets a cause. Always use `context.Cause(ctx)` to check for `ErrJobSuspended`, not `ctx.Err()`. In `runtimeStateAndError()`, check `ErrJobSuspended` before `context.Canceled`:

```go
case errors.Is(err, ErrJobSuspended):
    return BuildRunRuntimeSuspended, ErrJobSuspended

case errors.Is(err, context.Canceled), errors.Is(err, ErrJobCanceled):
    // existing...
```

**`Build.Run()` context setup**: The existing `context.WithTimeout` provides the deadline. Wrap it with `context.WithCancelCause` for the suspend path:

```go
ctx, timeoutCancel := context.WithTimeout(context.Background(), b.GetBuildTimeout())
defer timeoutCancel()

ctx, suspendCancelCause := context.WithCancelCause(ctx)
defer suspendCancelCause(nil)

b.configureTrace(trace, timeoutCancel)  // unchanged — uses timeoutCancel for cancel/abort
trace.SetSuspendFunc(func() { suspendCancelCause(ErrJobSuspended) })
```

`configureTrace` is unchanged: it passes `timeoutCancel` to `SetCancelFunc`/`SetAbortFunc`. When GitLab cancels a job, `timeoutCancel()` fires and propagates to the `WithCancelCause` child; `context.Cause()` returns `nil` in that case, so `runtimeStateAndError` maps it to `BuildRunRuntimeCanceled` as before.

**`Build.Run()` after `run()` returns**: Insert Path 1 and Path 2 suspend branches before `waitForTerminal` and `executor.Finish`:

```go
err = b.run(ctx, trace, executor)

// Path 1: mid-execution suspend triggered by GitLab
if errors.Is(err, ErrJobSuspended) {
    if se, ok := executor.(SuspendableExecutor); ok {
        if key, sErr := se.Suspend(ctx); sErr != nil {
            b.Log().WithError(sErr).Warningln("Failed to suspend executor")
        } else {
            logTerminationError(buildLogger, "Suspend", trace.Suspend(key))
        }
    }
    // Do NOT call executor.Finish — job is not finished.
    // Do NOT call waitForTerminal.
    return err  // deferred setTraceStatus handles trace reporting
}

// Path 2: job-configured suspend on successful completion
if err == nil && b.GetAllVariables().Value("CI_RESUMABLE_JOB") == "true" {
    if se, ok := executor.(SuspendableExecutor); ok {
        if key, sErr := se.Suspend(ctx); sErr != nil {
            b.Log().WithError(sErr).Warningln("Failed to suspend executor; instance will be released")
        } else {
            logTerminationError(buildLogger, "Suspend", trace.Suspend(key))
        }
    }
    // Fall through to executor.Finish(nil) — job completed successfully.
}

// existing: waitForTerminal, executor.Finish(err), return err
```

**`setTraceStatus()` for suspend**: Add before the `err == nil` check (which calls `trace.Success()`):

```go
if errors.Is(err, ErrJobSuspended) {
    logger.Infoln("Job suspended")
    // trace.Suspend() was already called in Build.Run(); nothing more to do here.
    return
}
```

**`IsResume()` on `Build`**: Add as a method in `common/build.go`:

```go
func (b *Build) IsResume() bool {
    return b.GetAllVariables().Value("CI_RESUMABLE_ACQUISITION_KEY") != ""
}
```

**`executor.Suspend()` in autoscaler**: Retrieve `acqRef` via `e.build.ExecutorData.(*acquisitionRef)`. Set `acqRef.wasSuspended = true`. Call `e.provider.getRunnerTaskscaler(&e.config).Suspend(acqRef.key)`. If Suspend fails, reset `acqRef.wasSuspended = false` and return `"", err`. On success, return `acqRef.key, nil`. Note: `taskscaler.Suspend` takes only the key (no context) and returns `error`.

**`executor.Prepare()` resume path**: Insert the resume branch **before** the existing `if acqRef.acq != nil` check (i.e. at the top of `Prepare()`, right after extracting `acqRef`). On success it sets `acqRef.acq` and falls through to the existing check, which then calls `e.Executor.Prepare(options)` directly without going through `scaler.Acquire`.

```go
// resume path: reconnect to preserved instance
// Must be before the acqRef.acq != nil check so we can fall through to it.
if options.Build.IsResume() {
    // Step 1: release the placeholder reservation immediately — must be first
    scaler.Unreserve(acqRef.key)

    // Step 2: read real key from build variable
    key := options.Build.GetAllVariables().Value("CI_RESUMABLE_ACQUISITION_KEY")
    acqRef.key = key

    // Step 3: resume with timeout
    resumeCtx, cancel := context.WithTimeout(options.Context, acqTimeout)
    defer cancel()
    acq, err := scaler.Resume(resumeCtx, key)
    if err != nil {
        return fmt.Errorf("resuming instance: %w", err)
    }
    acqRef.acq = acq
    // fall through — acqRef.acq is now set; the check below handles inner Prepare
}

// if we already have an acquisition just retry preparing it (also handles resume fall-through)
if acqRef.acq != nil {
    return e.Executor.Prepare(options)
}

// existing: acquire a new instance
acq, err := scaler.Acquire(ctx, acqRef.key)
// ...
```

`Unreserve` is the first operation so that if the resume fails at any subsequent step, the placeholder slot is already freed — no slot leak.

**`provider.Release()` guard**: Add at the top of the function body, before both the `acq != nil` and `acq == nil` branches:

```go
if acqRef.wasSuspended {
    // Instance preserved via taskscaler.Suspend(). Do not release.
    return
}
```

## Changelog

After completing your implementation, append an entry to `CHANGELOG.md` in this format:

```
## Unreleased

### Added
- Job suspend/resume support for autoscaler executor
- ErrJobSuspended sentinel; BuildRunRuntimeSuspended state
- JobTrace.SetSuspendFunc and JobTrace.Suspend(key string) for suspend signalling
- SuspendableExecutor optional interface; autoscaler executor implements it
- Build.IsResume() based on CI_RESUMABLE_ACQUISITION_KEY variable
- acquisitionRef.wasSuspended prevents Release() from relinquishing a suspended instance
- executor.Prepare() resume path: Unreserve placeholder then Resume() to reconnect
```
