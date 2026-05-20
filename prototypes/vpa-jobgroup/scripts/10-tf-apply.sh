#!/usr/bin/env bash
# Provision GCP resources (Artifact Registry, SA, IAM). Idempotent.
set -euo pipefail
source "$(dirname "$0")/lib.sh"
require terraform gcloud

cd "$ROOT/terraform"

if ! gcloud auth application-default print-access-token >/dev/null 2>&1; then
  log "gcloud application-default credentials not found, running login..."
  gcloud auth application-default login --no-launch-browser
fi

terraform init -upgrade -input=false
terraform apply -auto-approve \
  -var "project=$GCP_PROJECT" \
  -var "region=$GCP_REGION" \
  -var "prefix=$PREFIX"

terraform output

log "configuring docker auth for $GCP_REGION-docker.pkg.dev"
gcloud auth configure-docker "$GCP_REGION-docker.pkg.dev" --quiet
