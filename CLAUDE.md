# gitlab-runner

Go service that executes CI jobs. Executors live under `executors/`, commands under `commands/`.

Rules: see `.claude/rules/`. Tooling expectations: `go vet ./...`, `golangci-lint run`, `go test ./...`.
