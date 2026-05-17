---
paths:
- helpers/**/*.go
priority: high
status: active
source: composer
slug: validate-http-status-before-write
---

# Validate HTTP status code before writing response body to disk

After receiving an HTTP response, always check that the status code is 2xx before reading or writing the body to disk. Return an error immediately on any non-success status.

## Why

Writing an unvalidated response body to disk allows error pages, redirect bodies, or attacker-controlled content from a compromised server to be stored as if they were valid artifacts or cache archives. If those files are later extracted, parsed, or executed, this becomes a cache-poisoning or arbitrary-content-injection vector.

## Bad / Good

**Bad — body written without status check:**
```go
resp, err := http.DefaultClient.Do(req)
if err != nil {
    return err
}
defer resp.Body.Close()
// status never checked — error body goes straight to disk
_, err = io.Copy(dst, resp.Body)
return err
```

**Good — reject non-2xx before touching the body:**
```go
resp, err := http.DefaultClient.Do(req)
if err != nil {
    return err
}
defer resp.Body.Close()
if resp.StatusCode != http.StatusOK {
    return fmt.Errorf("download: unexpected status %d", resp.StatusCode)
}
_, err = io.Copy(dst, resp.Body)
return err
```

Apply the same guard wherever an HTTP response body is written to a file, pipe, or archive (artifact downloads, cache fetches, etc.).
