#!/usr/bin/env bash
# Trigger a CI pipeline on vpa-poc-demo and report the resulting job.
# The runner is not (yet) installed, so the job will sit in `pending` —
# we don't wait for it to finish, just confirm pipeline+job creation.
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "$SCRIPT_DIR/lib.sh"

require kubectl curl jq

DEBUG_LOG="/tmp/vpa-poc-gitlab-debug.log"
API_VERSION="v4"
WAIT_RUNNING="${WAIT_RUNNING:-0}"   # if 1, also wait for a job pod to appear

PAT_FILE="$ROOT/.cache/root-pat"
PROJECT_ID_FILE="$ROOT/.cache/project-id"
[[ -s "$PAT_FILE" ]] || die "missing $PAT_FILE — run 40-bootstrap-project.sh"
[[ -s "$PROJECT_ID_FILE" ]] || die "missing $PROJECT_ID_FILE — run 40-bootstrap-project.sh"
PAT="$(cat "$PAT_FILE")"
PROJECT_ID="$(cat "$PROJECT_ID_FILE")"

PF_PORT="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')"
log "starting port-forward on 127.0.0.1:$PF_PORT"
kctx -n "$GITLAB_NS" port-forward svc/gitlab-webservice-default "$PF_PORT:8181" \
  >>"$DEBUG_LOG" 2>&1 &
PF_PID=$!
trap 'kill $PF_PID 2>/dev/null || true' EXIT

API="http://127.0.0.1:${PF_PORT}/api/${API_VERSION}"
auth=(-H "PRIVATE-TOKEN: $PAT")

for i in $(seq 1 60); do
  code="$(curl -sS -o /dev/null -w '%{http_code}' "${auth[@]}" "$API/version" 2>/dev/null || true)"
  [[ "$code" == "200" ]] && break
  sleep 2
  [[ $i -eq 60 ]] && die "API not reachable (last http=$code); see $DEBUG_LOG"
done

log "creating pipeline on main"
pipeline_json="$(curl -fsS "${auth[@]}" -X POST "$API/projects/$PROJECT_ID/pipeline" \
                  -d "ref=main" 2>>"$DEBUG_LOG")" \
  || die "pipeline create failed; see $DEBUG_LOG"
PIPELINE_ID="$(echo "$pipeline_json" | jq -r .id)"
PIPELINE_STATUS="$(echo "$pipeline_json" | jq -r .status)"
log "pipeline id=$PIPELINE_ID status=$PIPELINE_STATUS"

# poll briefly for the job to be created
JOB_ID=""; JOB_STATUS=""
for i in $(seq 1 30); do
  jobs_json="$(curl -fsS "${auth[@]}" "$API/projects/$PROJECT_ID/pipelines/$PIPELINE_ID/jobs")"
  JOB_ID="$(echo "$jobs_json" | jq -r '.[0].id // empty')"
  JOB_STATUS="$(echo "$jobs_json" | jq -r '.[0].status // empty')"
  [[ -n "$JOB_ID" ]] && break
  sleep 2
done
[[ -n "$JOB_ID" ]] || die "no job appeared on pipeline $PIPELINE_ID"
log "job id=$JOB_ID status=$JOB_STATUS (pending = expected; runner not yet installed)"

# Look for any pod the runner may already have created in CI_NS.
POD=""
if kctx -n "$CI_NS" get pods -l "job_id=$JOB_ID" --no-headers 2>/dev/null | grep -q .; then
  POD="$(kctx -n "$CI_NS" get pods -l "job_id=$JOB_ID" -o jsonpath='{.items[0].metadata.name}')"
fi
log "ci pod: ${POD:-<none yet — runner not installed>}"

cat <<EOF
{
  "pipeline_id": $PIPELINE_ID,
  "job_id": $JOB_ID,
  "job_status": "$JOB_STATUS",
  "pod": "${POD:-}"
}
EOF
