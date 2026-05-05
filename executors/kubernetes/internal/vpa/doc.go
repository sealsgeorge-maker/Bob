// Package vpa drives the runner's optional integration with the cluster's
// VerticalPodAutoscaler. The integration is opt-in via the
// [runners.kubernetes.vpa] config block.
//
// # Architecture
//
// VPA needs a stable, durable target for each logical CI job so its
// recommender can accumulate per-(project, job-name) history across the
// short-lived pods that actually run the job. We use a per-(project,
// job-name) Deployment with replicas=0 ("JobGroup") in the CI namespace as
// that target. The runner ensures the Deployment + a matching VPA exist
// before each job, labels the build pod with
// `ci.gitlab.com/jobgroup-name=<name>`, and sets a controller=true ownerRef
// from the pod to the Deployment. The label is what VPA matches; the
// ownerRef stops the idle ReplicaSet under the Deployment from adopting and
// deleting the pod.
//
// We chose a Deployment rather than a custom CRD with a /scale subresource
// because GKE-managed VPA's recommender only resolves targetRefs against a
// hardcoded list of well-known kinds (Deployment, ReplicaSet, StatefulSet,
// DaemonSet, Job, CronJob, ReplicationController), even though its RBAC
// includes `*/scale get`. A CRD-based design verified clean on the
// apiserver but produced "No pods found" from VPA in practice.
//
// # Recommendation application
//
// The VPA is created with updateMode: Off so its admission controller never
// mutates pods. Instead, the runner reads the recommendation at pod-create
// time and applies it to the in-memory pod template:
//
//   - per-container `target` becomes container.resources.requests, capped
//     at the user-configured container limit (limits are policy and never
//     modified);
//   - when the user has set any pod-level resources knob, per-container
//     recommendations are projected onto pod.spec.resources.requests via
//     the configured aggregation (sum or max), capped at the
//     user-configured pod-level limit.
//
// This sidesteps the two upstream-documented incompatibilities of VPA with
// pod-level resources (admission controller setting container limits above
// the pod limit, or container requests whose sum exceeds the pod request);
// see https://github.com/kubernetes/autoscaler/pull/8652. We dodge both by
// applying ourselves before the pod is submitted, never modifying limits,
// and ensuring pod-level requests are >= sum of container requests by
// construction.
//
// # Heuristic limit
//
// VPA's API only exposes per-container recommendations. Projecting them to
// a single pod-level number (whether by us or by AEP-7571 inside VPA) is a
// heuristic: sum over-allocates when containers run sequentially, max
// under-allocates when they run concurrently. A truly correct pod-level
// recommendation would require a pod-aggregate histogram, which neither
// VPA nor any current upstream proposal computes.
package vpa
