# Single-stage image: we cross-compile the binary on the host (where Go is
# already configured), then drop it into the canonical gitlab-runner image.
# This avoids pulling a separate Go build image into Rancher Desktop, which
# is flaky on docker.io for this network.
FROM registry.gitlab.com/gitlab-org/gitlab-runner:bleeding

# Pre-built linux/amd64 binary, produced by scripts/35-runner-image.sh
COPY gitlab-runner /usr/bin/gitlab-runner
