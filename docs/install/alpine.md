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

- [GitLab Runner with a package manager](#with-a-package-manager-recommended).
- [GitLab Runner with a binary file](#with-a-binary-file).

Alpine Linux systems require the OpenRC service manager. When using the package manager, the `gitlab-runner` package automatically installs OpenRC as a dependency if it is not already present on the system. When using the binary installation method, you must manually ensure that OpenRC is installed.

### With a package manager (recommended)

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

### With a binary file

You can also [install GitLab Runner as a binary](linux-manually.md#using-binary-file) on Alpine Linux.

When using the binary installation method, you must manually ensure that OpenRC is installed on your system:

```shell
apk add openrc
```

## Register the runner

After installation, [register a runner](../register/_index.md) to connect it to your GitLab instance.

The GitLab Runner configuration file is located at `/etc/gitlab-runner/config.toml`.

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

This error means OpenRC is not installed.

To resolve this issue:

1. Install OpenRC:

   ```shell
   apk add openrc
   ```

1. Restart the GitLab Runner service:

   ```shell
   rc-service gitlab-runner restart
   ```
