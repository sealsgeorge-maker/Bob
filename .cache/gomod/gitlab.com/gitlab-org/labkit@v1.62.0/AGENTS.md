# AGENTS.md

Instructions for AI agents and automated tooling working in this repository.

## Project context

LabKit is GitLab's standardised abstraction layer for platform capabilities: observability, database connectivity, feature gating, secret management, and service lifecycle. Platform teams publish once; product engineers adopt without reinventing.

LabKit is the **library layer**. Runway is the runtime. Lab Bench is the service chassis built on LabKit that structures services into Inbound, Business Logic, and Outbound layers.

### Module structure

Two independent Go modules with separate `go.mod` files:

- **Root** (`gitlab.com/gitlab-org/labkit`): legacy v1 (OpenTracing, Logrus, Prometheus). Maintained for backward compatibility.
- **v2** (`gitlab.com/gitlab-org/labkit/v2`): modern (OpenTelemetry, slog, `app.App` lifecycle). All new development targets v2.

## Commands

```shell
./scripts/test.sh            # Test both modules
cd v2 && go test ./...       # Test v2 only
go test -run TestName ./pkg/ # Single test
./scripts/golangci-lint.sh   # Lint both modules
./scripts/go-mod-tidy.sh     # Tidy both go.mod files
```

Root module build tags: `tracer_static`, `tracer_static_jaeger`, `tracer_static_lightstep`, `tracer_static_datadog`, `tracer_static_stackdriver`, `continuous_profiler_stackdriver`, `fips`. v2 has none.

Pre-commit hooks for `go-mod-tidy`, `go-test`, `golangci-lint` may fail locally for v2-only changes (temp directory issue). Use `SKIP=go-mod-tidy,go-test,golangci-lint` to bypass. CI is authoritative.

## v2 architecture

- **Constructors**: `New()` (defaults) and `NewWithConfig(cfg)` (explicit). `New()` is nil-safe.
- **Components**: implement `Start(ctx) error` + `Shutdown(ctx) error`. Optional `Name() string` for identification. Start in registration order, shut down in reverse.
- **Dependencies**: packages depend on parents, not siblings or children. Heavy deps go in subpackages.
- **Stability**: public APIs must be backward compatible. Use functional options. Add methods, never add required parameters.

## Pre-MR design review

LabKit is consumed by every Go service at GitLab. Before opening an MR, review the changeset for developer experience and broad applicability.

### Interface design

- **Program to interfaces, not concrete types.** Concrete implementations belong behind interfaces or in `internal/`. Framework-specific types should not appear in the public API unless the package is an intentional decorator (see below).
- **Decorator packages** may mirror an upstream SDK's method signatures and re-export its types when the package's purpose is to add cross-cutting concerns (tracing, metrics) on top of an existing API. The `featureflag` package is an example: it decorates the OpenFeature Go SDK, exposing `openfeature.*` types so callers retain full access to resolution metadata.
- **Dependency Inversion Principle.** High-level packages define abstractions; low-level packages implement them. Keeps the dependency graph acyclic.
- **Testability seams.** Every I/O dependency must be injectable. Consumers must be able to substitute test doubles without patching globals.
- **Minimal API surface.** Every exported symbol is a compatibility commitment.

### Extensibility

- **Open/Closed Principle.** Extension via new providers, middleware, or components, not modification of existing code.
- **Composition over inheritance.** Embed interfaces and delegate to collaborators.
- **Useful zero values.** Config structs should produce safe defaults so consumers override only what they need.

### Broad applicability

- **Named components in errors and logs.** Undifferentiated errors are not actionable at scale.
- **Configurable operational parameters.** Timeouts, pool sizes, retry policies must not be hardcoded. Teams run behind PgBouncer, on constrained runners, with async sidecars.
- **Eliminate universal boilerplate.** If every consumer copies the same wiring (signal handling, health checks, graceful shutdown), it belongs in the package.
- **Lab Bench compatibility.** Interfaces must be compatible with framework-managed lifecycle, capability analysis, and the three-layer service model.

### Concurrency and resource safety

- **Thread-safe lazy init.** Use `sync.Once` for any state built on first use.
- **Mandatory context propagation.** Every I/O or blocking method takes `context.Context` first.
- **Deterministic cleanup.** Partial start failures must shut down previously started components. Cleanup contexts must always be cancelled.

## Commits and MRs

Conventional Commits: `feat`, `fix`, `docs`, `refactor`, `test`, `chore`, `ci`, `perf`, `revert`, `style`. Header max 100 chars. Scopes: `v2/app`, `v2/secret`, etc. Only release for user-facing changes.

Stacked MR branches are common for v2 work with dependency ordering. After a base MR merges, retarget dependents to master. CI pipelines take approximately 5 minutes.
