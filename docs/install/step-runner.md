---
stage: Verify
group: Runner Core
info: To determine the technical writer assigned to the Stage/Group associated with this page, see <https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments>
description: Install step-runner to use GitLab Functions
title: Install step-runner
---

{{< details >}}

- Tier: Free, Premium, Ultimate
- Offering: GitLab.com, GitLab Self-Managed, GitLab Dedicated

{{< /details >}}

The step-runner is a binary that enables GitLab Runner to execute
GitLab Functions on executors that do not yet have native
Functions support. For those executors, you must install the step-runner binary on the
host or container where your jobs run before you can use Functions in your pipelines.

## Limitations of manually installed step-runner

On executors where step-runner is installed manually, access to job variables and
environment variables is restricted.

| Syntax               | Available values                                                                                                                                                                        |
|----------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `${{ vars.<name> }}` | Job variables with the prefix `CI_`, `DOCKER_`, or `GITLAB_` only.                                                                                                                      |
| `${{ env.<name> }}`  | `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `http_proxy`, `https_proxy`, `no_proxy`, `all_proxy`, `LANG`, `LC_ALL`, `LC_CTYPE`, `LOGNAME`, `USER`, `PATH`, `SHELL`, `TERM`, `TMPDIR`, `TZ` |

## Determine if step-runner needs to be installed

Whether you need to install step-runner manually depends on your executor.

| Executor          | Required action                                                          |
|-------------------|--------------------------------------------------------------------------|
| Shell             | Install step-runner manually                                             |
| SSH               | Install step-runner manually                                             |
| Kubernetes        | Install step-runner manually                                             |
| VirtualBox        | Install step-runner manually                                             |
| Parallels         | Install step-runner manually                                             |
| Custom            | Install step-runner manually                                             |
| Instance          | Install step-runner manually                                             |
| Docker            | On Windows, install step-runner manually. Otherwise, no action required. |
| Docker Autoscaler | On Windows, install step-runner manually. Otherwise, no action required. |
| Docker Machine    | On Windows, install step-runner manually. Otherwise, no action required. |

## Install step-runner manually

Pre-compiled binaries for multiple platforms are available from the
[step-runner releases page](https://gitlab.com/gitlab-org/step-runner/-/releases).
Supported platforms include Windows, Linux, macOS, and FreeBSD across multiple
architectures (amd64, arm64, 386, arm, s390x, ppc64le).

### Verify authenticity of the binary

Before installing, verify that the binary hasn't been tampered with and comes from
the official GitLab team.

1. Download and import the GPG public key:

   ```shell
   # All platforms (requires gpg installed: https://gnupg.org/download/)
   curl -o step-runner.pub.gpg "https://gitlab.com/gitlab-org/step-runner/-/package_files/257922684/download"
   gpg --import step-runner.pub.gpg
   gpg --fingerprint
   ```

   Confirm the imported key matches the following:

   | Key attribute | Value                                                |
   |---------------|------------------------------------------------------|
   | Name          | `GitLab, Inc.`                                       |
   | Email         | `support@gitlab.com`                                 |
   | Fingerprint   | `0FCD 59B1 6F4A 62D0 3839  27A5 42FF CA71 62A5 35F5` |
   | Expiry        | `2029-01-05`                                         |

1. From the [releases page](https://gitlab.com/gitlab-org/step-runner/-/releases), download the following files:

   - The binary for your platform (for example, `step-runner-linux-amd64` or `step-runner-darwin-arm64`)
   - `step-runner-release.sha256`
   - `step-runner-release.sha256.asc`

1. Verify the GPG signature:

   ```shell
   # All platforms (requires gpg)
   gpg --verify step-runner-release.sha256.asc step-runner-release.sha256
   ```

   The output should include a `Good signature` message.

1. Verify the binary checksum:

   ```shell
   # Linux
   sha256sum -c step-runner-release.sha256
   ```

   ```shell
   # macOS
   shasum -a 256 -c step-runner-release.sha256
   ```

   ```shell
   # Windows (PowerShell) — replace 'step-runner-windows-amd64.exe' with your binary name
   $binary = "step-runner-windows-amd64.exe"
   $expected = (Select-String -Path "step-runner-release.sha256" -Pattern $binary).Line.Split(" ")[0]
   $actual = (Get-FileHash -Algorithm SHA256 $binary).Hash.ToLower()
   if ($actual -eq $expected) { "OK" } else { "FAILED: checksum mismatch" }
   ```

   The output should show `OK` for your binary.

### Add step-runner to PATH

After downloading and verifying the binary, make it available on the `PATH` of the
instance where your jobs run. Depending on your executor, this may be the host
machine or a container.

1. Rename the binary to `step-runner` (or `step-runner.exe` on Windows):

   ```shell
   mv step-runner-<os>-<arch> step-runner
   ```

1. On Unix-like systems, make the binary executable:

   ```shell
   chmod +x step-runner
   ```

1. Move the binary to a directory on your `PATH`:

   ```shell
   mv step-runner /usr/local/bin/
   ```
