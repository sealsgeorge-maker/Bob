---
name: close-resources
description: Every opened resource (file, response body, db rows, exec pipe) is closed via `defer` on the same function
status: active
---

# Close every resource

When you open a `*os.File`, `*http.Response` body, `*sql.Rows`, `io.ReadCloser`, or any `Close()`-able resource, add `defer x.Close()` immediately after the error check on the open call.

## Why

A leaked file descriptor or HTTP body holds the underlying socket open. In a long-running runner that accepts hundreds of jobs an hour, leaks become FD exhaustion within days. The error mode is silent until the process crashes mid-job.

## How

```go
resp, err := http.Get(url)
if err != nil {
    return fmt.Errorf("fetch artifact: %w", err)
}
defer resp.Body.Close()
```

For SQL rows, also check `rows.Err()` after the loop ends — `Close()` does not surface row iteration errors.

## Skip

- Caller-supplied readers/writers; the caller closes
- Constructors that return the resource for the caller to manage
