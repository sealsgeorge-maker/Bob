# Step Runner

[![coverage report](https://gitlab.com/gitlab-org/step-runner/badges/main/coverage.svg)](https://gitlab.com/gitlab-org/step-runner/-/commits/main)

Step Runner is an RFC implementation for [GitLab Steps](https://handbook.gitlab.com/handbook/engineering/architecture/design-documents/gitlab_steps/), a CI/CD feature to define and use reusable components within a single job execution context.
See [HOWTO.md](HOWTO.md) for usage.

## Project status

Step Runner is currently an [experimental feature](https://docs.gitlab.com/ee/policy/experiment-beta-support.html#experiment).
It can be tested in GitLab CI/CD jobs but should not be used for production workloads yet.

- Demo: https://youtu.be/TU_53vWVKeE
- Code: https://gitlab.com/josephburnett/hello-step-runner
- Feedback: https://gitlab.com/gitlab-org/step-runner/-/issues/10
- Blueprint: https://handbook.gitlab.com/handbook/engineering/architecture/design-documents/gitlab_steps/

## Contributing
Contributions are welcome, see [CONTRIBUTING.md](./CONTRIBUTING.md) for more details.

## Project License

You can view this projects license in [LICENSE](./LICENSE).

## Release

During the experimental phase all changes to `main` are automatically built as a Docker image and tagged in the container repository as `v0`.
So any workflows referencing the image always use the latest version of the code, and behavior could change at any time.
See [HOWTO.md](HOWTO.md) for an example of how to test the Step Runner in a job by using the container image.

### Binary Downloads

Pre-compiled binaries for multiple platforms are available for download from the [releases page](https://gitlab.com/gitlab-org/step-runner/-/releases). 

**For GitLab Runner injection (recommended):**
- GitLab Runner will use the Docker images listed in each release for automatic platform selection
- Requires `FF_USE_NATIVE_STEPS` and for the executor to support it (currently only `docker` and `docker-autoscaler`)

**For manual installation:**
- Download the appropriate binary for your platform from the "Binary Downloads" section of each release
- Windows binaries include the `.exe` extension
- All other platforms use standard executable naming

Supported platforms include Windows, Linux, macOS, and FreeBSD across multiple architectures (amd64, arm64, 386, arm, s390x, ppc64le).

#### Verify authenticity of binaries

Verification ensures the binary hasn't been tampered with and comes from the official GitLab team.

1. Download and verify the GPG key
   ```shell
   # Download the public key
   curl -o step-runner.pub.gpg https://gitlab.com/gitlab-org/step-runner/-/package_files/257922684/download

   # Import and verify key fingerprint
   gpg --import step-runner.pub.gpg
   gpg --fingerprint
   ```

   Current public key

   | Key Attribute | Value                                                |
   |---------------|------------------------------------------------------|
   | Name          | `GitLab, Inc.`                                       |
   | Email         | `support@gitlab.com`                                 |
   | Fingerprint   | `0FCD 59B1 6F4A 62D0 3839  27A5 42FF CA71 62A5 35F5` |
   | Expiry        | `2029-01-05`                                         |

2. Download release files
   - Binary for your platform (e.g. `step-runner-linux-amd64`, `step-runner-darwin-arm64`)
   - `step-runner-release.sha256` (checksums file)
   - `step-runner-release.sha256.asc` (GPG signature)

   From: https://gitlab.com/gitlab-org/step-runner/-/releases

3. Verify GPG signature
   ```shell
   gpg --verify step-runner-release.sha256.asc step-runner-release.sha256
   ```

   ✅ Look for "Good signature" message

4. Verify binary checksum
   ```shell
   sha256sum -c step-runner-release.sha256
   ```
   ✅ Should show "OK" for your binary
