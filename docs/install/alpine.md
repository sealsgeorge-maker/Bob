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

You can install GitLab Runner on Alpine Linux. Alpine is a lightweight Linux distribution based on OpenRC, which is required for GitLab Runner's service management functionality.

## Install GitLab Runner

You can install:

- `gitlab-runner` Alpine packages through the [official GitLab repository](https://packages.gitlab.com/runner/gitlab-runner).
- [GitLab Runner as a binary](linux-manually.md#using-binary-file) on Alpine Linux.

Prerequisites:

- OpenRC service manager

{{< tabs >}}

{{< tab title="Install from the official GitLab repository" >}}

To install GitLab Runner from the official GitLab repository:

1. Add the GitLab repository:

   ```shell
   echo "@gitlab https://packages.gitlab.com/runner/gitlab-runner/alpine/v$(cut -d. -f1,2 /etc/alpine-release)" | tee -a /etc/apk/repositories
   ```

1. Import the GitLab GPG key:

   ```shell
   wget -q https://packages.gitlab.com/gitlab-runner_gitlab-runner-$CI_JOB_TOKEN.key -O /etc/apk/keys/gitlab-runner@gitlab.com.rsa.pub
   ```

1. Install GitLab Runner:

   ```shell
   apk add gitlab-runner
   ```

The `gitlab-runner` package automatically installs OpenRC if it is not already present on your system.

{{< /tab >}}

{{< tab title="Install from binary" >}}

To install GitLab Runner from a binary:

1. Install OpenRC manually:

   ```shell
   apk add openrc
   ```

1. Follow the [binary installation instructions](linux-manually.md#using-binary-file).

{{< /tab >}}

{{< /tabs >}}

## Register a runner

To connect your runner to GitLab:

1. Run the registration command:

   ```shell
   gitlab-runner register
   ```

1. When prompted, provide:

   - GitLab URL
   - Runner authentication token
   - Runner description
   - Runner tags
   - Executor type (shell, Docker, or others)

The GitLab Runner configuration file is located at `/etc/gitlab-runner/config.toml`.

For more information, see [register a runner](../register/_index.md).

## Manage the GitLab Runner service

After installation, you can manage the GitLab Runner service with OpenRC:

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

## Configure the runner

For advanced configuration options, see the [advanced configuration](../configuration/advanced-configuration.md) documentation.

## Run GitLab Runner in Docker Containers

When running GitLab Runner in a Docker container based on Alpine Linux, the `gitlab-runner` Docker image includes OpenRC as a dependency. No additional configuration is required.

For more information about running GitLab Runner in Docker, see the [Docker installation documentation](docker.md).

## Troubleshooting

### Error: `rc-service: executable file not found in $PATH`

This error indicates that OpenRC is not installed. This error typically occurs when:

- You use a custom Alpine Linux image that doesn't include OpenRC.
- You install the GitLab Runner binary without installing OpenRC.
- The OpenRC package was removed after installation.

To resolve this error:

```shell
apk add openrc
```
