---
paths:
- helpers/**/*.go
priority: high
status: active
source: composer
slug: always-close-resp-body
---

# Always close `http.Response.Body` via `defer`

After a successful `http.Client.Do` (or any `net/http` call that returns a `*http.Response`), immediately add `defer resp.Body.Close()` before any other logic.

## Why

Go's `net/http` documentation requires the caller to close `resp.Body` on every code path. Failing to do so prevents the underlying TCP connection from returning to the client's connection pool — one leaked socket per call. Under load this exhausts ephemeral ports and causes all subsequent HTTP requests to hang or fail.

## Bad / Good

**Bad — body never closed, TCP connection leaked:**
```go
resp, err := http.DefaultClient.Do(req)
if err != nil {
    return err
}
// resp.Body is never closed — connection pool leak
statusCode := resp.StatusCode
```

**Good — defer placed immediately after the error check:**
```go
resp, err := http.DefaultClient.Do(req)
if err != nil {
    return err
}
defer resp.Body.Close()

statusCode := resp.StatusCode
```

**Good — when the body must also be drained to allow connection reuse:**
```go
resp, err := http.DefaultClient.Do(req)
if err != nil {
    return err
}
defer resp.Body.Close()
_, _ = io.Copy(io.Discard, resp.Body)
```

## Notes

- The `defer` must appear **after** the `err != nil` guard, not before, so it only runs when `resp` is non-nil.
- If you need to read the body, use `io.ReadAll` or stream it, then let `defer` handle the close — do not close manually before reading.
- This applies to every HTTP call site: `http.Get`, `http.Post`, `client.Do`, etc.
