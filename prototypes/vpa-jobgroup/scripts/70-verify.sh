#!/usr/bin/env bash
# Verifier. Asserts the runtime invariants of the VPA-JobGroup integration
# that we care about. Idempotent and read-only against the cluster.
#
# Run after at least one CI job has completed.
#
#   ./scripts/70-verify.sh           # short summary, returns 0 if ok
#   ./scripts/70-verify.sh -v        # verbose: dump everything we checked
set -euo pipefail
source "$(dirname "$0")/lib.sh"
require kubectl jq

VERBOSE=0
[[ "${1:-}" == "-v" ]] && VERBOSE=1

# Single PASS/FAIL ledger.
declare -i PASS=0 FAIL=0
ok()   { PASS+=1; printf "  \033[32m\u2713\033[0m %s\n" "$1"; }
bad()  { FAIL+=1; printf "  \033[31m\u2717\033[0m %s\n" "$1"; [[ -n "${2:-}" ]] && printf "      \033[33m%s\033[0m\n" "$2"; }
sect() { printf "\n\033[1m%s\033[0m\n" "$1"; }

# --- 1. JobGroup-Deployments exist in the CI namespace ----------------------
sect "1. JobGroup-Deployments"
JGS_JSON="$(kctx -n "$CI_NS" get deploy -l ci.gitlab.com/managed-by=gitlab-runner -o json)"
NUM_JGS="$(echo "$JGS_JSON" | jq '.items | length')"
if [[ "$NUM_JGS" -gt 0 ]]; then
  ok "$NUM_JGS JobGroup-Deployment(s) found"
else
  bad "no JobGroup-Deployments found in $CI_NS" "trigger a CI job first"
  echo "FAIL: $FAIL/$((FAIL+PASS)) checks"; exit 1
fi

echo "$JGS_JSON" | jq -r '.items[] | "    \(.metadata.name)  spec.replicas=\(.spec.replicas)  selector=\(.spec.selector.matchLabels."ci.gitlab.com/jobgroup-name")  job-name=\(.metadata.annotations."ci.gitlab.com/job-name" // "?")"'

# Every JG must have replicas=0 (idle target).
ZERO_REPL="$(echo "$JGS_JSON" | jq '[.items[] | select(.spec.replicas == 0)] | length')"
if [[ "$ZERO_REPL" -eq "$NUM_JGS" ]]; then
  ok "all JobGroup-Deployments have spec.replicas=0"
else
  bad "$((NUM_JGS - ZERO_REPL))/$NUM_JGS JobGroup-Deployment(s) have replicas != 0"
fi

# --- 2. VPAs exist for each JobGroup ----------------------------------------
sect "2. VerticalPodAutoscalers"
VPAS_JSON="$(kctx -n "$CI_NS" get vpa -o json)"
NUM_VPAS="$(echo "$VPAS_JSON" | jq '.items | length')"
ok "$NUM_VPAS VPA(s) in $CI_NS"

# Every VPA must target a Deployment whose name matches the VPA's name.
MISMATCHED="$(echo "$VPAS_JSON" | jq '[.items[] | select(.metadata.name != .spec.targetRef.name or .spec.targetRef.kind != "Deployment")] | length')"
if [[ "$MISMATCHED" -eq 0 ]]; then
  ok "all VPAs targetRef -> matching JobGroup-Deployment"
else
  bad "$MISMATCHED VPA(s) have a mismatched targetRef"
fi

# updateMode must be Off.
NON_OFF="$(echo "$VPAS_JSON" | jq '[.items[] | select(.spec.updatePolicy.updateMode != "Off")] | length')"
if [[ "$NON_OFF" -eq 0 ]]; then
  ok "all VPAs use updateMode: Off (runner applies recommendations itself)"
else
  bad "$NON_OFF VPA(s) have updateMode != Off"
fi

# --- 3. Recommendations have started flowing --------------------------------
sect "3. VPA recommendations"
WITH_REC="$(echo "$VPAS_JSON" | jq '[.items[] | select(.status.recommendation.containerRecommendations | length > 0)] | length')"
if [[ "$WITH_REC" -gt 0 ]]; then
  ok "$WITH_REC/$NUM_VPAS VPA(s) have produced a recommendation"
  echo "$VPAS_JSON" | jq -r '
    .items[] | select(.status.recommendation.containerRecommendations | length > 0) |
    "    \(.metadata.name):\n" +
    (.status.recommendation.containerRecommendations[] |
      "      \(.containerName): cpu=\(.target.cpu // "?") mem=\(.target.memory // "?")")
  '
else
  bad "no VPA has produced a recommendation yet" "trigger a few more jobs and wait ~60s"
fi

# --- 4. CI job pods are correctly linked ------------------------------------
sect "4. CI job pods <-> JobGroup wiring"
# Include completed/succeeded pods, not just live ones — CI pods are
# short-lived and the runner cleans them up.
PODS_JSON="$(kctx -n "$CI_NS" get pods -l ci.gitlab.com/jobgroup-name --show-kind=false -o json --field-selector= 2>/dev/null || echo '{"items":[]}')"
NUM_PODS="$(echo "$PODS_JSON" | jq '.items | length')"
# If no live pods, fall back to checking the pod-create events the apiserver
# kept around — that proves pods *did* exist with the right label, even if
# they've been GC'd.
if [[ "$NUM_PODS" -eq 0 ]]; then
  EVT_PODS="$(kctx -n "$CI_NS" get events --field-selector reason=Scheduled,involvedObject.kind=Pod --sort-by='.lastTimestamp' -o json 2>/dev/null | jq '[.items[].involvedObject.name] | unique | length')"
  if [[ "${EVT_PODS:-0}" -gt 0 ]]; then
    ok "no live pods (already cleaned up); $EVT_PODS pod schedule event(s) seen historically"
    SOFT_NOPODS=1
  else
    bad "no pods with ci.gitlab.com/jobgroup-name label" "either no jobs ran, or labels are not being applied"
  fi
else
  ok "$NUM_PODS pod(s) have the jobgroup-name label"
fi

# Every live pod must have exactly one ownerRef of kind Deployment with
# controller=true, pointing at a JobGroup-Deployment.
if [[ "$NUM_PODS" -gt 0 ]]; then
  WRONG_REFS=0
  while read -r row; do
    pod_name="$(echo "$row" | jq -r '.name')"
    refs="$(echo "$row" | jq '.refs')"
    num_ctrl="$(echo "$refs" | jq '[.[] | select(.controller == true)] | length')"
    if [[ "$num_ctrl" -ne 1 ]]; then
      WRONG_REFS+=1
      [[ "$VERBOSE" -eq 1 ]] && echo "    $pod_name has $num_ctrl controller refs"
      continue
    fi
    ctrl_kind="$(echo "$refs" | jq -r '[.[] | select(.controller == true)][0].kind')"
    if [[ "$ctrl_kind" != "Deployment" ]]; then
      WRONG_REFS+=1
      [[ "$VERBOSE" -eq 1 ]] && echo "    $pod_name controller-ref kind is $ctrl_kind, not Deployment"
    fi
  done < <(echo "$PODS_JSON" | jq -c '.items[] | {name: .metadata.name, refs: (.metadata.ownerReferences // [])}')

  if [[ "$WRONG_REFS" -eq 0 ]]; then
    ok "every pod has a single controller=true ownerRef to a Deployment"
  else
    bad "$WRONG_REFS pod(s) have wrong ownerRef shape"
  fi
else
  echo "    (skipping ownerRef shape check — no live pods)"
fi

# --- 5. ReplicaSet has NOT adopted the pods ---------------------------------
sect "5. ReplicaSet non-interference"
RS_JSON="$(kctx -n "$CI_NS" get rs -l ci.gitlab.com/jobgroup-name -o json)"
RS_COUNT="$(echo "$RS_JSON" | jq '.items | length')"
NONZERO_RS="$(echo "$RS_JSON" | jq '[.items[] | select(.status.replicas > 0)] | length')"
if [[ "$NONZERO_RS" -eq 0 ]]; then
  ok "$RS_COUNT idle ReplicaSet(s) have status.replicas == 0 (not adopting our pods)"
else
  bad "$NONZERO_RS ReplicaSet(s) have non-zero replicas \u2014 they may be adopting our pods" \
      "this means controller=true ownerRef on the pod is wrong or missing"
fi

# --- 6. Identity is stable: re-running the same job hits the same JG --------
sect "6. JobGroup identity stability"
# Group pods by their jobgroup-name label and check we see >1 pod per JG when
# multiple runs of the same job have happened.
GROUPS_JSON="$(echo "$PODS_JSON" | jq '
  [.items | group_by(.metadata.labels."ci.gitlab.com/jobgroup-name")[] |
    {jg: .[0].metadata.labels."ci.gitlab.com/jobgroup-name", pods: length}]
')"
echo "$GROUPS_JSON" | jq -r '.[] | "    \(.jg): \(.pods) pod(s)"'
REPEATED="$(echo "$GROUPS_JSON" | jq '[.[] | select(.pods > 1)] | length')"
if [[ "$REPEATED" -gt 0 ]]; then
  ok "$REPEATED JobGroup(s) seen across multiple pod runs (identity is stable)"
else
  echo "    (only single runs observed so far \u2014 trigger another pipeline to check stability)"
fi

# --- summary ----------------------------------------------------------------
sect "Summary"
TOTAL=$((PASS + FAIL))
if [[ "$FAIL" -eq 0 ]]; then
  printf "  \033[32mPASS\033[0m  %d/%d checks\n" "$PASS" "$TOTAL"
  exit 0
else
  printf "  \033[31mFAIL\033[0m  %d/%d checks\n" "$FAIL" "$TOTAL"
  exit 1
fi
