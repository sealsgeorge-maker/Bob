# Rules

Authored rules live under `.cloudthinker/rules/`. The block below is
managed by Rule Composer — edit rule files directly, not this index.

<!-- composer:start -->
- [always-close-file-handle](.cloudthinker/rules/always-close-file-handle.md) — `high` · `active` — Immediately after a successful `os.Create` or `os.Open` call, add `defer f.Close()` before any other logic.
- [always-close-resp-body](.cloudthinker/rules/always-close-resp-body.md) — `high` · `active` — After a successful `http.Client.Do` (or any `net/http` call that returns a `*http.Response`), immediately add `defer resp.Body.Close()` before any other logic.
- [context-propagation](.cloudthinker/rules/context-propagation.md) — `normal` · `active` — Any function that does network I/O, disk I/O, exec, or a long-running computation must accept `ctx context.Context` as its first parameter and pass it through. Do not store contexts in structs. Do not
- [limit-http-response-read-size](.cloudthinker/rules/limit-http-response-read-size.md) — `high` · `active` — Always cap the number of bytes read from an HTTP response body using `io.LimitReader`. Reading an unbounded response body directly to disk allows a malicious or compromised remote server to exhaust th
- [no-panic](.cloudthinker/rules/no-panic.md) — `normal` · `active` — Code under `executors/`, `commands/`, `common/`, `helpers/`, `network/`, etc. must not call `panic`, `log.Fatal`, or `os.Exit`. Return an `error` and let `main` decide.
- [validate-http-status-before-write](.cloudthinker/rules/validate-http-status-before-write.md) — `high` · `active` — After receiving an HTTP response, always check that the status code is 2xx before reading or writing the body to disk. Return an error immediately on any non-success status.
- [wrap-errors](.cloudthinker/rules/wrap-errors.md) — `normal` · `active` — ---
<!-- composer:end -->
