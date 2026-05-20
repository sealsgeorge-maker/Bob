#!/usr/bin/env bash
# Cluster-wide prerequisites:
#   - GKE-managed Vertical Pod Autoscaling enabled on the cluster
#   - the gitlab-ci + gitlab-runner namespaces + RBAC
#
# We do not install the JobGroup CRD: GKE-managed VPA does not resolve /scale
# on arbitrary CRDs (verified empirically), so we use a Deployment-backed
# JobGroup instead. The CRD manifest is kept in manifests/jobgroup-crd.yaml
# for reference / use on clusters with full upstream VPA.
#
# Idempotent.
set -euo pipefail
source "$(dirname "$0")/lib.sh"
require kubectl gcloud

# --- VPA -------------------------------------------------------------------
# We use the GKE-managed VPA addon. GKE runs recommender/updater/
# admission-controller as control-plane components; we only need the CRD and
# the addon flag enabled on the cluster.
log "ensuring GKE VPA addon is enabled on $GKE_CLUSTER"
VPA_ENABLED="$(gcloud container clusters describe "$GKE_CLUSTER" \
  --location "$GKE_LOCATION" --project "$GCP_PROJECT" \
  --format='value(verticalPodAutoscaling.enabled)' 2>/dev/null || true)"
if [[ "$VPA_ENABLED" != "True" ]]; then
  log "enabling VPA on cluster (this can take a few minutes)"
  gcloud container clusters update "$GKE_CLUSTER" \
    --location "$GKE_LOCATION" --project "$GCP_PROJECT" \
    --enable-vertical-pod-autoscaling
else
  log "VPA addon already enabled"
fi

# Sanity: the CRD must exist + be served.
kctx get crd verticalpodautoscalers.autoscaling.k8s.io >/dev/null

# --- ci namespace + RBAC ---------------------------------------------------
log "ensuring CI namespace $CI_NS and runner namespace $RUNNER_NS"
ensure_ns "$CI_NS"
ensure_ns "$RUNNER_NS"

kctx apply -f "$ROOT/manifests/runner-rbac.yaml"

log "cluster base ready"
