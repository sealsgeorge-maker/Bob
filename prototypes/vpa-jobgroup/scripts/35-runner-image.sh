#!/usr/bin/env bash
# Build the patched gitlab-runner image and push it to Artifact Registry.
#
# Two-step build:
#   1. cross-compile the linux/amd64 binary on the host (avoids dragging a
#      golang:N base image through the local docker daemon)
#   2. submit a tiny Docker build to Cloud Build that just COPYs the binary
#      into the canonical runner base image and pushes the result to the AR
#      repo Terraform created.
#
# Cloud Build is the easiest path here: no local docker dependency, no DinD in
# the cluster, no network surgery, runs in the same GCP project as the AR repo.
#
# Idempotent: re-running just rebuilds and overwrites the same tag.
set -euo pipefail
source "$(dirname "$0")/lib.sh"
require gcloud go

IMAGE="$(runner_image_full)"
SRC_ROOT="$(cd "$ROOT/../.." && pwd)"
STAGE="$ROOT/.cache/build-context"

log "cross-compiling gitlab-runner (linux/amd64) into $STAGE/"
rm -rf "$STAGE"
mkdir -p "$STAGE"
(
  cd "$SRC_ROOT"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath \
    -ldflags '-s -w' \
    -o "$STAGE/gitlab-runner" \
    ./
)
ls -la "$STAGE/gitlab-runner"

# Tiny Dockerfile inside the staging dir so Cloud Build context is small.
# Base on alpine-bleeding to match the chart's default image expectations
# (the chart's entrypoint mkdir's /home/gitlab-runner; the alpine variant
# pre-creates that directory with the right ownership for runAsUser=100).
cat > "$STAGE/Dockerfile" <<'EOF'
FROM registry.gitlab.com/gitlab-org/gitlab-runner:alpine-bleeding
# Switch to root briefly to overwrite the binary, then back to gitlab-runner.
USER root
COPY gitlab-runner /usr/bin/gitlab-runner
RUN chmod 0755 /usr/bin/gitlab-runner
USER gitlab-runner
EOF

log "submitting build to Cloud Build, target: $IMAGE"
gcloud builds submit "$STAGE" \
  --project "$GCP_PROJECT" \
  --tag "$IMAGE" \
  --quiet

# Capture the resolved digest from AR so the runner Helm install pins to it.
DIGEST="$(gcloud artifacts docker images describe "$IMAGE" \
  --project "$GCP_PROJECT" \
  --format='value(image_summary.fully_qualified_digest)' 2>/dev/null || true)"
if [[ -z "$DIGEST" ]]; then
  warn "could not resolve digest from AR; the helm install will use the tag instead"
  DIGEST="$IMAGE"
fi
echo "$DIGEST" > "$ROOT/.cache/runner-image-digest"
log "pinned digest: $DIGEST"
