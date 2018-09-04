# Feature flags

Starting with GitLab Runner 14.0 we added a base support for feature flags in GitLab Runner.

These flags may be used:

1. For beta features that we want to make available for volunteers but don't want to enable publicly yet.

    A user who wants to use such feature and accepts the risk, can enable it explicitly while the wide
    group of users will be unaffected by potential bugs and regressions.

1. For breaking changes that need a deprecation and removal after few releases.

    While the product evolves some features may be removed or changed. Sometimes it may be even something
    that is generally considered as a bug, but users already managed to find some workarounds for it
    and a fix could affect their configurations.

    In that cases the feature flag is used to switch from old behavior to the new wan on demand. Such
    fix such ensure that the old behavior is deprecated and marked for removal together with the feature
    flag that protects the new behavior.

At this moment feature flags mechanism is based on environment variables.

## Available feature flags

| Feature flag                      | Deprecated | To be removed with | Description |
|-----------------------------------|------------|--------------------|-------------|
| `K8S_USE_ENTRYPOINT_OVER_COMMAND` | ✓          | 12.0               | Enables [the fix][mr-1010] for entrypoint configuration when `kubernetes` executor is used. |

[mr-1010]: https://gitlab.com/gitlab-org/gitlab-runner/merge_requests/1010