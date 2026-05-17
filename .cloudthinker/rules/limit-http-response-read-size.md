---
paths:
- helpers/**/*.go
priority: high
status: active
source: composer
slug: limit-http-response-read-size
---

# Wrap HTTP response bodies with `io.LimitReader` before reading to disk

Always cap the number of bytes read from an HTTP response body using `io.LimitReader`. Reading an unbounded response body directly to disk allows a malicious or compromised remote server to exhaust the runner's disk, causing denial of service for all jobs on that runner.

## Why

`f.ReadFrom(resp.Body)` and `io.Copy(f, resp.Body)` will faithfully write every byte the server sends. A compromised artifact or cache server can stream an arbitrarily large payload, filling the disk and taking down the runner. Wrapping with `io.LimitReader` enforces a hard ceiling before any bytes hit the filesystem.

## Bad / Good

**helpers/cache_loader.go**

```go
// Bad — no size limit; disk can be exhausted
_, err = io.Copy(f, resp.Body)
```

```go
// Good — cap at a configurable maximum (e.g. 10 GB)
const maxCacheSize = int64(10 << 30) // or read from runner config
_, err = io.Copy(f, io.LimitReader(resp.Body, maxCacheSize))
```

**helpers/artifact_loader.go**

```go
// Bad — no size limit; disk can be exhausted
_, err = f.ReadFrom(resp.Body)
```

```go
// Good — cap at a configurable maximum (e.g. 1 GB)
const maxArtifactSize = int64(1 << 30) // or read from runner config
_, err = f.ReadFrom(io.LimitReader(resp.Body, maxArtifactSize))
```

## Notes

- The limit should be configurable via runner config rather than hard-coded where possible.
- Apply this pattern to every site that reads an HTTP response body into a file or buffer, not just these two loaders.
