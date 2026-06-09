---
name: sr-quality
description: Quality rubric for Step Runner code — 10 review lenses and severity definitions. Use during development to check your own work against the project's quality bar, or during code review to evaluate a diff.
---

# Step Runner Quality Rubric

This rubric defines the quality bar for Step Runner code. It applies when writing code (check your work) and when reviewing code (evaluate a diff).

## Severity definitions

- **🔴 Critical** — must fix before merge
- **🟠 High** — should fix before merge
- **🟡 Medium** — fix in this PR or a follow-up
- **🟢 Low / 💬 Nit** — optional improvement
- **🎉 Praise** — good work worth calling out

## Lenses

### Lens 1 — Go Code Quality

- Idiomatic Go: effective Go conventions, standard library usage
- Modern Go features: prefer current language features over legacy patterns (e.g. `for i := range 10` over `for i := 0; i < 10; i++`)
- Error handling: errors wrapped with context, no swallowed errors, sentinel errors used correctly
- Goroutine and channel usage: leaks, missing cancellation, context propagation, deadlocks
- Interface design: minimal interfaces, no unnecessary abstraction
- Naming: exported vs unexported correctly, receiver naming, package naming
- Exported types, functions, and methods: godoc comments are highly encouraged (per AGENTS.md) — flag missing godoc as 🟢 Low, not higher
- Test quality: table-driven tests, test helper patterns, assertion style (see Lens 4 for detail)
- Performance: unnecessary allocations, absence of premature optimisation
- Any `interface{}` / `any` that could be typed

### Lens 2 — Security

- Injection vulnerabilities: command injection, path traversal, template injection
- Authentication and authorisation bypasses
- Secrets or credentials committed or logged
- Improper input validation or sanitisation
- Insecure crypto: weak algorithms, hardcoded keys, predictable randomness
- gRPC: missing auth interceptors, unauthenticated endpoints, metadata trust issues
- Denial of service vectors: unbounded input, missing timeouts or limits
- New dependencies introduced — flag for manual review

### Lens 3 — Architecture & Design

- Does the design match the stated intent or spec?
- Are abstractions at the right level? Any leaky abstractions?
- Are responsibilities correctly separated (business logic bleeding into transport)?
- Are interfaces stable and minimal, or will this create future coupling?
- Unnecessary complexity (YAGNI violations)?
- Consistent with existing patterns in the codebase?
- gRPC services: are lifecycle methods (Run, Cancel, Close) consistent? Are context deadlines propagated?

### Lens 4 — Testing

Check against the project's testing style guide (`docs/style/testing.md`). Key points:

- **require vs assert**: `require` for preconditions/setup (stops on failure); `assert` for behavioural assertions (accumulates failures). Not interchangeable.
- **Preferred assertions**: most specific matcher available (`require.NoError`, `require.ErrorContains`, `assert.Contains`, `require.Eventually`) — not `assert.True(t, condition)`.
- **Test structure**: `t.Run` blocks for multiple scenarios. Single-scenario functions don't need `t.Run`. Table-driven tests with `map[string]struct` (unordered) or `[]struct{name string, ...}` (ordered).
- **Test data**: builders from `pkg/testutil/bldr`, not inline struct construction. Only set fields relevant to the test.
- **Fakes over mocks**: hand-written fakes that implement an interface. Mockery-generated mocks only for external interfaces where faking would reimplement non-trivial behaviour.
- **Contexts**: `t.Context()` not `context.Background()`. For custom timeouts: `context.WithTimeout(t.Context(), ...)`. Do not use deprecated `bldr.DefaultCtx(t)` / `bldr.Ctx(t)`.
- **Network servers**: in-process test servers from `bldr` (e.g. `bldr.StartGitSmartHTTPServer`, `bldr.StartOCIRegistryServer`), not mocked HTTP/gRPC clients.
- **Temp files**: `t.TempDir()` or `bldr.Files(t)` — never manual temp paths.
- **Async assertions**: `require.Eventually` with meaningful timeout and format string. No `time.Sleep`.
- **Cross-platform tests**: avoid shell builtins (`sleep`, `echo`, etc.) in test steps — use cross-platform binaries from `integration_test/steps/` via `bldr.Project(t).Binary("integration_test/steps/<name>/run")`.
- **Platform guards**: `t.Skip` with reason at top of subtest — not build tags.
- Ensure tests are deterministic. Avoid time- or order-dependent tests, or tests that pass initially but fail on subsequent runs.
- Clean setup/teardown? Resource leaks?
- Descriptive table-driven test case names?

### Lens 5 — Concurrency

- Race conditions: shared state accessed without synchronisation
- Correct use of sync primitives: mutexes, RWMutex, WaitGroups, Once
- Channel directionality and ownership: clear which goroutine owns a channel?
- Select patterns: missing default cases, unintended blocking
- Context cancellation: propagated promptly? Goroutines that ignore ctx.Done()?
- Goroutine lifetimes: all bounded? Any that outlive their parent?
- New concurrent code tested with `-race` flag?

### Lens 6 — gRPC / API Contracts

- Changes respect the existing gRPC interface (Run, Cancel, Close, FollowLogs, Status)?
- Proto definitions modified backwards-compatibly? No field removals or type changes?
- Streaming RPCs: proper send/recv loops, stream cancellation, EOF handling?
- Error codes appropriate (codes.NotFound vs codes.Internal vs codes.InvalidArgument etc.)?
- Deadlines and timeouts propagated through the call chain?
- New endpoints/methods covered by auth interceptors?
- Metadata fields used consistently with existing conventions?

### Lens 7 — Performance & Resource Usage

- Allocations in hot paths: avoidable allocations that measurably affect performance, slice/map pre-sizing
- Connection and client reuse: gRPC connections or HTTP clients created per-request?
- Timeout and backoff strategies: present, values justified?
- Memory bounds on streaming: log/data streaming buffered safely without unbounded growth?
- Blocking operations on critical paths: synchronous I/O that should be async?
- Resource cleanup: connections, files, resources closed in all exit paths?

### Lens 8 — Makefile

- New targets documented with a comment explaining their purpose?
- Targets marked `.PHONY` where appropriate?
- New targets follow existing naming conventions?
- Variables used consistently — no hardcoded values that should be parameterised?
- Dependencies between targets correct and complete?
- Targets fail loudly — no silent failures from missing `set -e` or unchecked commands?
- Any targets doing too much — should they delegate to sub-targets?

### Lens 9 — GitLab CI/CD

- New/modified jobs follow existing pipeline structure and stage ordering?
- Job rules (`rules:`, `only:`, `except:`) correct and consistent?
- Secrets referenced via CI variables, not hardcoded?
- Images pinned to specific tag/digest, not `latest`?
- Caches and artifacts scoped correctly?
- New jobs assigned to correct runner tags?
- Appropriate `timeout:` values?
- `needs:` / `dependencies:` relationships correct? No unnecessary blocking?
- Orphan jobs: if a job only produces artifacts, verify something downstream consumes them.
- New CI jobs use `run:` (GitLab Functions) rather than `script:` where possible
- Pipeline templates/includes reusable and not overly coupled?

### Lens 10 — Documentation & Observability

- Exported types, functions, methods have godoc comments?
- Non-obvious decisions explained with inline comments?
- README / CLAUDE.md updated to reflect the change?
- Error messages clear and actionable (include context, avoid bare "failed")?
- New code paths instrumented with appropriate logging?
- Log level appropriate (debug vs info vs warn vs error)?
- Structured log fields used rather than fmt.Sprintf into log messages?
- New configuration options documented with defaults justified?

## Which lenses apply?

Not every lens applies to every change. Skip lenses that are clearly irrelevant (e.g. Makefile lens when no Makefile was touched). When checking your own work during development, focus on lenses 1-5 (Go quality, security, architecture, testing, concurrency) as the baseline.
