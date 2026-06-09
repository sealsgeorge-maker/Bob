Update all Go dependencies across the repo, respecting pinned versions, and verify compatibility with gitlab-runner.

## Phase 1 — Identify Go modules and constraints

1. Find all `go.mod` files: `find . -name go.mod`.
2. Skip any `go.mod` under `.local/` — these are vendored tools.
3. For each remaining `go.mod`, scan for comments explaining why a dependency is pinned (e.g. `// pinned to v28.x for gitlab-runner compatibility`). Record these as constraints — these dependencies must **not** be upgraded.

## Phase 2 — Update Go dependencies

For each non-skipped module:

1. Run `go get -u ./...` to upgrade all direct and indirect dependencies to their latest versions.
2. Check whether any pinned dependency was upgraded. If so, revert it:
   ```bash
   go get <package>@<pinned-version>
   ```
   Reverting a pinned dependency may also pull back transitive dependencies — note any that were downgraded as a result.
3. Run `go mod tidy`.

## Phase 3 — Verify

### 3a — Precommit checks

Run `make precommit` to confirm lint, tests, and formatting all pass. If anything fails, fix and re-run before proceeding.

### 3b — Runner integration test

Read `GO_VERSION` from `.gitlab/ci/variables.gitlab-ci.yml`, then run the runner integration test in a Docker container matching CI:

```bash
docker run --rm -v "$(pwd):/workspace" -w /workspace golang:<GO_VERSION>-alpine \
  sh -c "apk add git make && make test-runner-integration"
```

This clones gitlab-runner, replaces its step-runner dependency with the local version, and builds both binaries. It must succeed.

## Phase 4 — Commit

Create a git commit with the Go dependency changes.

## Phase 5 — Identify Makefile tool versions

Find all versioned tool definitions in the `Makefile` (variables ending in `_VERSION`).

## Phase 6 — Upgrade Makefile tool versions

1. For each tool, check whether a newer version is available:
   - For Go-installed tools, use `go list -m -versions <module>@latest` to find the latest.
   - For tools installed via GitHub releases (e.g. `protoc`, `golangci-lint`), use `gh release list -R <owner/repo> -L 5`.
2. Update each `_VERSION` variable in the `Makefile` to the latest version.
3. Run `make clean-tools` to remove cached tool binaries so they get re-fetched.

## Phase 7 — Verify

Run `make precommit` to confirm lint, tests, and formatting all pass. If anything fails, fix and re-run before proceeding.

## Phase 8 — Commit

Create a git commit with the Makefile tool version changes.

## Phase 9 — Report

Summarize:
- Which Go dependencies were upgraded (with old → new versions)
- Which dependencies were kept pinned, and why
- Any transitive dependencies held back by a pin
- Which Makefile tool versions were upgraded (with old → new versions)
- Confirmation that `make precommit` and the Docker runner integration test passed
