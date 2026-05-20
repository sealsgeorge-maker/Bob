#!/usr/bin/env bash
# Shared helpers. Source me, don't run me.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export ROOT

# --- config (override via env) ---------------------------------------------
: "${GCP_PROJECT:=iwiedler-027904eb}"
: "${GCP_REGION:=us-east1}"
: "${GKE_CLUSTER:=gvisor-test}"
: "${GKE_LOCATION:=us-east1}"
: "${KUBE_CONTEXT:=gke_iwiedler-027904eb_us-east1_gvisor-test}"
: "${PREFIX:=vpa-poc}"
: "${GITLAB_NS:=gitlab}"
: "${RUNNER_NS:=gitlab-runner}"
: "${CI_NS:=gitlab-ci}"          # where job pods + JobGroups live
: "${GITLAB_ROOT_PASSWORD:=ChangeMe-VPA-POC-12345}"
: "${RUNNER_IMAGE_TAG:=vpa-poc}"

export GCP_PROJECT GCP_REGION GKE_CLUSTER GKE_LOCATION KUBE_CONTEXT PREFIX
export GITLAB_NS RUNNER_NS CI_NS GITLAB_ROOT_PASSWORD RUNNER_IMAGE_TAG

log() { printf '\033[1;36m[%s]\033[0m %s\n' "$(date +%H:%M:%S)" "$*" >&2; }
warn() { printf '\033[1;33m[%s] WARN:\033[0m %s\n' "$(date +%H:%M:%S)" "$*" >&2; }
die() { printf '\033[1;31m[%s] FATAL:\033[0m %s\n' "$(date +%H:%M:%S)" "$*" >&2; exit 1; }

kctx() { kubectl --context "$KUBE_CONTEXT" "$@"; }
hctx() { helm --kube-context "$KUBE_CONTEXT" "$@"; }

# require <cmd>...
require() {
  local missing=()
  for c in "$@"; do
    command -v "$c" >/dev/null 2>&1 || missing+=("$c")
  done
  if [[ ${#missing[@]} -gt 0 ]]; then
    die "missing required commands: ${missing[*]}"
  fi
}

# wait_for <namespace> <selector> <timeout>
wait_for_pod_ready() {
  local ns="$1" sel="$2" timeout="${3:-300s}"
  log "waiting for pods $ns:$sel ready (timeout=$timeout)"
  kctx -n "$ns" wait --for=condition=ready pod -l "$sel" --timeout="$timeout"
}

# Apply a manifest only if the diff is nonempty (idempotent + cheap).
apply_idempotent() {
  local file="$1"
  kctx apply -f "$file"
}

ensure_ns() {
  local ns="$1"
  kctx get ns "$ns" >/dev/null 2>&1 || kctx create ns "$ns"
}

# Get the runner image full path. Reads tf output if available; otherwise
# builds the path from PREFIX/GCP_PROJECT/GCP_REGION (so things still work
# before terraform has run).
runner_image_full() {
  if [[ -f "$ROOT/terraform/terraform.tfstate" ]]; then
    (cd "$ROOT/terraform" && terraform output -raw runner_image 2>/dev/null) && return 0
  fi
  echo "${GCP_REGION}-docker.pkg.dev/${GCP_PROJECT}/${PREFIX}-runner/gitlab-runner:${RUNNER_IMAGE_TAG}"
}
