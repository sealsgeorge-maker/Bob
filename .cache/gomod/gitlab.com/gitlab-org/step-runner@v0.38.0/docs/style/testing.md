# Step Runner Test Style Guide

## Overview

This guide documents testing conventions for the step-runner codebase. Following these patterns keeps tests consistent, readable, and maintainable.

---

## Testify

Use `github.com/stretchr/testify` exclusively. Do not use `t.Error`, `t.Fatal`, or `t.Log` directly.

### require vs assert

The distinction between `require` and `assert` is meaningful and must be applied consistently:

- **`require`** stops the test immediately on failure. Use it for preconditions, setup steps, and any assertion where subsequent lines would panic or produce misleading output if it failed.
- **`assert`** continues the test on failure, collecting multiple failures. Use it for the actual behavioural assertions under test where independent checks can all run meaningfully.

A common pattern is `require` for structure and `assert` for values:
```go
require.NoError(t, err)
require.Len(t, result.SubStepResults, 2)
assert.Equal(t, "foo", result.SubStepResults[0].Outputs["name"].GetStringValue())
assert.Equal(t, "bar", result.SubStepResults[1].Outputs["name"].GetStringValue())
```

### Preferred assertion functions

Use the most specific matcher available. Dedicated matchers produce far more useful failure messages than wrapping a boolean expression in `assert.True`.

| Situation | Use |
|---|---|
| Checking err is nil | `require.NoError(t, err)` |
| Checking err is not nil | `require.Error(t, err)` |
| Checking error message | `require.ErrorContains(t, err, "substring")` |
| Checking file exists | `require.FileExists(t, path)` |
| Checking file absent | `require.NoFileExists(t, path)` |
| Checking pointer identity | `require.Same(t, a, b)` |
| Checking substring or membership | `assert.Contains(t, haystack, needle)` |
| Checking async conditions | `require.Eventually(t, condition, timeout, interval, "format", args...)` |

Avoid:
```go
// bad - opaque failure message
assert.True(t, strings.Contains(logs, "Running step"))

// good
assert.Contains(t, logs, "Running step")
```
```go
// bad
assert.Nil(t, err)

// good
assert.NoError(t, err)
```

---

## File Naming

Name test files after the source file: `resolver.go` → `resolver_test.go`. Do not name them after the feature being tested.

---

## Test Structure

### Use t.Run for multiple scenarios

When a test function contains multiple scenarios, each one lives in a `t.Run` block. This produces meaningful failure output and allows filtering with `-run`. A test function with a single scenario does not need a `t.Run` wrapper — the function name itself is sufficient.
```go
func TestFoo(t *testing.T) {
    t.Run("returns error when input is missing", func(t *testing.T) {
        // ...
    })

    t.Run("succeeds with valid input", func(t *testing.T) {
        // ...
    })
}
```

### Table-driven tests

Use table-driven tests for any function with multiple input/output combinations. Include error cases in the same table as happy path cases.

Use `map[string]struct` when order does not matter and the map key serves as the test name:
```go
tests := map[string]struct {
    input     string
    expectErr string
}{
    "valid input":   {input: "foo"},
    "empty input":   {input: "", expectErr: "cannot be empty"},
    "invalid input": {input: "!!!", expectErr: "invalid character"},
}

for name, tt := range tests {
    t.Run(name, func(t *testing.T) {
        // ...
    })
}
```

Use `[]struct` with a `name` field when order matters or when the test name needs to be constructed:
```go
tests := []struct {
    name      string
    input     string
    expectErr string
}{
    {name: "valid input", input: "foo"},
    {name: "empty input", input: "", expectErr: "cannot be empty"},
}

for _, tt := range tests {
    t.Run(tt.name, func(t *testing.T) {
        // ...
    })
}
```

---

## Builders

All test data is constructed through fluent builder objects in `pkg/testutil/bldr`. Do not construct test structs inline when a builder exists.

Builders follow these conventions:

- Accept `*testing.T` when they need to create temp directories or register cleanup
- Set sensible defaults so callers only specify what is relevant to the test
- Chain via methods that return the builder
- Terminate with `.Build()` returning the real type
```go
// good - only specifies what matters to this test
stepsCtx := bldr.StepsContext(t).
    WithInput("script", structpb.NewStringValue("echo 'Hello World'")).
    WithEnv("PATH", os.Getenv("PATH")).
    Build()

// bad - constructing structs directly obscures intent and breaks when fields change
stepsCtx := &runner.StepsContext{ ... }
```

When writing a new builder, place it in `pkg/testutil/bldr` and follow the existing naming and chaining conventions.

---

## Fakes and Mocks

Prefer fakes over mocks. A fake is a hand-written type that implements a real interface and returns preconfigured values. The codebase provides `FixedResultStep`, `FixedStepResource`, and similar types for this purpose.
```go
// prefer fakes for internal interfaces
step := bldr.Step().WithRunReturnsStepResult(stepResult).Build()
resource := bldr.StepResource().WithFunctionDesc(funcDesc).Build()
```

Prefer fakes for all interfaces, including external ones. Only reach for a more complex solution if the fake would require reimplementing non-trivial production behaviour.

---

## Context

Tests that require a context should use `t.Context()`, which is cancelled automatically when the test ends. This prevents leaked goroutines.
```go
result, err := client.Fetch(t.Context(), ref)
```

If a test needs a custom timeout, wrap `t.Context()`:
```go
ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
defer cancel()
```

---

## Temporary Files and Directories

Use `t.TempDir()` for temporary directories. It registers cleanup automatically and produces a unique path per test.

Use `bldr.Files(t)` when you need to write fixture files:
```go
workDir := bldr.Files(t).
    WriteFile("func.yml", "spec:\n---\nexec: {command: [sh]}").
    WriteFile("files/templates/message", "Hello!\n").
    Build()
```

For tests that require short paths (e.g. Unix socket paths, which have a length limit on macOS), use `WithShortBaseDir()`:
```go
socketFile := bldr.Files(t).WithShortBaseDir().BuildPath("step-runner.sock")
```

---

## Network Servers

Do not mock HTTP or gRPC clients. Use the in-process test servers provided by the `bldr` package, which are backed by real protocol implementations and bind to ephemeral ports with cleanup registered via `t.Cleanup`.
```go
// Git server backed by an in-memory repository
repo, worktree := bldr.GitRepository().Build(t)
serverURL := bldr.StartGitSmartHTTPServer(t, repo)

// OCI registry
registry := bldr.StartOCIRegistryServer(t)
registry := bldr.StartOCIRegistryServer(t, bldr.WithRequireAuth("user", "pass"))
```

---

## Exposing Internals for Tests

When a test needs to inspect unexported state on a type, add an `export_test.go` file in the production package. This file is only compiled during testing and should contain minimal shims:
```go
// pkg/api/service/export_test.go
package service

func (s *StepRunnerService) GetJob(id string) (*jobs.Job, bool) {
    return s.jobs.Get(id)
}
```

Do not add exported helpers to production files to satisfy test needs.

---

## Platform and OS Guards

Use `t.Skip` with a clear reason string for tests that cannot run on a particular platform. Place the skip at the top of the test or subtest, before any setup:
```go
if runtime.GOOS == "windows" {
    t.Skip("Unix permission preservation not applicable on Windows")
}
```

Do not use build tags for platform exclusion in test files — `t.Skip` keeps the test visible and makes the exclusion reason explicit.

---

## Async Assertions

Use `require.Eventually` for conditions that may take time to become true. Always provide a meaningful timeout, a poll interval, and a format string that describes the current state to aid debugging:
```go
require.Eventually(t,
    jobStatusIs(job, proto.StepResult_cancelled),
    time.Second*5,
    time.Millisecond*50,
    "job status %s", statusName(job.Status().Status),
)
```

Do not use `time.Sleep` to wait for async conditions.

---

## Test infrastructure map

The `pkg/testutil` package provides the test infrastructure. Here is what is available.

### End-to-end step runner

`testutil.StepRunner(t)` is a fluent builder that parses YAML, compiles, and executes steps in a
single call. It returns `(*proto.StepResult, string, error)` where the string is captured log
output.

```go
result, logs, err := testutil.StepRunner(t).
    WithEnvKeyVal("HOME", "/tmp").
    WithJobKeyVal("CI_PROJECT_DIR", dir).
    WithDebugLogs().
    RegisterStepFunc("custom", spec, fn).
    Run(yamlString)
```

### Builders (`pkg/testutil/bldr`)

| Builder | Creates | Key methods |
|---|---|---|
| `ProtoSpec()` | `*proto.Spec` | `WithInput()`, `WithOutput()` |
| `ProtoDef()` | `*proto.Definition` | `WithExec()`, `WithSteps()`, `WithDelegate()` |
| `ProtoStep()` | `*proto.Step` | `WithName()`, `WithFunc()`, `WithEnv()`, `WithInput()` |
| `FunctionDescriptor()` | `*runner.FunctionDescriptor` | `WithSpec()`, `WithDefinition()`, `WithDir()` |
| `StepsContext(t)` | `*runner.StepsContext` | `WithInput()`, `WithEnv()` |
| `GlobalContext(t)` | `*runner.GlobalContext` | `WithWorkDir()`, `WithJobVars()`, `WithEnv()` |
| `StepParams()` | `*runner.StepParams` | `WithInput()`, `WithEnv()` |
| `InterpolationCtx()` | `*expression.InterpolationContext` | `WithEnv()`, `WithInput()`, `WithJobVars()`, `WithStepResult()` |
| `StepResult()` | `*proto.StepResult` | `WithStatus()`, `WithOutputs()`, `WithExports()` |
| `Step()` | `runner.Function` (fake) | `WithRunReturnsStepResult()` |
| `StepResource()` | `runner.StepResource` (fake) | `WithFunctionDesc()` |
| `JobVars(t)` | `*runner.JobVariables` | `WithValue()`, `WithProjectDir()` |
| `Env()` | `*runner.Environment` | `WithKeyVal()` |
| `Files(t)` | temp directory | `WriteFile()`, `WriteDir()`, `WriteSymlink()` |

### In-process servers

| Server | Constructor | Notes |
|---|---|---|
| Git Smart HTTP | `bldr.StartGitSmartHTTPServer(t, repo)` | Backed by in-memory Git repo. Optional auth via `WithGitBasicAuth()`. |
| OCI registry | `bldr.StartOCIRegistryServer(t)` | In-memory storage. Optional auth via `WithRequireAuth(user, pass)`. |

### Git and OCI helpers

- `bldr.GitRepository()` — builds an in-memory Git repo. `InitFromIntegTestDir()` seeds it from
  `integration_test/steps/`. Returns `(*git.Repository, *git.Worktree)`.
- `bldr.GitWorktree(t, worktree)` — manipulates a worktree: `CreateFile()`, `Stage()`, `Commit()`.
- `bldr.OCIImage(t)` — builds an OCI image with `WithLayer()` and `WithFile()`.
- `bldr.OCIImageIndex(t)` — builds a multi-platform image index with `WithPlatformImage()`.

### Utilities

- `bldr.DefaultCtx(t)` / `bldr.Ctx(t)` — context with a 5-second timeout.
- `bldr.Random(t).String()` — random hex string.
- `bldr.TCPPort(t).FindFree()` — allocates a free port.
- `bldr.Project(t).RootDir()` — locates the project root.