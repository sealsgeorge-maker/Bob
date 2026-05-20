#!/usr/bin/env bash
# Tear down everything we created. Best-effort: continues past missing
# resources so re-runs are idempotent.
set -uo pipefail
source "$(dirname "$0")/lib.sh"

run() {
  local desc="$1"; shift
  log "$desc"
  "$@" 2>&1 | sed 's/^/  /' || true
}

# 1. Helm releases
run "uninstall gitlab-runner helm release" \
  helm --kube-context "$KUBE_CONTEXT" -n "$RUNNER_NS" uninstall gitlab-runner
run "uninstall gitlab helm release" \
  helm --kube-context "$KUBE_CONTEXT" -n "$GITLAB_NS" uninstall gitlab

# 2. Namespaces (deletes everything inside, including JobGroup-Deployments + VPAs)
run "delete CI namespace" kctx delete namespace "$CI_NS" --wait=false
run "delete runner namespace" kctx delete namespace "$RUNNER_NS" --wait=false
run "delete gitlab namespace" kctx delete namespace "$GITLAB_NS" --wait=false

# 3. (Optionally) the JobGroup CRD if installed (we don't install it by
# default in the prototype, but in case someone enabled it).
run "delete JobGroup CRD if present" \
  kctx delete crd jobgroups.ci.gitlab.com --ignore-not-found

# 4. GCP resources (artifact registry repo, service account)
log "destroying terraform resources"
(
  cd "$ROOT/terraform"
  terraform destroy -auto-approve \
    -var "project=$GCP_PROJECT" \
    -var "region=$GCP_REGION" \
    -var "prefix=$PREFIX" 2>&1 | sed 's/^/  /' || true
)

# 5. (Don't) disable GKE VPA addon. It's per-cluster, may be in use by other
# things, and re-enabling takes ~5 minutes. Leave it on.
log "leaving GKE VPA addon enabled (re-enable cost is ~5min, low risk)"

# 6. Local caches
rm -rf "$ROOT/.cache/runner-token" \
       "$ROOT/.cache/runner-image-digest" \
       "$ROOT/.cache/root-pat" \
       "$ROOT/.cache/root-password" \
       "$ROOT/.cache/project-id" \
       "$ROOT/.cache/gitlab-internal-url" \
       "$ROOT/.cache/build-context" || true

log "teardown complete"
