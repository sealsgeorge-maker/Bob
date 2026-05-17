---
slug: wrap-errors
paths:
- '**/*'
priority: normal
status: active
source: migration
---

---
name: wrap-errors
description: Wrap returned errors with `fmt.Errorf("...: %w", err)` so callers can `errors.Is` / `errors.As`
status: active
---

# Wrap errors with `%w`

Any function that returns an error from a downstream call must wrap it with `fmt.Errorf("<what we were doing>: %w", err)`. Plain `return err` loses context; `%s` or `%v` loses the chain.

## Why

`errors.Is(err, io.EOF)` and `errors.As(err, &target)` only work when the chain is preserved. Wrapping also adds a call-site breadcrumb so logs explain what the runner was trying to do, not just what failed at the leaf.

## How

```go
f, err := os.Open(path)
if err != nil {
    return fmt.Errorf("open job config %q: %w", path, err)
}
```

## Skip

- Errors returned directly from `main()` — wrapping at the top level only adds noise
- Sentinel errors that callers already match by identity (`return io.EOF` is fine)
- Test helpers where the assertion message provides the context
