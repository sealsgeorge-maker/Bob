# VPA + JobGroup prototype for the Kubernetes executor

## Problem

The Kubernetes Vertical Pod Autoscaler (VPA) needs a controller-style target with
a stable identity (a `targetRef` with a `Scale` subresource, or a workload that the
VPA recommender can read history for). CI job pods are the opposite of that:

* one pod per job, names are unique (`runner-<token>-project-<id>-concurrent-<n>-build-<id>`),
* pods are deleted when the job finishes,
* the VPA recommender keys its history off `targetRef`, not off labels,
* you can not `targetRef` a single pod, and pointing a VPA at a `Pod` is rejected.

So nothing carries the recommendation from one run of a job to the next. We need a
custom resource that gives "the same job, run again" a stable identity, and a way
for the VPA recommender to attribute pod resource samples to that identity.

## The identity

The natural key for "this is the same logical CI job across runs" on the runner side is

    (project_id, job_name)

`pipeline_id`, `job_id`, `ref` all change every run. `project_id + job_name` does not.
Branch matters in practice (a `test:linux` on `main` and on a feature branch are
different workloads in terms of resource use), but for the v1 prototype we key on
`(project_id, job_name)` and leave ref as a future axis.

We hash the job name so that the resulting Kubernetes object name is RFC1123-compatible
and bounded in length. The resource name is

    jg-<project_id>-<sha256(job_name)[:10]>

The full job name is preserved as a label/annotation for humans.

## The JobGroup

A `JobGroup` is a stable, per-(project, job-name) Kubernetes object that VPA can
target. We considered three forms:

| Form | Pros | Cons |
|---|---|---|
| Custom CRD with `/scale` subresource | clean type, status fields, no overload | **Doesn't work on GKE-managed VPA**: the GKE recommender fork only resolves a hardcoded list of well-known kinds (Deployment, RS, STS, DS, Job, CronJob, RC), even though `*/scale` RBAC permits it. Verified empirically: VPA reports `"No pods found."` for our CRD while an identical Deployment+VPA in the same namespace produces a recommendation. |
| `batch/v1 Job` | well-known to VPA | semantic mismatch — a Job *runs*; we want a never-running placeholder |
| **`apps/v1 Deployment` with `replicas: 0`** | works on every VPA, including GKE-managed; cheap; ReplicaSet is idle | Deployment is overloaded |

We pick the Deployment form. The Deployment is named `jg-<project_id>-<hash(job_name)[:10]>`
and has selector / label `ci.gitlab.com/jobgroup-name: <name>`. It is created by
the runner before the first job in that group ever runs and is otherwise inert
(replicas always 0, never reconciled by anything). Its only purpose is to be a
VPA `targetRef`.

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: jg-1234-ab12cd34ef
  namespace: gitlab-ci
  labels:
    ci.gitlab.com/project-id: "1234"
    ci.gitlab.com/job-name-hash: "ab12cd34ef"
    ci.gitlab.com/managed-by: gitlab-runner
  annotations:
    ci.gitlab.com/job-name: "test:rspec"
    ci.gitlab.com/project-full-path: "iwiedler/demo"
spec:
  replicas: 0
  selector:
    matchLabels:
      ci.gitlab.com/jobgroup-name: jg-1234-ab12cd34ef
  template:
    metadata:
      labels:
        ci.gitlab.com/jobgroup-name: jg-1234-ab12cd34ef
    spec:
      # never templated into a pod, replicas=0
      containers:
        - name: placeholder
          image: registry.k8s.io/pause:3.10
```

The associated `VerticalPodAutoscaler` is created at the same time:

```yaml
apiVersion: autoscaling.k8s.io/v1
kind: VerticalPodAutoscaler
metadata:
  name: jg-1234-ab12cd34ef
  namespace: gitlab-ci
spec:
  targetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: jg-1234-ab12cd34ef
  updatePolicy:
    updateMode: "Off"   # we apply the recommendation ourselves at pod-create time
```

We set `updateMode: Off` because:
* `Auto` evicts pods to resize them — useless for short-lived CI pods,
* `Initial` only injects on pod *create*, but goes through VPA's admission webhook
  which only matches pods created via a controller it knows. Standalone pods may
  not match.
* Doing it ourselves at `setupBuildPod` time gives us full control of the policy:
  use the recommendation when present, otherwise fall back to the runner config
  defaults, capped by `KUBERNETES_*_LIMIT_OVERWRITE_MAX_ALLOWED`.

The optional CRD form lives in `manifests/jobgroup-crd.yaml` for reference and
for non-GKE clusters where upstream VPA is in use; the prototype's runtime path
is Deployment-only.

## Linking pods to JobGroups

VPA matches pods to a target via the `targetRef`'s selector (for known kinds:
`Deployment.Spec.Selector`). Selector matching is by labels, not ownerRefs. So
the minimum requirement is that the pod carries the right label:

```
ci.gitlab.com/jobgroup-name: jg-1234-ab12cd34ef
```

The runner adds this label to the pod (and to every container in the pod template,
automatically by virtue of pod-level metadata). VPA's recommender then attributes
the pod's CPU/memory samples to the JobGroup-Deployment.

### Avoiding ReplicaSet adoption

A Deployment with selector `ci.gitlab.com/jobgroup-name=jg-X` and `replicas: 0`
creates an idle ReplicaSet whose selector also matches our job pods. The ReplicaSet
controller will try to *adopt* orphan pods matching its selector and then *delete*
them to maintain `replicas: 0`. This is fatal.

The fix is well-defined: we set a `controller: true` `ownerReference` on every
job pod pointing at the JobGroup-Deployment. With a non-nil controller ref, the
ReplicaSet's adoption code skips the pod ("already controlled"). Pod deletion
follows the JobGroup-Deployment lifetime: when an admin removes the Deployment
(rare), pods cascade-delete; in normal operation the Deployment outlives many
run cycles of pods.

The ownerRef is set in addition to whatever cleanup ownership the runner already
uses; it is the *only* `controller: true` owner. The runner's existing cleanup
logic (helper configmap owned by pod, etc.) is unaffected.

## Where each piece lives

| Piece | Owner | Why |
|---|---|---|
| VPA install (recommender, updater, admission-controller) | out-of-band (cluster admin) | on GKE: a single addon flag; on bare K8s: upstream manifests |
| ensure JobGroup-Deployment + VPA exist for `(project_id, job_name)` | runner (in-process, in the executor) | only the runner has `(project_id, job_name)`; idempotent get-or-create |
| set `controller: true` ownerRef on pod → JobGroup-Deployment | runner | required to block ReplicaSet adoption |
| add `ci.gitlab.com/jobgroup-name` label to pod | runner | how VPA matches pods to the target |
| read VPA recommendation, apply to pod spec | runner (in-process, in the executor, *before* pod create) | gives the runner full control of the policy; avoids `updateMode: Initial` admission-webhook-only path |
| project per-container recommendations onto pod-level resources when the user opted into pod-level sizing | runner (sum + clamp at pod limits) | VPA's recommendation API is per-container; pod-level is the runner's responsibility |
| optional: `JobGroup` CRD + tiny controller | out-of-band, not in the prototype | only useful on VPA distributions that resolve `/scale` on arbitrary CRDs (i.e. upstream VPA on bare K8s). Skipped for GKE-compatible v1. |

Splitting it this way means gitlab-runner ships:
1. config flags to enable the integration and point at the JobGroup API,
2. a tiny client to GET-or-CREATE the JobGroup,
3. a tiny client to read the most recent VPA recommendation for that JobGroup,
4. logic in `setupBuildPod` to plumb both into the pod spec.

The CRD, the controller that satisfies `/scale`, and VPA itself are installed once
per cluster, the same way you install metrics-server or cert-manager.

## Remote cluster considerations

The runner pod and the job pod can be in different clusters. The runner today
assumes a single `kubeClient` from its kubeconfig. For VPA we need to talk to the
*target* cluster (where the job pods run), not the runner's own cluster, to:

* GET/CREATE JobGroups,
* read VPA recommendations.

The existing `[runners.kubernetes]` config block already configures the target
cluster. So: same kubeconfig, new client (a dynamic / typed client built off the
same `restConfig`). No new credentials, no new connectivity.

For the prototype we co-locate everything on `gvisor-test`, which sidesteps the
cross-cluster concern but keeps the code path generic (we always go through the
runner's existing kubeClient builder).

## Minimum viable prototype (this branch)

End-to-end demo:

1. Provision (Terraform) a GCS bucket, an Artifact Registry repo, a service
   account in `iwiedler-027904eb`. (Light. The cluster already exists.)
2. Install on `gvisor-test`:
   * GKE-managed VPA addon (`gcloud container clusters update --enable-vertical-pod-autoscaling`).
     GKE runs recommender/updater/admission-controller as control-plane components,
     so we don't host or upgrade them.
   * the `JobGroup` CRD (`/scale` subresource is served by kube-apiserver itself,
     no controller needed for the prototype)
   * GitLab (Helm) with `global.ingress.enabled=false` — we hit it over
     ClusterIP from the runner and via `kubectl port-forward` for humans, so
     no ingress, no public TLS, no cert-manager.
   * GitLab Runner (Helm) using a custom image built from this branch
3. A bootstrap script that, against the freshly installed GitLab:
   * creates a root user token,
   * creates a project,
   * pushes a `.gitlab-ci.yml` that defines a job with deterministic resource use
     (something like `stress-ng --vm 1 --vm-bytes 256M --timeout 30s`),
   * triggers a pipeline,
   * waits for it to finish,
   * runs it again,
   * verifies the second run's pod has VPA-injected resources matching what we
     observed in the first run.

All of the above is one `make all` from `prototypes/vpa-jobgroup/`.

## Pod-level resources

Kubernetes 1.32 added pod-level resources (`pod.spec.resources`). The runner
already supports them via the existing `pod_cpu_request` / `pod_memory_request`
/ `pod_cpu_limit` / `pod_memory_limit` config knobs.

### Upstream VPA is incompatible with pod-level resources today

This is documented, with the specific failure modes, in the upstream VPA
README (merged Oct 2025, [PR #8652](https://github.com/kubernetes/autoscaler/pull/8652)):

> At the moment, VPA is not compatible with workloads that define pod-level
> `resources` stanzas. [...] Users of VPA may encounter the following issues:
> * When the admission-controller tries to set a container-level limit higher
>   than the pod-level limit, the operation is prohibited, and the pod will
>   not be created.
> * When the admission-controller tries to set the newly recommended
>   container-level requests, their total value cannot exceed the pod-level
>   request or limit. [...] the pod will fail to be created.

The in-flight enhancement proposal is [AEP-7571](https://github.com/kubernetes/autoscaler/pull/8586)
(open, not merged). VPA's API output stays per-container in every shipped
version; on GKE-managed VPA the recommender is oblivious to pod-level
resources entirely.

### Why our design dodges both upstream failure modes

Our design uses `updateMode: Off` (VPA's admission controller never
mutates the pod) and applies the recommendation in the runner:

1. Per-container recommendations are written to the container specs first,
   clamped at the per-container limits. **Container limits are never
   modified** — dodges upstream failure #1 ("container-level limit higher
   than the pod-level limit").
2. The recommendations are then projected onto pod-level requests via the
   `pod_aggregation` heuristic (default: sum) and written to
   `configurationOverwrites.podRequests`, which becomes
   `pod.spec.resources.requests`. By construction (we floor the projection
   at the container-request sum), pod-level requests ≥ sum of container
   requests. **Dodges upstream failure #2** ("total of container-level
   requests cannot exceed the pod-level request").
3. Pod-level requests are clamped at pod-level limits, the same way
   container requests are clamped at container limits. **Pod-level limits
   are never modified** — limits are policy.

A log line `VPA: pod-level requests <- cpu=..., memory=... [aggregation=sum]`
is emitted in the job trace when this projection happens. Verified live:
see the "Run-time observations" section of [`README.md`](README.md).

### The pod-level projection is a heuristic, not a recommendation

VPA's per-container `target` is the recommended size for *each container
individually*, computed from per-container CPU/memory histograms over each
container's busy windows. VPA does not expose a pod-aggregate histogram,
so whatever we write to pod-level is necessarily an estimate over the
per-container numbers, with one of two failure modes depending on how we
aggregate:

| Aggregation | Failure mode | When it happens |
|---|---|---|
| `sum` (default) | over-allocates pod-level requests; pods reserve more node CPU/RAM than they ever concurrently use; pure scheduling-density / cost cost | containers run near-sequentially, e.g. CI build vs. helper |
| `max` | under-allocates pod-level requests when containers do peak concurrently; pod-level cgroup throttles each container below its individual recommendation | concurrent containers (services, sidecars that stay busy) |

A correct pod-level recommendation would require **a pod-level histogram
of aggregate CPU+memory usage**, sampled by the runner against the kubelet
or `metrics.k8s.io` and binned per JobGroup. That's a fair amount of
machinery (sampler, persistent histogram store, recommender) that
essentially rebuilds VPA at the pod level. We didn't go there for the
prototype; we expose the choice between `sum` and `max` and document the
trade-off honestly.

#### AEP-7571 does not fix this either

It's tempting to say "this is fine, when [AEP-7571](https://github.com/kubernetes/autoscaler/pull/8586)
lands upstream we'll just read the pod-level recommendation from VPA and
throw this projection away." That's not what the proposal actually does.
From AEP-7571 § Recommender:

> Implement a new function that calculates pod-level recommendations when
> the `mode` field is set to `Auto` by the user in the
> `spec.resourcePolicy.podPolicies` stanza. **The calculation loops through
> all container-level recommendations and sums values of the same type.**
> For example, summing all container-level targets produces the pod-level
> target.

The upstream proposal standardizes the sum heuristic; it does not compute
from a true pod-aggregate histogram. So even after AEP-7571 lands and GKE
adopts it, the sequential-container over-allocation remains, just
computed inside VPA instead of inside the runner.

What actually changes when AEP-7571 ships is the integration surface: VPA
would expose `status.recommendation.podRecommendations` directly, and the
runner would read that field instead of computing the projection. The
*correctness* of the resulting pod-level number is identical to our
default `sum` aggregation today.

A *real* pod-aggregate-histogram recommender is not on the upstream
roadmap that we can find. If/when we want one, it has to live in the
runner or in a separate component we own.

## Out of scope for the prototype

* per-branch identity (would extend the key to `(project_id, job_name, ref)`)
* cross-cluster credentials separate from the existing kubeClient
* user-facing config to *opt out* per project / per job (just a feature flag for now)
* upstream VPA install via runner's own helm chart (we install it separately)
* Windows runners (Linux only)
* **Retention / GC of stale JobGroups** — see below.

## Follow-up: retention

JobGroup-Deployments and their VPAs are created lazily on first use and never
garbage collected. A long-lived runner against a churny project will accumulate
dead JobGroups for renamed or removed CI jobs.

Proposed cleanup paths, in order of preference:

1. **Out-of-band sweeper.** A small Deployment in the cluster (or a CronJob)
   lists `Deployments` with `ci.gitlab.com/managed-by=gitlab-runner`, joins
   against pods and VPA status, and deletes those whose VPA has produced no
   new recommendation in N days *and* have zero matching pods. No write
   amplification on the runner; needs cluster-wide list permissions.

2. **`lastUsedAt` annotation maintained by the runner.** EnsureTarget would
   PATCH a `ci.gitlab.com/last-used-at` annotation on the Deployment on every
   hit. Then the sweeper just reads timestamps. Simpler sweeper, but every job
   pays one extra write (1 RTT to apiserver per job start). Probably acceptable
   in practice but measurable.

3. **Owner reference from JobGroup-Deployment to a per-project parent
   resource.** When the project is deleted, GC cascades. Doesn't help with
   removed jobs within a still-existing project; would have to combine with
   one of the above.

A `TODO(retention)` is in `executors/kubernetes/internal/vpa/manager.go` near
`EnsureTarget` so this isn't lost.
