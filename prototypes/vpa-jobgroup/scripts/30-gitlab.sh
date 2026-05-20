#!/usr/bin/env bash
# Install/upgrade GitLab self-managed via Helm. Idempotent.
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "$SCRIPT_DIR/lib.sh"

require helm kubectl

CHART_DIR="${CHART_DIR:-/Users/igor/code/charts/gitlab}"
CHART_VERSION="9.4.0"
RELEASE="gitlab"
VALUES="$ROOT/helm/gitlab-values.yaml"
DEBUG_LOG="/tmp/vpa-poc-gitlab-debug.log"

[[ -d "$CHART_DIR" ]] || die "chart dir not found: $CHART_DIR"
[[ -f "$VALUES" ]]   || die "values file not found: $VALUES"

# Confirm chart version matches what we pinned.
actual_version="$(awk '/^version:/ {print $2; exit}' "$CHART_DIR/Chart.yaml")"
if [[ "$actual_version" != "$CHART_VERSION" ]]; then
  die "chart version mismatch: pinned $CHART_VERSION, on disk $actual_version"
fi

ensure_ns "$GITLAB_NS"

# helm dep update if charts/ dir is missing or stale
if [[ ! -d "$CHART_DIR/charts" ]] || [[ -z "$(ls -A "$CHART_DIR/charts" 2>/dev/null)" ]]; then
  log "running helm dep update on $CHART_DIR"
  (cd "$CHART_DIR" && helm dep update) 2>&1 | tee -a "$DEBUG_LOG"
else
  log "chart deps already present, skipping helm dep update"
fi

log "helm upgrade --install $RELEASE in ns=$GITLAB_NS (chart $CHART_VERSION)"
if ! hctx upgrade --install "$RELEASE" "$CHART_DIR" \
      --namespace "$GITLAB_NS" \
      --version "$CHART_VERSION" \
      -f "$VALUES" \
      --timeout 20m \
      2> >(tee -a "$DEBUG_LOG" >&2); then
  die "helm upgrade failed; see $DEBUG_LOG"
fi

log "waiting for core deployments to roll out (this is slow on first install)"
# wait for deployments individually; some may not exist yet right after helm
wait_deploy() {
  local name="$1" timeout="${2:-15m}"
  log "  -> rollout status: $name (timeout=$timeout)"
  for _ in $(seq 1 60); do
    if kctx -n "$GITLAB_NS" get deploy "$name" >/dev/null 2>&1; then break; fi
    sleep 5
  done
  kctx -n "$GITLAB_NS" rollout status "deploy/$name" --timeout="$timeout" \
    || warn "rollout for $name didn't finish; continuing"
}

wait_deploy gitlab-webservice-default 20m
wait_deploy gitlab-toolbox 15m
wait_deploy gitlab-sidekiq-all-in-1-v2 15m

log "extracting initial root password"
mkdir -p "$ROOT/.cache"
ROOT_PW_FILE="$ROOT/.cache/root-password"
if ! kctx -n "$GITLAB_NS" get secret gitlab-gitlab-initial-root-password \
      -o jsonpath='{.data.password}' 2>/dev/null | base64 -d > "$ROOT_PW_FILE.tmp"; then
  die "could not read gitlab-gitlab-initial-root-password secret"
fi
[[ -s "$ROOT_PW_FILE.tmp" ]] || die "extracted root password is empty"
mv "$ROOT_PW_FILE.tmp" "$ROOT_PW_FILE"
chmod 0600 "$ROOT_PW_FILE"
log "root password written to $ROOT_PW_FILE (mode 0600)"

GITLAB_INTERNAL_URL="http://gitlab-webservice-default.${GITLAB_NS}.svc.cluster.local:8181"
echo "$GITLAB_INTERNAL_URL" > "$ROOT/.cache/gitlab-internal-url"
log "in-cluster GitLab URL (for runner): $GITLAB_INTERNAL_URL"
log "human access: kubectl --context $KUBE_CONTEXT -n $GITLAB_NS port-forward svc/gitlab-webservice-default 8181:8181"
log "username: root"
log "password: cat $ROOT_PW_FILE"
