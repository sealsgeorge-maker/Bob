---
paths:
- helpers/**/*.go
priority: high
status: active
source: composer
slug: always-close-file-handle
---

# Always close file handles with defer after os.Create or os.Open

Immediately after a successful `os.Create` or `os.Open` call, add `defer f.Close()` before any other logic.

## Why

In a long-running service, every unclosed file descriptor is a leak. Repeated calls to functions that open files without closing them will exhaust the process's file descriptor limit, causing `too many open files` errors. For `os.Create`, skipping `Close` also risks data loss — buffered writes may never be flushed to disk.

## Bad / Good

**Bad** — file opened, never closed:
```go
f, err := os.Create(dest)
if err != nil {
    return err
}
// f is never closed — descriptor leaks on every call
_, err = f.ReadFrom(resp.Body)
return err
```

**Good** — defer close immediately after the error check:
```go
f, err := os.Create(dest)
if err != nil {
    return err
}
defer f.Close()

_, err = f.ReadFrom(resp.Body)
return err
```

The same pattern applies to `os.Open`:
```go
f, err := os.Open(path)
if err != nil {
    return err
}
defer f.Close()
```

For write paths in production code, also check the error returned by `f.Close()` on the success path to catch flush/sync failures that `defer` alone would silently swallow.
