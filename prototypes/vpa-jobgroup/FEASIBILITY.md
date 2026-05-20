# Architecture feasibility — empirical results

Date: 2026-05-05, GKE 1.35.3 cluster `gvisor-test`, VPA via GKE managed addon.

## Q1: Can a CRD with a `/scale` subresource be a VPA `targetRef`?

**No, not on GKE-managed VPA.**

Setup: a `JobGroup` CRD with `subresources.scale.{specReplicasPath, statusReplicasPath, labelSelectorPath}` declared. `kubectl get --raw /apis/.../jobgroups/jg-test/scale` returns a valid `Scale` object with `status.selector` set. A `VerticalPodAutoscaler` with `targetRef.kind: JobGroup`. A standalone pod with the matching label.

Result: VPA reports `"No recommendation provided from the recommendation engine: No pods found."` indefinitely.

A side-by-side `Deployment` in the same namespace, with the same selector and pod, gets a recommendation in ~60 seconds.

`system:gke-vpa-target-reader` does grant `*/scale get`, so RBAC is not the blocker. The GKE VPA fork appears to only resolve a hardcoded list of well-known kinds (Deployment, ReplicaSet, StatefulSet, DaemonSet, Job, CronJob, ReplicationController). The CRD-with-/scale path that upstream VPA documents is not implemented in this fork.

The `JobGroup` CRD manifest is preserved in `manifests/jobgroup-crd.yaml` for reference and for clusters running upstream VPA, but the prototype does not use it at runtime.

## Q2: Does a `Deployment` with `replicas: 0` work as the JobGroup target?

**Yes.**

Setup: `Deployment{replicas: 0, selector: ci.gitlab.com/jobgroup-name=jg-feasibility}`. `VerticalPodAutoscaler{targetRef: that Deployment, updatePolicy.updateMode: Off}`. Standalone pod with the matching label and `ownerReferences: [{kind: Deployment, name: jg-feasibility, controller: true, blockOwnerDeletion: false}]`.

Pod ran 60 s under load. After ~30 s the VPA produced a recommendation:

```
target: { cpu: 3m, memory: 1Mi }
upperBound: { cpu: 4975m, memory: 1441Mi }
```

After a second, heavier pod (different name, same labels and ownerRef) ran for ~120 s, the target moved to `cpu: 8m`. The recommender treated samples from both pods as belonging to the same target.

## Q3: Does the idle ReplicaSet under that Deployment interfere?

**No.**

Throughout both pod runs the ReplicaSet stayed at `replicas: 0`, did not adopt our pods (because they already had `controller: true` ownerRef pointing at the Deployment), and did not delete them. The pods completed normally.

## Conclusion

The runtime design uses a `Deployment` named `jg-<project_id>-<hash(job_name)[:10]>` with `replicas: 0` as the JobGroup. The runner sets `controller: true` ownerRef on every job pod pointing at that Deployment. VPA targets the Deployment with `updateMode: Off`; the runner reads the recommendation at pod-create time and applies it (or its own defaults) to the pod spec.
