package kubernetes

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	api "k8s.io/api/core/v1"
	kubeerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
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

	// capSysAdmin is the Linux capability the overlay entrypoint needs to run
	// mount and pivot_root. Granted implicitly by privileged mode.
	capSysAdmin api.Capability = "SYS_ADMIN"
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

// guardSuspendSecurityContext validates that the build container's effective
// security context is compatible with the overlay entrypoint, which runs
// mount and pivot_root — operations that need CAP_SYS_ADMIN (or privileged
// mode) and a root, writable context.
//
// The check is intentionally asymmetric:
//   - run_as_non_root = true is a HARD ERROR: pivot_root cannot run as a
//     non-root user, and the value is an explicit user choice. Both the
//     container-level and pod-level security contexts are considered.
//   - Missing privileged/SYS_ADMIN is only a WARNING: cluster admission
//     webhooks (PodSecurityPolicy, mutating webhooks) can inject the
//     capability in ways the runner cannot observe, so a hard error here
//     would risk false positives that block legitimate clusters.
//   - read_only_root_filesystem is NOT checked: every write the script makes
//     targets /persist (the PVC) and the overlay merged fs, not the
//     container's own rootfs.
//
// It evaluates the merged effective context (the same way the real build
// container is built) via GetContainerSecurityContext, so config-level
// fallbacks and capability add/drop are honored.
func (s *executor) guardSuspendSecurityContext() error {
	if !s.isSuspendableJob() {
		return nil
	}

	sc := s.Config.Kubernetes.GetContainerSecurityContext(
		s.Config.Kubernetes.BuildContainerSecurityContext, s.defaultCapDrop()...)

	// Kubernetes resolves run_as_non_root with the container-level value winning
	// over the pod-level one (same precedence as run_as_user). Honor that: an
	// explicit container value is authoritative; fall back to pod-level only when
	// the container leaves it unset. This avoids a false positive on a hardened
	// pod (pod-level true) where the build container explicitly opts out (false).
	runAsNonRoot := false
	if sc.RunAsNonRoot != nil {
		runAsNonRoot = *sc.RunAsNonRoot
	} else if pod := s.Config.Kubernetes.GetPodSecurityContext(); pod != nil && pod.RunAsNonRoot != nil {
		runAsNonRoot = *pod.RunAsNonRoot
	}
	if runAsNonRoot {
		return errors.New(
			"suspend/resume requires the build container to run as root: the overlay " +
				"entrypoint performs mount and pivot_root, which cannot run as a non-root user. " +
				"run_as_non_root is set to true; unset it (or set it to false) on the build " +
				"container or pod security context to use suspendable environments")
	}

	privileged := sc.Privileged != nil && *sc.Privileged
	hasSysAdmin := sc.Capabilities != nil && containsCapability(sc.Capabilities.Add, capSysAdmin)
	if !privileged && !hasSysAdmin {
		s.BuildLogger.Warningln(
			"suspend/resume: the build container does not appear to run privileged or with the " +
				"SYS_ADMIN capability; the overlay entrypoint performs mount and pivot_root, which " +
				"require CAP_SYS_ADMIN. If the job fails with a mount or pivot_root error, set " +
				"[runners.kubernetes.build_container_security_context] privileged = true " +
				`(or capabilities.add = ["SYS_ADMIN"]). This warning may be a false positive if the ` +
				"capability is injected by a cluster admission webhook.")
	}

	return nil
}

// guardSuspendReservedMountPaths rejects configurations where a mount path the
// suspend overlay reserves is claimed by something else. The overlay mounts the
// suspend PVC at /persist, the init-script ConfigMap at /runner-overlay-init,
// and the PVC builds subPath at the builds dir (RootDir()). A user volume at any
// of these — or a builds_dir set to one of the other two reserved paths —
// produces a duplicate mount that Kubernetes rejects at pod creation with an
// opaque error. Failing early with a precise message is clearer, and silently
// skipping the user volume would be its own silent-data-loss class.
//
// Mount paths from getVolumeMountsForConfig() are already ExpandValue-expanded,
// so the comparison is against the final resolved paths.
func (s *executor) guardSuspendReservedMountPaths() error {
	if !s.isSuspendableJob() {
		return nil
	}

	buildsDir := s.RootDir()

	// Self-collision: the builds dir must differ from the other two reserved
	// paths, otherwise the suspend feature itself mounts two volumes at one
	// path. Checked separately because it would otherwise collapse two keys of
	// the reserved map into one and be silently dropped.
	if buildsDir == suspendPVCMountPath || buildsDir == overlayScriptDir {
		return fmt.Errorf(
			"suspend/resume reserves %q and %q for its overlay mounts, but builds_dir resolves to %q; "+
				"set builds_dir to a different path to use suspendable environments",
			suspendPVCMountPath, overlayScriptDir, buildsDir)
	}

	reserved := map[string]string{
		buildsDir:           "builds_dir",
		suspendPVCMountPath: "the suspend overlay (" + suspendPVCMountPath + ")",
		overlayScriptDir:    "the suspend overlay init script (" + overlayScriptDir + ")",
	}

	for _, m := range s.getVolumeMountsForConfig() {
		if what, clash := reserved[m.MountPath]; clash {
			return fmt.Errorf(
				"suspend/resume reserves the mount path %q for %s; a configured volume (%q) mounts "+
					"there and would be rejected by Kubernetes as a duplicate. Change the volume's "+
					"mount_path (or builds_dir) to a non-reserved path to use suspendable environments",
				m.MountPath, what, m.Name)
		}
	}

	return nil
}

// containsCapability reports whether want is present in caps.
func containsCapability(caps []api.Capability, want api.Capability) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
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

	var kubeClient kubernetes.Interface = s.kubeClient
	//nolint:gocritic // kubeAPI annotation, not commented-out code
	// kubeAPI: persistentvolumeclaims, create, FF_SUSPENDABLE_ENVIRONMENTS=true
	_, err = kubeClient.CoreV1().PersistentVolumeClaims(s.configurationOverwrites.namespace).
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
			AccessModes: []api.PersistentVolumeAccessMode{api.ReadWriteOncePod},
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
	var kubeClient kubernetes.Interface = s.kubeClient
	//nolint:gocritic // kubeAPI annotation, not commented-out code
	// kubeAPI: persistentvolumeclaims, delete, FF_SUSPENDABLE_ENVIRONMENTS=true
	err := kubeClient.CoreV1().PersistentVolumeClaims(s.configurationOverwrites.namespace).
		Delete(ctx, s.suspendRootfsPVCName, metav1.DeleteOptions{})
	if err != nil && !kubeerrors.IsNotFound(err) {
		s.BuildLogger.Warningln(fmt.Sprintf("failed to delete rootfs suspend PVC %q: %v", s.suspendRootfsPVCName, err))
	}
}

//go:embed overlay_entrypoint.sh
var overlayEntrypointScript string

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
			overlayScriptKey: overlayEntrypointScript,
		},
	}

	var kubeClient kubernetes.Interface = s.kubeClient
	//nolint:gocritic // kubeAPI annotation, not commented-out code
	// kubeAPI: configmaps, create, FF_SUSPENDABLE_ENVIRONMENTS=true
	_, err := kubeClient.CoreV1().ConfigMaps(s.configurationOverwrites.namespace).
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
	var kubeClient kubernetes.Interface = s.kubeClient
	//nolint:gocritic // kubeAPI annotation, not commented-out code
	// kubeAPI: configmaps, delete, FF_SUSPENDABLE_ENVIRONMENTS=true
	err := kubeClient.CoreV1().ConfigMaps(s.configurationOverwrites.namespace).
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

// serviceSuspendSubPath returns the PVC subPath for a named service container.
// Each service gets its own subdirectory so multiple services on the same PVC
// don't interfere. The caller is responsible for passing the sanitized
// canonical container name (the key from s.options.Services), which is always
// a DNS-1123 label or "svcN" — both subPath-safe.
func serviceSuspendSubPath(serviceName string) string {
	return "services/" + serviceName
}

// overlayServiceContainer wraps a service container with the overlay entrypoint,
// mirroring what createBuildAndHelperContainers does for the build container.
// It is only called when the service declares an explicit entrypoint or command
// in the job spec — those become the args passed to exec "$@" after pivot_root.
// Each service gets its own PVC subPath (services/<name>/overlay) so its
// upper/work/merged dirs are isolated from the build container and other services.
func (s *executor) overlayServiceContainer(c *api.Container, name string, svc *spec.Image) {
	// Combine whatever getCommandAndArgs resolved into a single args slice so
	// the overlay script can exec the service's real process after pivot_root.
	origArgs := append(append([]string{}, c.Command...), c.Args...)

	c.Command = []string{"/bin/sh", overlayScriptPath}
	c.Args = origArgs

	c.VolumeMounts = append(c.VolumeMounts,
		// Per-service subPath so upper/work/merged don't collide with the build
		// container or other services on the same RWOP PVC.
		api.VolumeMount{
			Name:      suspendPVCVolName,
			MountPath: suspendPVCMountPath,
			SubPath:   serviceSuspendSubPath(name) + "/overlay",
		},
		api.VolumeMount{Name: suspendCMVolName, MountPath: overlayScriptDir},
	)

	// SUSPEND_BUILDS_DIR intentionally omitted: service containers have no
	// builds dir; the script guards the bind with [ -d ].
	c.Env = append(c.Env,
		buildVariables([]spec.Variable{
			{Key: "SUSPEND_IMAGE_TAG", Value: svc.Name},
		})...)
}

// suspendServiceDataMount returns a VolumeMount that persists a service
// container's data directory across suspend/resume cycles. It reuses the
// existing suspendPVCVolName volume (already declared by suspendVolumes when
// isSuspendableJob is true) — no new volume is required.
func suspendServiceDataMount(serviceName, dataPath string) api.VolumeMount {
	return api.VolumeMount{
		Name:      suspendPVCVolName,
		MountPath: dataPath,
		SubPath:   serviceSuspendSubPath(serviceName),
	}
}
