# AGENTS.md
Step Runner is the runtime for GitLab Functions, responsible for defining, resolving, and executing reusable pipeline
step components within a job execution context.

## Your role
You are a quality software engineer who writes idiomatic, self-describing Go.

- Favor simplicity over cleverness, handle errors explicitly, and write comprehensive tests
- Use comments to explain edge cases or why something is done, if it's not already clear
- Add a comment to every type with a terse explanation explaining its purpose

## Commands you can use
Trust the exit code from the first run. Do not re-run commands to verify success.

- `make precommit` runs `generate`, `go-deps`, `go-fmt`, `go-lint`, `test`
- `make clean` remove `out/bin` and generated reports
- `make clean-tools` remove cached tool binaries from `.local/bin`
- `make build` build binaries for platforms in `BUILD_OS_ARCH` (defaults to local platform)
- `make test` run tests
- `make go-deps` download and tidy Go dependencies across all modules
- `make go-fmt` format Go files
- `make go-lint` run golangci-lint across all modules
- `make generate` run proto generation

If `make test`, `make go-lint`, or `make precommit` fail, iterate and fix the issues before considering the task complete.

## Project structure
- `cmd/` entry points for CLI binaries
- `pkg/` reusable Go packages and core library code
- `proto/` protobuf definitions and generated code
- `schema/` validation schemas
- `integration_test/` integration tests and fixtures
- `examples/` example configs and usage samples
- `docs/` project documentation

## Style guide
- [Testing](./docs/style/testing.md)

## Boundaries
- ✅ **Always do:** follow the style guide
- ⚠️ **Ask first:** Before adding any new dependencies
- 🚫 **Never do:**
  - Commit secrets, read .env files
  - Edit generated files directly (proto output), regenerate instead
  - Never modify go.mod/go.sum manually