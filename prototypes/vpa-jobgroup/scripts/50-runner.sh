#!/usr/bin/env bash
# Install gitlab-runner via Helm using the patched image from AR.
#
# Idempotent. Re-running:
#   - refreshes the Secret from .cache/runner-token
#   - re-runs helm upgrade --install (no-op if values + image unchanged)
#   - kicks a rollout restart so a re-built image with the same tag is picked
#     up (otherwise kubelet would reuse the cached layer).
set -euo pipefail
source "$(dirname "$0")/lib.sh"
require kubectl helm

[[ -f "$ROOT/.cache/runner-token" ]] \
  || die "missing .cache/runner-token \u2014 run scripts/40-bootstrap-project.sh first"
[[ -f "$ROOT/.cache/runner-image-digest" ]] \
  || die "missing .cache/runner-image-digest \u2014 run scripts/35-runner-image.sh first"

TOKEN="$(cat "$ROOT/.cache/runner-token")"
DIGEST="$(cat "$ROOT/.cache/runner-image-digest")"
IMAGE="$(runner_image_full)"

# If we have a sha256 digest, prefer it (immutable). Otherwise fall back to
# the tag.
if [[ "$DIGEST" == *"@sha256:"* ]]; then
  TAG="$(echo "$DIGEST" | sed 's/.*@sha256:/sha256-/' | head -c 71)"  # readable
  IMAGE_REF="$DIGEST"
else
  TAG="$RUNNER_IMAGE_TAG"
  IMAGE_REF="$IMAGE"
fi
log "using runner image ref: $IMAGE_REF"

# 1. Project the runner auth token as a Secret. The chart's deployment.yaml
# projects BOTH keys (`runner-token` for token-auth, `runner-registration-token`
# for legacy register-on-boot) as files via `subPath`, so both keys must exist
# even if one is empty. We're using token-auth, so:
#   runner-token              → glrt-... (from glab runner create)
#   runner-registration-token → empty
log "ensuring runner token Secret in $RUNNER_NS"
kctx -n "$RUNNER_NS" create secret generic gitlab-runner-vpa-poc-token \
  --from-literal=runner-token="$TOKEN" \
  --from-literal=runner-registration-token="" \
  --dry-run=client -o yaml | kctx apply -f -

# 2. Helm install / upgrade.
hctx repo add gitlab https://charts.gitlab.io 2>/dev/null || true
log "helm upgrade --install gitlab-runner"

# Note: we use the LOCAL chart so we don't have to wait for the published
# chart to learn about new fields. (The chart at /Users/igor/code/charts/
# gitlab-runner is what we want; same as scripts/30-gitlab.sh uses for the
# main chart.)
CHART="${RUNNER_CHART:-/Users/igor/code/charts/gitlab-runner}"
[[ -d "$CHART" ]] || die "runner chart not found at $CHART (override via RUNNER_CHART)"

# Parse digest into image.image + tag. The Helm chart concatenates
# "{registry}/{image}:{tag}" so we split on '/' and ':' manually for the @sha case.
if [[ "$IMAGE_REF" == *"@sha256:"* ]]; then
  REG="${IMAGE_REF%%/*}"
  REPO_AND_DIGEST="${IMAGE_REF#*/}"
  REPO="${REPO_AND_DIGEST%@*}"
  DIGEST_PART="${REPO_AND_DIGEST#*@}"
  HELM_IMAGE_REGISTRY="$REG"
  HELM_IMAGE_REPO="$REPO"
  # The chart doesn't have a digest field; we work around by using the
  # `@sha256:...` as the tag (the chart joins with ':' so we'd produce
  # "registry/repo:@sha256:..." which is wrong). Fall back to the readable
  # tag and rely on `pullPolicy: Always` + the rollout restart below.
  HELM_IMAGE_TAG="$RUNNER_IMAGE_TAG"
else
  REG="${IMAGE_REF%%/*}"
  REPO_AND_TAG="${IMAGE_REF#*/}"
  HELM_IMAGE_REGISTRY="$REG"
  HELM_IMAGE_REPO="${REPO_AND_TAG%:*}"
  HELM_IMAGE_TAG="${REPO_AND_TAG##*:}"
fi

hctx upgrade --install gitlab-runner "$CHART" \
  --namespace "$RUNNER_NS" \
  --create-namespace \
  -f "$ROOT/helm/runner-values.yaml" \
  --set "image.registry=$HELM_IMAGE_REGISTRY" \
  --set "image.image=$HELM_IMAGE_REPO" \
  --set "image.tag=$HELM_IMAGE_TAG" \
  --wait --timeout 5m

# 3. Force a rollout so a re-built image with the same tag is picked up.
log "rolling restart to pick up any in-place image rebuild"
kctx -n "$RUNNER_NS" rollout restart deployment/gitlab-runner
kctx -n "$RUNNER_NS" rollout status deployment/gitlab-runner --timeout=3m

log "runner pod status:"
kctx -n "$RUNNER_NS" get pods -l app=gitlab-runner -o wide
