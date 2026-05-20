@josephburnett took a stab at this. Two things worth knowing before going further:

1. **GKE-managed VPA's recommender only resolves `targetRef` against a hardcoded list of well-known kinds** (Deployment, ReplicaSet, StatefulSet, etc.) — a custom CRD with a `/scale` subresource gets ignored. Workaround: use a `Deployment{replicas: 0}` per (project, job-name) as the VPA target. Pods get a `controller: true` ownerRef to it so the idle ReplicaSet doesn't try to delete them.

2. **VPA is [documented as incompatible](https://github.com/kubernetes/autoscaler/pull/8652) with pod-level resources.** [AEP-7571](https://github.com/kubernetes/autoscaler/pull/8586) is the in-flight proposal, but worth reading first: its pod-level recommendation is just a sum of per-container targets. For sequential containers (build vs helper) sum over-allocates, since each container's target reflects its own busy window. AEP-7571 standardizes the heuristic; it doesn't compute from a true pod-aggregate histogram.

Prototype on this branch: https://gitlab.com/gitlab-org/gitlab-runner/-/tree/prototype/vpa-jobgroup. Uses `updateMode: Off` and applies the recommendation runner-side, which sidesteps the pod-level apiserver issues. Plumbing is verified end-to-end on a GKE cluster: recommendations flow into the pod, pods come up valid.

But "valid pods" isn't "correctly-sized pods". The pod-level number is still a sum heuristic and I don't have data yet on how badly it overshoots for real CI workloads — only stress-ng. Before this is worth deploying we'd want to measure actual concurrent peak vs sum on representative jobs and know whether the overshoot is 10% or 2x. If it's bad enough we either need a real pod-level histogram (not on any upstream roadmap I can find) or to fork.

What's the bar you'd want to see hit before considering this useful?
