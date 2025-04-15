---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
title: Manager Fault Tolerance
---

# GitLab Runner Fault Tolerance

Fault tolerance is a functionality of GitLab Runner that allows manager pods to resume running jobs in case of a failure, scale event, pod eviction, node preemption, or other disruptions to the Runner Manager.

For reference, see the following open issues:

- [Issue #37201: Fault Tolerance Feature - Tracking Issue](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/37201)
- [Issue #27333: When a runner restarts, don't lose track of existing running kubernetes pods](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/27333)
- [Issue #27914: Restarting the kubernetes executor results in orphaned CI jobs in a running state](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/27914)

## How it works

When GitLab Runner starts, it fetches jobs from the GitLab API. Each job's state is saved in a store that is supported by the executor (currently only File store is supported). This state includes all necessary information to resume the job if the Runner Manager restarts.

If the Runner pod is terminated for any reason (such as node failure, scaling events, or OOMKilled), it will gracefully detach from the job's pod and exit. When the Runner Manager starts up again, it checks the store for any jobs that were running during the previous session.

The store data contains:

- The job data sent from GitLab
- Execution metadata like the job's last saved state
- References to Kubernetes resources (build pod name, credentials, services)
- The log offset to avoid duplicate logs

Using this stored information, the Runner will retrieve resources from the Kubernetes API and resume sending updates back to GitLab:

- If the job is still running, the Runner reattaches to the pod and continues streaming logs and status updates to GitLab
- If the job has completed during the outage, the Runner will update its status accordingly and send any remaining logs

## Requirements

For fault tolerance to work properly:

- The job's pod must still exist when the Runner Manager restarts
- The job must not have timed out in GitLab
- Fault tolerance must be configured before the job starts running
- The executor must be a Stateful Executor (currently only Kubernetes executor with attach strategy)

Note that if the Runner Manager takes too long to restart (for example, due to a configuration error) and the pod was deleted due to [`cleanup_grace_period_seconds`](https://docs.gitlab.com/runner/executors/kubernetes/#other-configtoml-settings), the job status will not be updated in GitLab as the Job Token would have expired.

## Limitations

- **Executor Support**: Currently, only the Kubernetes executor with attach strategy supports fault tolerance
- **Store Support**: Only the File store is currently supported
- **Manager Instances**: Only one Runner Manager instance can access a specific store path
- **Log Continuity**: There might be small gaps in the job logs if the Runner Manager crashes or receives `SIGKILL` before saving the latest execution state

## Getting access

Fault Tolerance is a big change that requires changes in core GitLab Runner functionality. As such, we will be following a more cautious approach to making it generally available.

At first, Fault Tolerance will live only in the [`feature/fault-tolerance branch`](https://gitlab.com/gitlab-org/gitlab-runner/-/commits/feature%2Ffault-tolerance?ref_type=heads). This branch is constantly getting rebased on top of `main`,
with each commit in `main`. This ensures that it will always be up-to-date and working with the latest GitLab Runner changes.

Additionally, we'll be gathering feedback in the [Kubernetes Fault Tolerance Feedback issue](https://gitlab.com/gitlab-org/gitlab-runner/-/issues/38750).

To use it, we recommend grabbing a Docker Image from the latest commit with a [passing pipeline](https://gitlab.com/gitlab-org/gitlab-runner/-/pipelines?page=1&scope=all&ref=feature%2Ffault-tolerance). At the time of writing this we recommend commit `e7bb72f6`.

### Root images

The default Runner root images can be retrieved from the [Container Registry for Runner](https://gitlab.com/gitlab-org/gitlab-runner/container_registry/29383?orderBy=PUBLISHED_AT&sort=desc&search%5B%5D=e7bb72f6). And [Helper](https://gitlab.com/gitlab-org/gitlab-runner/container_registry/1472754?orderBy=PUBLISHED_AT&sort=desc&search%5B%5D=e7bb72f6) For example:

- registry.gitlab.com/gitlab-org/gitlab-runner:e7bb72f6
- registry.gitlab.com/gitlab-org/gitlab-runner/gitlab-runner-helper:x86_64-e7bb72f6

### Non root images

- registry.gitlab.com/gitlab-org/ci-cd/gitlab-runner-ubi-images/gitlab-runner-ocp:e7bb72f6
- registry.gitlab.com/gitlab-org/ci-cd/gitlab-runner-ubi-images/gitlab-runner-helper-ocp:e7bb72f6

### Using the images

In Chart the `image` property can be set in the `values.yaml` and `helper image` can be changed in the `config.toml` through the use of the [config template](https://docs.gitlab.com/runner/install/kubernetes_helm_chart_configuration/#use-a-configuration-template).

In GitLab Runner Operator both `runnerImage` and `helperImage` can be changed: [Operator Properties](https://docs.gitlab.com/runner/configuration/configuring_runner_operator/#operator-properties).

## Configuration

### Kubernetes Executor Configuration

Set the [`FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY`](https://docs.gitlab.com/runner/configuration/feature-flags/) feature flag to `false`.

Set the [`FF_USE_POD_ACTIVE_DEADLINE_SECONDS`](https://docs.gitlab.com/runner/executors/kubernetes/#pod-lifecycle) feature flag to `true`. This ensures that there will not be orphaned pods in any case.

```toml
[[runners]]
environment = [
    "FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY=false",
    "FF_USE_POD_ACTIVE_DEADLINE_SECONDS=true"
]
```

### Store Configuration

To enable fault tolerance, you need to configure a store in your `config.toml`:

```toml
[[runners]]
executor = "kubernetes"

[runners.store]
name = "file" # The name of the store (currently only "file" is supported)

# Default values are listed below
health_interval = 5     # Interval in seconds to update the health of the job in the store
health_timeout = 30     # Timeout in seconds to consider a job unhealthy; unhealthy jobs will be resumed from the store
stale_timeout = 10800   # Timeout in seconds to consider a job stale; stale jobs are removed from the store
max_retries = 10        # Maximum number of times a job will be retried

# File store specific configuration
[runners.store.file]
path = "/tmp/store/$CI_RUNNER_SHORT_TOKEN" # Path where job data will be stored. Each manager must use a unique store path.
```

### Store PVC configuration

You need to configure a PVC store per Runner Manager. This works particularly well in cases where the Runner Manager is not autoscaled.

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  namespace: gitlab-runner-system
  name: gitlab-runner-store
spec:
  accessModes:
    - ReadWriteOncePod # Make sure only one pod can mount this PVC at a time
  resources:
    requests:
      storage: 5Gi
  storageClassName: standard-rwo
```

Then, we'll need to mount the volume in the Manager Pod.

#### With GitLab Runner Helm Chart

Change the `volumeMounts` and `volumes` properties:

```yaml
volumeMounts:
  - name: store-volume
    mountPath: /tmp/store

volumes:
  - name: store-volume
    persistentVolumeClaim:
      claimName: gitlab-runner-store
```

#### With GitLab Runner Operator

Utilize the [Pod Spec](https://docs.gitlab.com/runner/executors/kubernetes/#overwrite-generated-pod-specifications) functionality with the following Runner CRD config:

```json
  - name: mount-pvc-store
    patchType: strategic
    patch: |
      {
        "volumes": [
          {
            "name": "storage-volume",
            "persistentVolumeClaim": {
              "claimName": "gitlab-runner-store"
            }
          }
        ],
        "containers": [
          {
            "name": "runner",
            "volumeMounts": [
              {
                "name": "storage-volume",
                "mountPath": "/tmp/store"
              }
            ]
          }
        ]
      }
```

### Store PVC with non-root image

When the used GitLab Runner image is not using a root user a bit more configuration is required. For example, the [UBI images](https://docs.gitlab.com/runner/executors/kubernetes/#use-a-helper-image) use the [1001:1001 UID:GID](https://docs.gitlab.com/runner/configuration/configuring_runner_operator/#matching-helper-container-and-build-container-user-id-and-group-id). In this case it's required to change the ownership of the mounted volume.

#### With Storage Drivers supporting fsGroup

If your PVC's storage driver supports [fsGroup](https://kubernetes.io/docs/tasks/configure-pod-container/security-context/#configure-volume-permission-and-ownership-change-policy-for-pods) it can automatically change your mounted volume's permissions.

For helm chart this can be set in the [PodSecurityContext](https://gitlab.com/gitlab-org/charts/gitlab-runner/blob/main/values.yaml#L575) property.

For Operator the following patch can be applied:

```json
{
  "securityContext": {
    "fsGroup": 1001
  }
}
```

#### With Storage Drivers not supporting fsGroup

In this case it will be required to add an init container that will `chown` the volume. This has the downside that it needs the init container to run as root, thus requiring to set `runAsNonRoot` to `false`.

Helm Chart currently does not allow setting custom init containers.

With Operator the following patches must be applied:

```yaml
- name: run-as-root
  patch: |
    {
      "securityContext": {
        "runAsNonRoot": false
      }
    }
  patchType: strategic

- name: change-pvc-permissions-init-container
  patch: |
    [
      {
        "op": "add",
        "path": "/initContainers",
        "value": [
          {
            "name": "take-store-ownership",
            "image": "alpine:3",
            "securityContext": {
              "runAsUser": 0
            },
            "command": ["chown", "-R", "1001:1001", "/tmp/store"],
            "volumeMounts": [
              {
                "name": "storage-volume",
                "mountPath": "/tmp/store"
              }
            ]
          }
        ]
      }
    ]
  patchType: json
```

## Troubleshooting

### Jobs not resuming after Manager restart

1. Verify the store is properly configured and accessible
2. Check that the job's pod still exists in the Kubernetes cluster
3. Examine Runner logs for fault tolerance messages (e.g., "Resuming job from store")
4. Ensure the job hasn't timed out in GitLab

### Multiple Managers resuming the same job

This indicates that multiple Runner Managers are accessing the same store path. Ensure each Manager has a unique store path configuration.

### Store cleanup not working

Check that the `cleanup_interval` and `stale_timeout` values are appropriate for your environment. Very long-running jobs might be marked as stale and removed from the store.

## Troubleshooting

### Jobs not resuming after Manager restart

1. Verify the store is properly configured and accessible
2. Check that the job's pod still exists in the Kubernetes cluster
3. Examine Runner logs for fault tolerance messages (e.g., "Resuming job from store")
4. Ensure the job hasn't timed out in GitLab

### Multiple Managers resuming the same job

This indicates that multiple Runner Managers are accessing the same store path. Ensure each Manager has a unique store path configuration.

### Store cleanup not working

Check that the `cleanup_interval` and `stale_timeout` values are appropriate for your environment. Very long-running jobs might be marked as stale and removed from the store.
