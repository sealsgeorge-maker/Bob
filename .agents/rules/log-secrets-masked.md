---
name: log-secrets-masked
description: Tokens, passwords, and signed URLs are masked before any log, trace, or error wrap
status: active
---

# Mask secrets before logging

Any value that is a token, password, API key, SSH key, or signed URL must be replaced with `[REDACTED]` (or its last 4 chars) before it lands in a log line, a wrapped error message, a trace span, or a metric label.

## Why

Runner logs ship to centralised systems and to the GitLab job trace, which the job submitter can read. A token in a log is a token disclosed to anyone with read access on that job.

## How

- Use the existing `helpers.ScrubSecrets(value)` helper (or whatever this repo's masking helper is called) before passing to a log call
- Never `%v` a struct that contains a secret field; print fields explicitly
- For URLs with query-string credentials, parse and rewrite the query before logging

## Skip

- Test fixtures that use known-fake secrets (`fake-token-xxxxx`) — but still avoid hardcoding real-looking values
- Debug builds gated behind a non-production build tag
