# gitlab-runner: Suspend/Resume Extension — Specification

## Overview

This specification extends gitlab-runner to support **job suspension**: the ability to pause or complete a job while preserving the underlying executor instance, and later resume execution on the same instance in a subsequent pipeline run.

Two suspension paths are defined:

- **Path 1 — GitLab-initiated**: GitLab signals mid-execution suspension via the trace update mechanism (analogous to `cancel_requested`). The job is interrupted at the current stage boundary.
- **Path 2 — Job-configured**: The job opts in via `CI_RESUMABLE_JOB=true`. After the job completes **successfully**, the runner suspends the instance instead of releasing it.

Both paths share the same resume logic: the acquisition key is round-tripped through GitLab and injected into the next job as `CI_RESUMABLE_ACQUISITION_KEY`.

The implementation is confined to the autoscaler executor path. Other executor types (shell, Docker, Kubernetes) are unaffected.

---

## Background: Existing Architecture

**`Build.Run(config, trace)`** (`common/build.go`): top-level entry point. Creates a timeout context, calls `configureTrace` to install cancel/abort callbacks on the trace, prepares the executor via `executeBuildSection`, calls `run()` for script execution, calls `executor.Finish(err)`, and reports final status via the deferred `setTraceStatus(trace, err)`.

**`Build.run(ctx, trace, executor)`**: runs `executeScript` in a goroutine. Selects on `ctx.Done()`, `b.SystemInterrupt`, `buildFinish`, `buildPanic`. On `ctx.Done()`, calls `b.handleError(context.Cause(ctx))` which maps the cause to a `BuildRuntimeState` via `runtimeStateAndError()`.

**`JobTrace` interface** (`common/network.go`): `Success() error`, `Fail(err, failureData) error`, `Finish()`, `SetCancelFunc(CancelFunc)`, `SetAbortFunc(CancelFunc)`, `Cancel() bool`, `Abort() bool`. The trace is the bidirectional channel between the runner and GitLab for a specific job. When GitLab sends `cancel_requested: true` in the trace update response, the installed `cancelFn` is called.

**`configureTrace(trace, cancel)`** (`common/build.go`): installs `cancel` as both the cancel func and abort func on the trace.

**Autoscaler executor lifecycle** (`executors/internal/autoscaler/`):
- `provider.Acquire(config)` — called in `commands/multi.go` **before** the job is received from GitLab. Generates a random UUID key, calls `scaler.Reserve(key)`, returns `acquisitionRef{key: key, acq: nil}` as `ExecutorData`.
- `executor.Prepare(options)` — called inside `Build.Run()` via `retryCreateExecutor`. If `acqRef.acq == nil`, calls `scaler.Acquire(ctx, key)` which blocks until the instance is ready.
- `provider.Release(config, data)` — called in `commands/multi.go` as a defer after the build finishes. Calls `scaler.Release(key)` if acquired, or `scaler.Unreserve(key)` if only reserved.

---

## New Contract: Suspend/Resume

### 1. New error and state

Add to `common/build.go`:

```go
// ErrJobSuspended is the context cause when a job is intentionally suspended
// mid-execution (Path 1). It is not a failure — setTraceStatus maps it to
// trace.Suspend(), not trace.Fail().
var ErrJobSuspended = errors.New("job suspended")
```

Add to the `BuildRuntimeState` constants:

```go
BuildRunRuntimeSuspended BuildRuntimeState = "suspended"
```

### 2. `JobTrace` interface additions

Add to `JobTrace` in `common/network.go`:

```go
// SetSuspendFunc installs a callback that the trace calls when GitLab signals
// that this job should be suspended (Path 1). The callback cancels the build
// context with ErrJobSuspended as the cause.
SetSuspendFunc(fn func())

// Suspend reports to GitLab that the job has been suspended and delivers the
// acquisition key so GitLab can inject it into the next job run as
// CI_RESUMABLE_ACQUISITION_KEY. Analogous to Success() for normal completion.
// Note: requires GitLab API support; the base implementation is a no-op.
Suspend(key string) error
```

Add no-op implementations of both methods to `common/trace.go`'s `Trace` struct. Run `make mock` to regenerate `common/mocks.go`.

### 3. `SuspendableExecutor` optional interface

Add to `common/executor.go`:

```go
// SuspendableExecutor is an optional interface implemented by executors that
// can suspend their underlying job environment without releasing it.
type SuspendableExecutor interface {
    // Suspend calls taskscaler.Suspend for this acquisition, preventing
    // provider.Release from relinquishing the instance.
    // Returns the acquisition key so the caller can report it to GitLab.
    Suspend(ctx context.Context) (key string, err error)
}
```

The autoscaler `executor` implements this interface (§9).

### 4. `Build.Run()` changes

#### Context setup (Path 1)

Wrap the timeout context with `context.WithCancelCause` so the suspend func can carry `ErrJobSuspended` as the cause:

```go
ctx, timeoutCancel := context.WithTimeout(context.Background(), b.GetBuildTimeout())
defer timeoutCancel()

ctx, suspendCancelCause := context.WithCancelCause(ctx)
defer suspendCancelCause(nil)

b.configureTrace(trace, timeoutCancel)  // unchanged — cancel/abort use timeoutCancel
trace.SetSuspendFunc(func() { suspendCancelCause(ErrJobSuspended) })
```

`configureTrace` is unchanged: it passes `timeoutCancel` (not `suspendCancelCause`) to `SetCancelFunc`/`SetAbortFunc`. When GitLab cancels a job, `timeoutCancel()` fires, the parent context is cancelled, and this propagates to the `WithCancelCause` child. `context.Cause()` returns `nil` in that case, so `runtimeStateAndError` maps it to `BuildRunRuntimeCanceled` as before. The suspend and cancel paths remain independent.

#### After `run()` returns

Insert two new branches between `run()` and the existing `waitForTerminal` / `executor.Finish` / `return`:

```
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

For Path 2 on suspend failure, the instance is released normally (the defer in `commands/multi.go` calls `provider.Release`, which calls `scaler.Release` since `wasSuspended` was not set).

#### `setTraceStatus()` addition

Add before the `err == nil` check:

```go
if errors.Is(err, ErrJobSuspended) {
    logger.Infoln("Job suspended")
    // trace.Suspend() was already called in Build.Run(); nothing more to do here.
    return
}
```

### 5. `Build.run()` changes

Add to `runtimeStateAndError()`, **before** the `context.Canceled` case:

```go
case errors.Is(err, ErrJobSuspended):
    return BuildRunRuntimeSuspended, ErrJobSuspended
```

Must precede `context.Canceled` because `context.WithCancelCause` also sets `ctx.Err() == context.Canceled`; `context.Cause(ctx)` is what distinguishes the two.

No other changes to `run()`.

### 6. `SuspendableExecutor.Suspend()` — autoscaler implementation

`executor.Suspend()` in `executors/internal/autoscaler/executor.go`:

```
1. Retrieve acqRef from e.build.ExecutorData.(*acquisitionRef)
2. Set acqRef.wasSuspended = true
3. Call e.provider.getRunnerTaskscaler(&e.config).Suspend(acqRef.key)
4. If error: set acqRef.wasSuspended = false, return "", err
5. Return acqRef.key, nil
```

The returned key is what `Build.Run()` passes to `trace.Suspend(key)`, which delivers it to GitLab.

### 7. `executor.Prepare()` — resume path

Add at the top of `executor.Prepare()`, after extracting `acqRef` but before the existing `acqRef.acq != nil` check:

```
If CI_RESUMABLE_ACQUISITION_KEY variable is non-empty:

1. Release the placeholder reservation immediately:
   scaler.Unreserve(acqRef.key)

2. Read the real key:
   key = options.Build.GetAllVariables().Value("CI_RESUMABLE_ACQUISITION_KEY")

3. Update acqRef:
   acqRef.key = key

4. Resume with timeout (same acqTimeout logic as existing Acquire path):
   resumeCtx, cancel = context.WithTimeout(options.Context, acqTimeout)
   defer cancel()
   acq, err = scaler.Resume(resumeCtx, key)
   If err: return fmt.Errorf("resuming instance: %w", err)

5. Set acqRef.acq = acq

6. Fall through to e.Executor.Prepare(options).
   Since acqRef.acq is now set, the existing `if acqRef.acq != nil` branch
   skips scaler.Acquire and proceeds directly to the inner Prepare.
```

Note: `Unreserve` is called first (step 1), before any fallible operation. If the resume fails at step 4, the placeholder is already released — no slot leak.

`IsResume()` convenience method on `Build`:

```go
func (b *Build) IsResume() bool {
    return b.GetAllVariables().Value("CI_RESUMABLE_ACQUISITION_KEY") != ""
}
```

### 8. `provider.Release()` — skip when suspended

```go
func (p *provider) Release(config *common.RunnerConfig, data common.ExecutorData) {
    acqRef, ok := data.(*acquisitionRef)
    if !ok {
        return
    }

    if acqRef.wasSuspended {
        // Instance preserved via taskscaler.Suspend(). Do not release.
        return
    }

    if acqRef.acq != nil {
        p.getRunnerTaskscaler(config).Release(acqRef.key)
        acqRef.acq = nil
        return
    }

    p.getRunnerTaskscaler(config).Unreserve(acqRef.key)
}
```

### 9. `acquisitionRef` addition

```go
type acquisitionRef struct {
    // existing fields...
    wasSuspended bool  // set by executor.Suspend(); prevents provider.Release()
                       // from calling scaler.Release(), preserving the instance.
}
```

---

## Placeholder reservation note

`provider.Acquire(config)` is called in `commands/multi.go` before the job arrives from GitLab, so it always calls `scaler.Reserve(newKey)` without knowing the job is a resume. On the resume path, `executor.Prepare()` immediately calls `scaler.Unreserve(newKey)` before doing anything else.

An alternative would be to flip the ordering in `commands/multi.go` for resume jobs — request the job first, then skip `scaler.Reserve` entirely. This avoids the temporary placeholder. However, the existing ordering provides backpressure: the runner confirms it has capacity before claiming a job from GitLab. Changing this ordering risks accepting a job the runner cannot run. For resume jobs, the meaningful backpressure is the runner-level concurrent limit check (`buildsHelper.acquireRequest`), which runs before `provider.Acquire` and is unaffected. The `scaler.Reserve` call provides no additional protection for resumes — the taskscaler capacity slot is already allocated to the suspended acquisition. The temporary placeholder reservation is therefore an acceptable trade-off to avoid modifying a carefully sequenced part of the job dispatch loop.

---

## Formal Properties

**P1 — Path 1 suspend signal reaches the runner**
When `trace.SetSuspendFunc(fn)` is installed and `fn()` is invoked, `context.Cause(ctx)` in `run()` returns `ErrJobSuspended`.

**P2 — Path 1 sets suspended state**
When `fn()` is invoked, `Build.run()` returns `ErrJobSuspended` and `b.currentState` is `BuildRunRuntimeSuspended`.

**P3 — ErrJobSuspended precedes context.Canceled**
In `runtimeStateAndError()`, the `errors.Is(err, ErrJobSuspended)` case is checked before `errors.Is(err, context.Canceled)`.

**P4 — executor.Finish not called on Path 1 suspend**
When `Build.Run()` detects `ErrJobSuspended`, `executor.Finish()` is not called.

**P5 — executor.Suspend called on both paths**
When either suspend path triggers, `executor.Suspend()` is called on the executor if it implements `SuspendableExecutor`.

**P6 — trace.Suspend receives the acquisition key**
`trace.Suspend(key)` is called with the `acqRef.key` returned by `executor.Suspend()`, allowing GitLab to inject it as `CI_RESUMABLE_ACQUISITION_KEY` in the next job.

**P7 — provider.Release skips release when suspended**
After `executor.Suspend()` sets `acqRef.wasSuspended = true`, the deferred `provider.Release()` does not call `scaler.Release(key)` or `scaler.Unreserve(key)`.

**P8 — scaler.Suspend called exactly once per suspend**
`executor.Suspend()` calls `taskscaler.Suspend(acqRef.key)` exactly once. If it fails, `wasSuspended` is not set and `provider.Release()` releases normally.

**P9 — Path 2 suspends only on success**
When `CI_RESUMABLE_JOB=true`, `executor.Suspend()` is called only when `run()` returns `nil`. On any failure, the instance is released normally.

**P10 — Placeholder released before resume**
On the resume path, `scaler.Unreserve(placeholderKey)` is the first operation, before any fallible call. No slot leak on resume failure.

**P11 — Resume uses the key from CI_RESUMABLE_ACQUISITION_KEY**
`executor.Prepare()` calls `scaler.Resume(ctx, key)` where `key` is read from `CI_RESUMABLE_ACQUISITION_KEY`. The placeholder key from `provider.Acquire()` is discarded.

**P12 — Resume blocks until instance ready**
`executor.Prepare()` does not return until `scaler.Resume()` returns, which blocks until the instance is running and ready (per taskscaler spec §6).

**P13 — Resume failure returns error**
If `scaler.Resume()` returns an error, `executor.Prepare()` returns that error and the job fails normally.

**P14 — Non-resumable builds unaffected**
When `CI_RESUMABLE_ACQUISITION_KEY` is empty and `CI_RESUMABLE_JOB` is not `"true"`, `executor.Prepare()` and `Build.Run()` follow the existing code paths unchanged.

**P15 — Path 1 and Path 2 do not conflict**
A job with both `CI_RESUMABLE_JOB=true` and `CI_RESUMABLE_ACQUISITION_KEY` set follows the resume path in `executor.Prepare()` (Path 2 detection via `CI_RESUMABLE_ACQUISITION_KEY`). After successful completion, it suspends again (Path 2 post-execution check), preserving the instance for the following run.

---

## Out of Scope

- **GitLab Rails API changes**: how GitLab populates `CI_RESUMABLE_ACQUISITION_KEY` in the next job's variables, how it sends `suspend_requested: true` in the trace update, and how it stores the acquisition key — these are GitLab Rails concerns. For the spike, these can be triggered via test hooks.
- **Cross-runner resume**: `CI_RESUMABLE_ACQUISITION_KEY` is only meaningful to the runner that suspended the job. If GitLab assigns the resume to a different runner, `scaler.Resume()` will return `ErrAcquisitionNotFound`.
- **Non-autoscaler executors**: shell, Docker, Kubernetes executors do not implement `SuspendableExecutor`. `SetSuspendFunc` is installed but never triggers a meaningful suspend.

---

## Files to Modify

| File | Change |
|---|---|
| `common/network.go` | Add `SetSuspendFunc(fn func())` and `Suspend(key string) error` to `JobTrace` interface |
| `common/trace.go` | Add no-op implementations of `SetSuspendFunc` and `Suspend` on `Trace` struct |
| `common/executor.go` | Add `SuspendableExecutor` optional interface |
| `common/build.go` | Add `ErrJobSuspended`, `BuildRunRuntimeSuspended`; modify `Build.Run()` (context setup, Path 1 and Path 2 suspend branches); modify `runtimeStateAndError()`; modify `setTraceStatus()`; add `IsResume()` |
| `executors/internal/autoscaler/acquisition.go` | Add `wasSuspended bool` to `acquisitionRef` |
| `executors/internal/autoscaler/executor.go` | Add `Suspend(ctx) (string, error)` method; add resume branch to `Prepare()` |
| `executors/internal/autoscaler/provider.go` | Modify `Release()` to skip when `wasSuspended` |

Run `make mock` after modifying the `JobTrace` interface.

No changes to `commands/multi.go`, `commands/single.go`, `common/spec/spec.go`, or other executor packages.
