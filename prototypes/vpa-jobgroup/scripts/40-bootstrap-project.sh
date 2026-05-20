#!/usr/bin/env bash
# Bootstrap the demo project on the running GitLab. Idempotent.
#   - port-forward to the webservice
#   - mint a root PAT via the toolbox `gitlab-rails runner`
#   - create project `vpa-poc-demo` under root namespace
#   - push ci-fixtures/.gitlab-ci.yml as the project's .gitlab-ci.yml
#   - register a project-scoped runner with tag vpa-poc
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "$SCRIPT_DIR/lib.sh"

require kubectl curl jq

DEBUG_LOG="/tmp/vpa-poc-gitlab-debug.log"
PROJECT_NAME="vpa-poc-demo"
PROJECT_PATH="root/${PROJECT_NAME}"
API_VERSION="v4"
RUNNER_TAG="vpa-poc"

mkdir -p "$ROOT/.cache"
PAT_FILE="$ROOT/.cache/root-pat"
RUNNER_TOKEN_FILE="$ROOT/.cache/runner-token"
PROJECT_ID_FILE="$ROOT/.cache/project-id"

[[ -f "$ROOT/.cache/root-password" ]] || die "missing $ROOT/.cache/root-password — run 30-gitlab.sh first"

# --- start port-forward ----------------------------------------------------
PF_PORT="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')"
log "starting port-forward to gitlab-webservice-default on 127.0.0.1:$PF_PORT"
kctx -n "$GITLAB_NS" port-forward svc/gitlab-webservice-default "$PF_PORT:8181" \
  >>"$DEBUG_LOG" 2>&1 &
PF_PID=$!
trap 'kill $PF_PID 2>/dev/null || true' EXIT

# wait for it
API="http://127.0.0.1:${PF_PORT}/api/${API_VERSION}"
for i in $(seq 1 60); do
  code="$(curl -sS -o /dev/null -w '%{http_code}' "$API/version" 2>/dev/null || true)"
  if [[ "$code" == "200" || "$code" == "401" ]]; then
    log "API reachable on port $PF_PORT (http=$code, attempt $i)"
    break
  fi
  sleep 2
  [[ $i -eq 60 ]] && die "port-forward / API never became reachable; see $DEBUG_LOG"
done

# --- mint a root PAT via toolbox -------------------------------------------
mint_pat_via_toolbox() {
  local toolbox_pod
  toolbox_pod="$(kctx -n "$GITLAB_NS" get pod -l app=toolbox -o jsonpath='{.items[0].metadata.name}')"
  [[ -n "$toolbox_pod" ]] || die "no toolbox pod found"
  log "minting PAT via toolbox pod $toolbox_pod"
  # Use a deterministic token name so re-runs find the existing one.
  local rb='
token_name = "vpa-poc-bootstrap"
user = User.find_by_username("root")
existing = user.personal_access_tokens.active.find_by(name: token_name)
if existing
  # Cannot re-read raw token; revoke and recreate so we have it on disk.
  existing.revoke!
end
t = user.personal_access_tokens.create!(
  name: token_name,
  scopes: [:api, :read_repository, :write_repository, :sudo],
  expires_at: 90.days.from_now
)
puts "TOKEN=#{t.token}"
'
  local out
  out="$(kctx -n "$GITLAB_NS" exec "$toolbox_pod" -c toolbox -- gitlab-rails runner "$rb" 2>>"$DEBUG_LOG")"
  local tok
  tok="$(printf '%s\n' "$out" | awk -F= '/^TOKEN=/ {print $2; exit}')"
  [[ -n "$tok" ]] || die "failed to mint PAT (see $DEBUG_LOG)"
  printf '%s' "$tok" > "$PAT_FILE"
  chmod 0600 "$PAT_FILE"
}

if [[ -s "$PAT_FILE" ]] && curl -fsS -H "PRIVATE-TOKEN: $(cat "$PAT_FILE")" "$API/user" >/dev/null 2>&1; then
  log "reusing existing root PAT from $PAT_FILE"
else
  mint_pat_via_toolbox
fi
PAT="$(cat "$PAT_FILE")"
auth=(-H "PRIVATE-TOKEN: $PAT")

# --- create project --------------------------------------------------------
log "looking up project $PROJECT_PATH"
encoded_path="$(python3 -c "import urllib.parse,sys;print(urllib.parse.quote(sys.argv[1],safe=''))" "$PROJECT_PATH")"
proj_json="$(curl -fsS "${auth[@]}" "$API/projects/$encoded_path" 2>/dev/null || true)"
if [[ -z "$proj_json" ]] || ! echo "$proj_json" | jq -e .id >/dev/null 2>&1; then
  log "creating project $PROJECT_NAME"
  proj_json="$(curl -fsS "${auth[@]}" -X POST "$API/projects" \
                -d "name=$PROJECT_NAME" \
                -d "path=$PROJECT_NAME" \
                -d "visibility=internal" \
                -d "initialize_with_readme=true" \
                -d "default_branch=main" 2>>"$DEBUG_LOG")" \
    || die "project create failed; see $DEBUG_LOG"
fi
PROJECT_ID="$(echo "$proj_json" | jq -r .id)"
[[ "$PROJECT_ID" =~ ^[0-9]+$ ]] || die "could not determine project id; got: $proj_json"
echo "$PROJECT_ID" > "$PROJECT_ID_FILE"
log "project id=$PROJECT_ID"

# --- push .gitlab-ci.yml via API (create or update) ------------------------
fixture="$ROOT/ci-fixtures/.gitlab-ci.yml"
[[ -f "$fixture" ]] || die "missing $fixture"
content_b64="$(base64 < "$fixture" | tr -d '\n')"
file_path_enc="$(python3 -c "import urllib.parse;print(urllib.parse.quote('.gitlab-ci.yml',safe=''))")"
file_url="$API/projects/$PROJECT_ID/repository/files/$file_path_enc"

existing="$(curl -fsS "${auth[@]}" "$file_url?ref=main" 2>/dev/null || true)"
if [[ -z "$existing" ]] || ! echo "$existing" | jq -e .file_path >/dev/null 2>&1; then
  log "creating .gitlab-ci.yml on main"
  curl -fsS "${auth[@]}" -X POST "$file_url" \
    --data-urlencode "branch=main" \
    --data-urlencode "content=$(cat "$fixture")" \
    --data-urlencode "commit_message=add stress CI fixture" >/dev/null \
    || die "creating .gitlab-ci.yml failed; see $DEBUG_LOG"
else
  remote_b64="$(echo "$existing" | jq -r .content | tr -d '\n')"
  if [[ "$remote_b64" == "$content_b64" ]]; then
    log ".gitlab-ci.yml already up to date"
  else
    log "updating .gitlab-ci.yml on main"
    curl -fsS "${auth[@]}" -X PUT "$file_url" \
      --data-urlencode "branch=main" \
      --data-urlencode "content=$(cat "$fixture")" \
      --data-urlencode "commit_message=update stress CI fixture" >/dev/null \
      || die "updating .gitlab-ci.yml failed; see $DEBUG_LOG"
  fi
fi

# --- register a project-scoped runner --------------------------------------
# Modern GitLab: use POST /user/runners with runner_type=project_type.
# Re-running: list existing project runners with description "vpa-poc-bootstrap"
# and reuse the on-disk token if still valid; otherwise delete + recreate so
# we end up with a token we can read.
RUNNER_DESC="vpa-poc-bootstrap"

token_works() {
  local tok="$1"
  # Verify by calling /runners/verify which accepts the runner auth token.
  local code
  code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "$API/runners/verify" \
            --data-urlencode "token=$tok")"
  [[ "$code" == "200" ]]
}

create_runner() {
  log "creating project-scoped runner ($RUNNER_DESC) for project $PROJECT_ID"
  local resp
  resp="$(curl -fsS "${auth[@]}" -X POST "$API/user/runners" \
            -d "runner_type=project_type" \
            -d "project_id=$PROJECT_ID" \
            --data-urlencode "description=$RUNNER_DESC" \
            --data-urlencode "tag_list=$RUNNER_TAG" \
            -d "run_untagged=false" \
            -d "locked=false" 2>>"$DEBUG_LOG")" \
    || die "runner create failed; see $DEBUG_LOG"
  local tok
  tok="$(echo "$resp" | jq -r .token)"
  [[ -n "$tok" && "$tok" != "null" ]] || die "no runner token in response: $resp"
  printf '%s' "$tok" > "$RUNNER_TOKEN_FILE"
  chmod 0600 "$RUNNER_TOKEN_FILE"
}

# Find existing runner with our description on this project, if any.
existing_runner_id="$(curl -fsS "${auth[@]}" "$API/projects/$PROJECT_ID/runners?per_page=100" \
                      | jq -r --arg d "$RUNNER_DESC" '.[] | select(.description==$d) | .id' | head -n1 || true)"

if [[ -n "$existing_runner_id" && -s "$RUNNER_TOKEN_FILE" ]] \
   && token_works "$(cat "$RUNNER_TOKEN_FILE")"; then
  log "reusing existing runner id=$existing_runner_id (token in $RUNNER_TOKEN_FILE)"
else
  if [[ -n "$existing_runner_id" ]]; then
    log "deleting stale runner id=$existing_runner_id (no usable cached token)"
    curl -fsS "${auth[@]}" -X DELETE "$API/runners/$existing_runner_id" >/dev/null \
      || warn "could not delete runner $existing_runner_id"
  fi
  create_runner
fi

log "bootstrap complete:"
log "  project id:      $PROJECT_ID  ($PROJECT_PATH)"
log "  PAT cached at:   $PAT_FILE"
log "  runner token:    $RUNNER_TOKEN_FILE"
log "  in-cluster URL:  $(cat "$ROOT/.cache/gitlab-internal-url" 2>/dev/null || echo 'unknown')"
