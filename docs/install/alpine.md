---
stage: Verify
group: Runner Core
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
description: Install GitLab Runner on Alpine Linux
title: Install GitLab Runner on Alpine Linux
---

{{< details >}}

- Tier: Free, Premium, Ultimate
- Offering: GitLab.com, GitLab Self-Managed, GitLab Dedicated

{{< /details >}}

## Alpine Linux Support

GitLab Runner can be installed on Alpine Linux. Alpine is a lightweight Linux distribution based on OpenRC, which is required for GitLab Runner's service management functionality.

### Prerequisites

Alpine Linux systems require the OpenRC service manager. The `gitlab-runner` package automatically installs OpenRC as a dependency if it is not already present on the system.

### Installation Methods

#### Using the official GitLab repository

The `gitlab-runner` Alpine packages are available through the [official GitLab repository](https://packages.gitlab.com/runner/gitlab-runner).

To install GitLab Runner on Alpine Linux:

```shell
# Add the GitLab repository
echo "@gitlab https://packages.gitlab.com/runner/gitlab-runner/alpine/v$(cut -d. -f1,2 /etc/alpine-release)" | tee -a /etc/apk/repositories

# Import the GitLab GPG key
wget -q https://packages.gitlab.com/gitlab-runner_gitlab-runner-$CI_JOB_TOKEN.key -O /etc/apk/keys/gitlab-runner@gitlab.com.rsa.pub

# Install GitLab Runner
apk add gitlab-runner
```

#### Using binary installation

You can also [install GitLab Runner as a binary](linux-manually.md#using-binary-file) on Alpine Linux.

When using the binary installation method, you must manually ensure that OpenRC is installed on your system:

```shell
apk add openrc
```

### Register a Runner

After installation, [register a runner](../register/_index.md) to connect it to your GitLab instance:

```shell
gitlab-runner register
```

You'll need the following information from your GitLab instance:

- GitLab URL
- Registration token (from your GitLab project or instance)
- Executor type (shell, Docker, etc.)

The GitLab Runner configuration file is located at `/etc/gitlab-runner/config.toml`.

### Service Management

After installation, you can manage the GitLab Runner service using OpenRC:

```shell
# Start the runner
rc-service gitlab-runner start

# Stop the runner
rc-service gitlab-runner stop

# Restart the runner
rc-service gitlab-runner restart

# Check runner status
rc-service gitlab-runner status
```

To enable the runner to start automatically on system boot:

```shell
rc-update add gitlab-runner
```

### Configuration

For advanced configuration options, see the [advanced configuration](../configuration/advanced-configuration.md) documentation.

To configure the runner, edit `/etc/gitlab-runner/config.toml`:

```shell
vi /etc/gitlab-runner/config.toml
```

After making changes, restart the runner service:

```shell
rc-service gitlab-runner restart
```

### Docker Containers

When running GitLab Runner in a Docker container based on Alpine Linux, the `gitlab-runner` Docker image includes OpenRC as a dependency. No additional configuration is required.

For more information about running GitLab Runner in Docker, see the [Docker installation documentation](docker.md).

### Troubleshooting

#### rc-service: executable file not found in $PATH

If you encounter this error when using GitLab Runner on Alpine Linux, it means OpenRC is not installed. Install it using:

```shell
apk add openrc
```

This error typically occurs when:

- Using a custom Alpine Linux image that doesn't include OpenRC
- Installing GitLab Runner binary without ensuring OpenRC is available
- The OpenRC package was removed after installation

{{< alert type="note" >}}
GitLab Runner requires OpenRC for proper service management on Alpine Linux systems. Ensure OpenRC is installed before starting the runner.
{{< /alert >}}
