# VPA + JobGroup prototype for the Kubernetes executor

End-to-end working prototype of VerticalPodAutoscaler-driven sizing for CI
build pods on the GitLab Runner Kubernetes executor.

## TL;DR

```bash
cd prototypes/vpa-jobgroup
make all          # provision + install + bootstrap + verify
```

`make all` runs every step, all idempotent, and ends with `PASS 8/8 checks`.

To attach to the live tmux session that drives all of this:

```bash
tmux attach -t vpa-poc
```

## What this proves

- VPA can provide stable, cross-run resource recommendations for ephemeral CI
  job pods, on a stock GKE cluster, without writing a single new controller
  or admission webhook.
- The runner-side code change is small (one new package + ~30 lines of
  integration in `executors/kubernetes/kubernetes.go`).
- The cluster-side prerequisites are minimal: the GKE-managed VPA addon, plus
  one Role + RoleBinding for the runner ServiceAccount to manage Deployments
  and VPAs in the CI namespace.

## Read first

- [`DESIGN.md`](DESIGN.md) — architecture, the (project, job-name) identity,
  why a `Deployment` instead of a custom CRD, where each piece lives.
- [`FEASIBILITY.md`](FEASIBILITY.md) — the empirical results that drove the
  CRD-vs-Deployment decision. GKE-managed VPA does not resolve `/scale` on
  arbitrary CRDs; a `Deployment` with `replicas: 0` does the job.

## Code under `gitlab-runner` (outside this dir)

| File | Change |
|---|---|
| `executors/kubernetes/internal/vpa/types.go` | new \u2014 minimal VPA API types (no upstream dep) |
| `executors/kubernetes/internal/vpa/manager.go` | new \u2014 `Manager.EnsureTarget()`, deterministic JobGroup naming |
| `executors/kubernetes/internal/vpa/manager_test.go` | new \u2014 unit tests for naming, idempotency, recommendation parsing |
| `executors/kubernetes/vpa.go` | new \u2014 executor-side hook: build the manager, ensure target, apply recommendation |
| `executors/kubernetes/kubernetes.go` | edited \u2014 4 lines wiring the above into Prepare + setupBuildPod |
| `common/config.go` | edited \u2014 new `[runners.kubernetes.vpa]` config block |

## Run-time observations from the live test

A single `stress --cpu 1 --vm-bytes 256M --timeout 60s` job, run repeatedly:

| Run | VPA recommendation (build) | Pod requests applied |
|-----|----------------------------|----------------------|
| 1 (cold) | (none yet)             | runner config defaults |
| 2 | cpu=20m, memory=32Mi (floor)  | cpu=20m, memory=32Mi |
| 3 | cpu=1155m, memory=227Mi       | **cpu=1, memory=227Mi** (clamped at container limit) |
| 4 | cpu=730m, memory=227Mi        | cpu=730m, memory=227Mi |

The clamp event is logged in the job trace:

```
VPA: build cpu recommendation 1155m exceeds configured limit 1, clamping
VPA: build requests <- cpu=1, memory=227Mi
```

### Pod-level resources

When any of `pod_cpu_*` / `pod_memory_*` is set in the runner config, the
runner sums per-container recommendations and writes them to
`pod.spec.resources.requests`. VPA itself only outputs per-container
recommendations — projecting them to pod-level is the runner's job. Verified
live on the demo job:

| Field | Value | Source |
|---|---|---|
| `pod.spec.resources.requests` | `cpu=755m`, `memory=259Mi` | sum of build (730m/227Mi) + helper (25m/32Mi) |
| `pod.spec.resources.limits`   | `cpu=3`, `memory=3Gi`    | runner config (`pod_cpu_limit=3`, `pod_memory_limit=3Gi`) |
| `containers[build].requests`  | `cpu=730m`, `memory=227Mi`| VPA recommendation |
| `containers[build].limits`    | `cpu=2`, `memory=2Gi`    | runner config (`cpu_limit=2`) |
| `containers[helper].requests` | `cpu=25m`, `memory=32Mi` | VPA recommendation |
| `containers[helper].limits`   | `cpu=1`, `memory=512Mi`  | runner config |

All clamping respects the user's limits (per-container *and* pod-level).
Limits are policy and never modified.

## Repository layout

```
prototypes/vpa-jobgroup/
\u251c\u2500\u2500 DESIGN.md
\u251c\u2500\u2500 FEASIBILITY.md
\u251c\u2500\u2500 Makefile
\u251c\u2500\u2500 helm/
\u2502   \u251c\u2500\u2500 gitlab-values.yaml      # minimal self-managed GitLab
\u2502   \u2514\u2500\u2500 runner-values.yaml      # patched runner image + [runners.kubernetes.vpa] block
\u251c\u2500\u2500 manifests/
\u2502   \u251c\u2500\u2500 jobgroup-crd.yaml       # reference only \u2014 not used at runtime
\u2502   \u2514\u2500\u2500 runner-rbac.yaml        # cross-namespace RBAC for the runner SA
\u251c\u2500\u2500 scripts/
\u2502   \u251c\u2500\u2500 10-tf-apply.sh          # GCP \u2014 Artifact Registry + IAM
\u2502   \u251c\u2500\u2500 20-cluster-base.sh      # GKE VPA addon + namespaces + RBAC
\u2502   \u251c\u2500\u2500 30-gitlab.sh            # GitLab Helm install
\u2502   \u251c\u2500\u2500 35-runner-image.sh      # cross-compile + Cloud Build push to AR
\u2502   \u251c\u2500\u2500 40-bootstrap-project.sh # demo project + .gitlab-ci.yml + runner token
\u2502   \u251c\u2500\u2500 45-trigger-job.sh       # fire one pipeline
\u2502   \u251c\u2500\u2500 50-runner.sh            # gitlab-runner Helm install with patched image
\u2502   \u251c\u2500\u2500 70-verify.sh            # assertions about JobGroups, VPAs, pods, ownerRefs
\u2502   \u251c\u2500\u2500 99-teardown.sh          # destroy everything
\u2502   \u2514\u2500\u2500 lib.sh                  # shared env + helpers
\u251c\u2500\u2500 ci-fixtures/
\u2502   \u2514\u2500\u2500 .gitlab-ci.yml          # the test pipeline
\u251c\u2500\u2500 terraform/
\u2502   \u2514\u2500\u2500 main.tf
\u251c\u2500\u2500 runner-image.Dockerfile     # tiny Dockerfile used by Cloud Build
\u2514\u2500\u2500 sub-agents/                 # task briefings + status notes from delegated work
```

## Reconciliation loop

Every script is idempotent. Re-running `make reconcile` after a code edit:

1. terraform: `apply` is no-op,
2. cluster-base: GKE addon already on, namespaces / RBAC reapplied,
3. runner-image: rebuilds the binary + pushes a new image (same tag) to AR,
4. project: GET-or-create the project / token / file,
5. runner: `helm upgrade` rolls a new pod that pulls the freshly-built image
   (because we set `imagePullPolicy: Always`).

So the inner loop while iterating on the runner code is:

```bash
# edit code under executors/kubernetes/internal/vpa/
make runner-image runner trigger
sleep 60
make verify
```

## Teardown

```bash
make teardown
```

Removes the Helm releases, the namespaces, the Terraform-managed GCP
resources, and clears local caches. Leaves the GKE VPA addon enabled (it's
per-cluster and re-enabling takes ~5 minutes; harmless to leave on).

## Known limitations / follow-ups

See "Out of scope for the prototype" and "Follow-up: retention" in
[`DESIGN.md`](DESIGN.md). Briefly:

- No GC of stale JobGroup-Deployments (annotated `TODO(retention)` in
  `executors/kubernetes/internal/vpa/manager.go`).
- Identity is `(project_id, job_name)`. Per-branch identity (adding `ref`)
  is a one-line change in `JobGroupName` if needed.
- Service containers are not VPA-managed by default. The `applied_containers`
  config knob accepts service names but the runner side that propagates them
  to per-service requests/limits isn't wired.
- The `JobGroup` CRD form is preserved in `manifests/jobgroup-crd.yaml` for
  clusters running upstream VPA, where `/scale` on arbitrary CRDs works.
- Cross-cluster runner / target separation: the manager uses the runner's
  existing `kubeClient` and a dynamic client built from the same `restConfig`.
  Swapping in a separate target-cluster client is a one-place change in
  `executor.newVPAManager`.
