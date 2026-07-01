---
name: sql-no-string-concat
description: Build SQL with parameterised queries; never `fmt.Sprintf` user input into a statement
status: active
---

# No string-concat SQL

Any query that includes a value derived from user input, API payloads, or job config must use parameter placeholders (`$1`, `?`, etc.) and pass values as separate args. Do not build statements with `fmt.Sprintf`, `+`, or `strings.Replace`.

## Why

String-concat queries are a SQL injection invitation. Even if today's caller is "trusted", refactoring routes them to an HTTP handler tomorrow and the injection becomes public.

## How

```go
// good
row := db.QueryRowContext(ctx, "SELECT id FROM job WHERE runner_id = $1 AND status = $2", runnerID, status)

// bad
q := fmt.Sprintf("SELECT id FROM job WHERE runner_id = %d", runnerID)
row := db.QueryRowContext(ctx, q)
```

## Skip

- Schema migrations that legitimately need dynamic identifiers (`ALTER TABLE`); wrap them in a `pgx.Identifier{}.Sanitize()` or equivalent
- Read-only diagnostics queries with hardcoded strings
