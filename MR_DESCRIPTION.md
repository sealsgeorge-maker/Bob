## Problem

When the GitLab Runner process shuts down, idle machines in the docker+machine pool are left running. Cleanup currently requires external tooling such as a [systemd `ExecStopPost` hook](https://ops.gitlab.net/gitlab-cookbooks/cookbook-wrapper-gitlab-runner/-/blob/master/templates/default/systemd_exec_stop_post.conf.erb#L4) that runs `docker-machine rm` with limited concurrency.

A major downside of this approach is that draining only starts *after* the runner process exits. Since the runner waits for in-progress jobs to complete (up to 4 hours on GitLab.com), idle machines sit around unused for the entire graceful shutdown period.

## Solution

Add built-in, opt-in support for draining idle machines during runner shutdown. When enabled, the executor will remove idle machines from the pool immediately when shutdown begins, in parallel with waiting for in-progress jobs to complete. This eliminates the wasted idle time during graceful shutdown.

## Configuration

New nested TOML section under `[runners.machine]`:

```toml
[runners.machine]
  # ... existing config ...

  [runners.machine.shutdown_drain]
    enabled = true        # opt-in, default: false
    concurrency = 5       # parallel removals, default: 3  
    timeout = "10m"       # drain timeout, default: uses global shutdown_timeout
    max_retries = 3       # retries per machine, default: 3
    retry_backoff = "5s"  # base backoff (multiplied by attempt), default: 5s
```

## Implementation

- Implements `ManagedExecutorProvider` interface (`Init()` and `Shutdown()` methods) for the docker+machine executor
- On shutdown, collects all idle machines and removes them concurrently up to the configured limit
- Failed removals are retried with exponential backoff
- Respects context cancellation and timeout
- Non-idle machines (in use, creating, etc.) are skipped

## Changes

- `common/config.go` - New `DockerMachineShutdownDrain` config struct with getter methods
- `executors/docker/machine/provider.go` - Store drain configs, interface verification
- `executors/docker/machine/shutdown.go` - Shutdown drain implementation
- `executors/docker/machine/shutdown_test.go` - Unit tests
- `docs/configuration/advanced-configuration.md` - Documentation
