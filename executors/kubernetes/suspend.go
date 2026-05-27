package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	api "k8s.io/api/core/v1"
	kubeerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// Compile-time check: executor must implement SuspendableExecutor.
var _ common.SuspendableExecutor = (*executor)(nil)

const (
	envKeyPVC       = "pvc"
	envKeyNamespace = "namespace"

	suspendPVCMountPath = "/persist"
	suspendPVCVolName   = "gl-runner-suspend-pvc"
	suspendCMVolName    = "gl-runner-overlay-init"
	overlayScriptDir    = "/runner-overlay-init"
	overlayScriptPath   = overlayScriptDir + "/entrypoint.sh"
	overlayScriptKey    = "entrypoint.sh"
	overlayJobIDLabel   = "app.gitlab.com/runner-job-id"

	suspendBuildsVolumeMount = "/builds"
	suspendBuildsSubPath     = "builds"

	suspendPVCDefaultSize = "20Gi"
)

// generateSuspendPVCName returns a unique PVC name using 12 hex chars
// from a UUID v4 (positions 0-7 and 9-12, skipping the first hyphen).
// 16^12 ≈ 281 trillion combinations — collision probability is negligible
// even under high concurrency within a single namespace.
func generateSuspendPVCName() string {
	id := uuid.NewString()
	return "gl-runner-env-" + id[:8] + id[9:13]
}

func (s *executor) overlayConfigMapName() string {
	return "gl-runner-overlay-" + strconv.FormatInt(s.Build.ID, 10)
}

func (s *executor) isSuspendableJob() bool {
	if s.Build == nil {
		return false
	}
	if !s.Build.IsFeatureFlagOn(featureflags.SuspendableEnvironments) {
		return false
	}
	opts := s.Build.Job.SuspendOptions
	return opts.SuspendOnSuccess || opts.SuspendOnFailure || opts.EnvironmentKey != ""
}

func (s *executor) parseSuspendPVCSize() (resource.Quantity, error) {
	size := s.Config.Kubernetes.SuspendPVCSize
	if size == "" {
		size = suspendPVCDefaultSize
	}
	qty, err := resource.ParseQuantity(size)
	if err != nil {
		return resource.Quantity{}, fmt.Errorf("parse suspend PVC size %q: %w", size, err)
	}
	return qty, nil
}

func (s *executor) ensureSuspendResources(ctx context.Context) error {
	if !s.isSuspendableJob() {
		return nil
	}
	if !s.isResume {
		if err := s.ensureSuspendRootfsPVC(ctx); err != nil {
			return fmt.Errorf("creating suspend PVC: %w", err)
		}
	}
	if err := s.createOverlayConfigMap(ctx); err != nil {
		return fmt.Errorf("creating overlay ConfigMap: %w", err)
	}
	return nil
}

func (s *executor) ensureSuspendRootfsPVC(ctx context.Context) error {
	return s.ensureSuspendPVC(ctx, generateSuspendPVCName, &s.suspendRootfsPVCName, "rootfs")
}

// ensureSuspendPVC creates a suspend PVC using nameGen to generate its name,
// stores the resulting name in nameOut, and returns any error.
// The label parameter is used only in error messages to identify which PVC failed.
func (s *executor) ensureSuspendPVC(ctx context.Context, nameGen func() string, nameOut *string, label string) error {
	qty, err := s.parseSuspendPVCSize()
	if err != nil {
		return err
	}

	name := nameGen()
	pvc := s.buildSuspendPVC(name, qty)

	_, err = s.kubeClient.CoreV1().PersistentVolumeClaims(s.configurationOverwrites.namespace).
		Create(ctx, pvc, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("create %s suspend PVC %q: %w", label, name, err)
	}

	*nameOut = name
	return nil
}

// buildSuspendPVC constructs a PVC object with the common suspend settings.
func (s *executor) buildSuspendPVC(name string, storageQty resource.Quantity) *api.PersistentVolumeClaim {
	pvc := &api.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				overlayJobIDLabel: strconv.FormatInt(s.Build.ID, 10),
			},
		},
		Spec: api.PersistentVolumeClaimSpec{
			AccessModes: []api.PersistentVolumeAccessMode{api.ReadWriteOnce},
			Resources: api.VolumeResourceRequirements{
				Requests: api.ResourceList{
					api.ResourceStorage: storageQty,
				},
			},
		},
	}

	if sc := s.Config.Kubernetes.SuspendPVCStorageClass; sc != "" {
		pvc.Spec.StorageClassName = &sc
	}

	return pvc
}

func (s *executor) deleteSuspendRootfsPVC(ctx context.Context) {
	if s.suspendRootfsPVCName == "" {
		return
	}
	if s.kubeClient == nil || s.configurationOverwrites == nil {
		return
	}
	err := s.kubeClient.CoreV1().PersistentVolumeClaims(s.configurationOverwrites.namespace).
		Delete(ctx, s.suspendRootfsPVCName, metav1.DeleteOptions{})
	if err != nil && !kubeerrors.IsNotFound(err) {
		s.BuildLogger.Warningln(fmt.Sprintf("failed to delete rootfs suspend PVC %q: %v", s.suspendRootfsPVCName, err))
	}
}

// overlayEntrypointScript returns the shell script used as the container
// entrypoint to set up overlayfs and pivot_root before running the job.
//
// The script:
//  1. Creates the overlay directory tree under /persist.
//  2. Optionally checks for image drift via SUSPEND_IMAGE_TAG.
//  3. Mounts overlayfs with lowerdir=/, upperdir=/persist/upper,
//     workdir=/persist/work → /persist/merged.
//  4. Bind-mounts kernel pseudo-filesystems (/proc, /sys, /dev).
//  5. Bind-mounts kubelet networking files (/etc/resolv.conf, /etc/hosts, /etc/hostname).
//  6. Bind-mounts /persist into merged to prevent overlay recursion.
//  7. Bind-mounts /builds into merged (single-PVC strategy: /builds is a subPath
//     mount of the same PVC, bypassing the overlay layer so writes from the job
//     land directly on the PVC's builds/ subdirectory).
//  8. Calls pivot_root to switch the root filesystem to /persist/merged.
//  9. Lazily unmounts the old root.
//
// 10. exec's the provided command arguments.
func overlayEntrypointScript() string {
	return `#!/bin/sh
set -eu

# 1. Create overlay directory tree
mkdir -p /persist/upper /persist/work /persist/merged

# 2. Check for image drift and persist current image tag
if [ -n "${SUSPEND_IMAGE_TAG:-}" ]; then
  if [ -f /persist/.image-tag ]; then
    stored=$(cat /persist/.image-tag)
    if [ "$stored" != "$SUSPEND_IMAGE_TAG" ]; then
      echo "warning: image tag changed from '$stored' to '$SUSPEND_IMAGE_TAG' — drift may cause failures" >&2
    fi
  fi
  printf '%s' "$SUSPEND_IMAGE_TAG" > /persist/.image-tag
fi

# 3. Mount overlayfs
mount -t overlay overlay \
  -o lowerdir=/,upperdir=/persist/upper,workdir=/persist/work \
  /persist/merged

# 4. Bind-mount kernel pseudo-filesystems
mount --rbind /proc /persist/merged/proc
mount --rbind /sys  /persist/merged/sys
mount --rbind /dev  /persist/merged/dev

# 5. Bind-mount kubelet networking files
mount --bind /etc/resolv.conf /persist/merged/etc/resolv.conf
mount --bind /etc/hosts       /persist/merged/etc/hosts
mount --bind /etc/hostname    /persist/merged/etc/hostname

# 6. Bind-mount /persist into merged to prevent overlay recursion on upper/work dirs
mkdir -p /persist/merged/persist
mount --bind /persist /persist/merged/persist

# 7. Bind-mount runner-managed shared volumes to bypass the overlay.
# Without this, writes from the build container go to the overlay upper layer
# and the helper container (separate mount namespace) reads the emptyDir directly,
# seeing nothing. Each path must be bind-rebound so both containers share the
# same underlying storage.
mkdir -p /persist/merged/builds
mount --bind /builds /persist/merged/builds

# Runner uses job-specific directories: /scripts-<projectId>-<jobId> and
# /logs-<projectId>-<jobId>. These are emptyDir volumes mounted by the
# kubelet before the container starts, so they exist at entrypoint time.
# Bind-rebind them into the overlay so the helper container (which runs in
# a separate mount namespace and sees the original emptyDir directly) and the
# build container (inside the pivot_root'd overlay) share the same storage.
# The [ -d ] guard is a safety net for resume jobs where the runner may not
# have created the per-job dirs yet; the runner recreates them after pod start.
for d in /scripts-* /logs-*; do
  [ -d "$d" ] && mount --bind "$d" "/persist/merged$d"
done

# 8. pivot_root into the overlay
mkdir -p /persist/merged/.old_root
pivot_root /persist/merged /persist/merged/.old_root

# 9. Lazily unmount the old root
umount -l /.old_root 2>/dev/null || true

# 10. Execute the provided command
exec "$@"
`
}

// createOverlayConfigMap creates the ConfigMap that carries the overlay
// entrypoint script. The ConfigMap is named s.overlayConfigMapName() and is
// created in s.configurationOverwrites.namespace.
//
// No OwnerReference is set: the ConfigMap must survive pod deletion so that a
// subsequent resume pod can read it; explicit deletion happens in Cleanup to
// avoid the pod-creation/owner-set race.
func (s *executor) createOverlayConfigMap(ctx context.Context) error {
	cm := &api.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: s.overlayConfigMapName(),
			Labels: map[string]string{
				overlayJobIDLabel: strconv.FormatInt(s.Build.ID, 10),
			},
		},
		Data: map[string]string{
			overlayScriptKey: overlayEntrypointScript(),
		},
	}

	_, err := s.kubeClient.CoreV1().ConfigMaps(s.configurationOverwrites.namespace).
		Create(ctx, cm, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("create overlay ConfigMap %q: %w", cm.Name, err)
	}

	return nil
}

func (s *executor) deleteOverlayConfigMap(ctx context.Context) {
	if s.Build == nil || s.kubeClient == nil || s.configurationOverwrites == nil {
		return
	}
	name := s.overlayConfigMapName()
	err := s.kubeClient.CoreV1().ConfigMaps(s.configurationOverwrites.namespace).
		Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !kubeerrors.IsNotFound(err) {
		s.BuildLogger.Warningln(fmt.Sprintf("failed to delete overlay ConfigMap %q: %v", name, err))
	}
}

// suspendVolumes returns the 2 volumes required by a suspendable pod:
//  1. Rootfs PVC volume — mounts the single persistent PVC (used as overlayfs upper
//     layer at /persist, and via subPath at /builds).
//  2. ConfigMap volume  — carries the overlay entrypoint script (mode 0755).
func (s *executor) suspendVolumes() []api.Volume {
	cmMode := int32(0o755)
	return []api.Volume{
		{
			Name: suspendPVCVolName,
			VolumeSource: api.VolumeSource{
				PersistentVolumeClaim: &api.PersistentVolumeClaimVolumeSource{
					ClaimName: s.suspendRootfsPVCName,
				},
			},
		},
		{
			Name: suspendCMVolName,
			VolumeSource: api.VolumeSource{
				ConfigMap: &api.ConfigMapVolumeSource{
					LocalObjectReference: api.LocalObjectReference{
						Name: s.overlayConfigMapName(),
					},
					DefaultMode: &cmMode,
				},
			},
		},
	}
}

func (s *executor) suspendBuildContainerVolumeMounts() []api.VolumeMount {
	return []api.VolumeMount{
		{Name: suspendPVCVolName, MountPath: suspendPVCMountPath},
		{Name: suspendCMVolName, MountPath: overlayScriptDir},
		{Name: suspendPVCVolName, MountPath: suspendBuildsVolumeMount, SubPath: suspendBuildsSubPath},
	}
}

func (s *executor) suspendHelperContainerVolumeMounts() []api.VolumeMount {
	return []api.VolumeMount{
		{Name: suspendPVCVolName, MountPath: suspendBuildsVolumeMount, SubPath: suspendBuildsSubPath},
	}
}

// Suspend deletes the job pod with a zero grace period and returns the fields
// needed for a future resume job to restore the workload state.
//
// Guards:
//   - pod must not be nil (Prepare was not called or already cleaned up)
//   - suspendRootfsPVCName must be non-empty (PVC creation succeeded)
//
// A 404 response from the delete call is treated as success — the pod is
// already gone, which is the desired state.
func (s *executor) Suspend(ctx context.Context) (url.Values, error) {
	if s.pod == nil {
		return nil, errors.New("suspend: no pod to delete")
	}
	if s.suspendRootfsPVCName == "" {
		return nil, errors.New("suspend: no rootfs PVC was created")
	}

	// Log PVC name before deletion so it is recoverable if key upload fails.
	s.BuildLogger.Infoln("Suspending job environment — PVC to recover if key upload fails:",
		s.suspendRootfsPVCName)

	gracePeriod := int64(0)
	err := s.kubeClient.CoreV1().Pods(s.pod.Namespace).
		Delete(ctx, s.pod.Name, metav1.DeleteOptions{GracePeriodSeconds: &gracePeriod})
	if err != nil && !kubeerrors.IsNotFound(err) {
		return nil, fmt.Errorf("suspend: delete pod %q: %w", s.pod.Name, err)
	}

	s.suspended = true

	fields := url.Values{
		envKeyPVC:       {s.suspendRootfsPVCName},
		envKeyNamespace: {s.pod.Namespace},
	}
	return fields, nil
}

// Resume restores workload state from fields produced by a prior Suspend() call.
// SECURITY: callers must validate RunnerID and SystemID from the full EnvironmentKey
// before calling this method. Resume() only validates executor-specific fields
// (namespace, PVC name). Identity validation is the caller's responsibility.
func (s *executor) Resume(_ context.Context, fields url.Values) error {
	if s.configurationOverwrites == nil {
		return errors.New("resume: executor not initialized")
	}
	ns := fields.Get(envKeyNamespace)
	if ns == "" {
		return errors.New("resume: environment key missing 'namespace' field")
	}
	if ns != s.configurationOverwrites.namespace {
		return fmt.Errorf("resume: environment key namespace %q does not match configured namespace %q",
			ns, s.configurationOverwrites.namespace)
	}
	pvc := fields.Get(envKeyPVC)
	if pvc == "" {
		return errors.New("resume: environment key missing 'pvc' field")
	}
	s.suspendRootfsPVCName = pvc
	s.isResume = true
	return nil
}

// shouldDeleteSuspendPVC encodes the PVC ownership decision for Cleanup.
//
// A PVC created by this run (!isResume) is always released.
// A PVC inherited via Resume is only released if the workload actually ran —
// i.e. b.run() was entered and CurrentState transitioned away from Pending.
// If state is still Pending, Prepare failed before the job executed and the
// inherited PVC must be preserved so the user can retry the resume.
func shouldDeleteSuspendPVC(pvcName string, isResume bool, podCreated bool) bool {
	if pvcName == "" {
		return false
	}
	if !isResume {
		return true
	}
	// For an inherited PVC: only delete if a pod was created.
	// No pod means Prepare failed before the job ran — retain so the user can retry.
	return podCreated
}

func (s *executor) shouldDeleteSuspendRootfsPVC() bool {
	return shouldDeleteSuspendPVC(s.suspendRootfsPVCName, s.isResume, s.pod != nil)
}

// prepareResume is called from Prepare() when the build carries an EnvironmentKey.
// It parses the key, validates runner and system identity, and delegates state
// restoration to Resume(). It is a no-op for first-run jobs.
func (s *executor) prepareResume(options common.ExecutorPrepareOptions) error {
	raw := options.Build.EnvironmentKey()
	if raw == "" {
		return nil
	}

	envKey, err := common.ParseEnvironmentKey(raw)
	if err != nil {
		return fmt.Errorf("prepareResume: parse environment key: %w", err)
	}

	if envKey.RunnerID != s.Build.Runner.ID {
		return fmt.Errorf("prepareResume: environment key runner ID %d does not match this runner ID %d",
			envKey.RunnerID, s.Build.Runner.ID)
	}
	if envKey.SystemID != s.Build.Runner.GetSystemID() {
		return fmt.Errorf("prepareResume: environment key system ID %q does not match this system ID %q",
			envKey.SystemID, s.Build.Runner.GetSystemID())
	}

	return s.Resume(options.Context, envKey.Fields)
}
