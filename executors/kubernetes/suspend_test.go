//go:build !integration

package kubernetes

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// newTestExecutorWithBuild creates a minimal executor with a Build for predicate tests.
func newTestExecutorWithBuild(job spec.Job, ffEnabled bool) *executor {
	vars := spec.Variables{}
	if ffEnabled {
		vars = append(vars, spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"})
	}
	job.Variables = append(job.Variables, vars...)

	return &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build: &common.Build{
				Job:    job,
				Runner: &common.RunnerConfig{},
			},
		},
	}
}

// newTestExecutorWithKubeClient creates an executor wired with a fake kube client
// and the minimal fields required by PVC lifecycle methods.
func newTestExecutorWithKubeClient(t *testing.T, cfg *common.KubernetesConfig) *executor {
	t.Helper()

	if cfg == nil {
		cfg = &common.KubernetesConfig{}
	}

	mockTrace := buildlogger.NewMockTrace(t)
	mockTrace.EXPECT().IsStdout().Return(false).Maybe()
	mockTrace.EXPECT().Write(mock.Anything).Return(0, nil).Maybe()

	return &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build: &common.Build{
				Job:    spec.Job{ID: 42},
				Runner: &common.RunnerConfig{},
			},
			BuildLogger: buildlogger.New(mockTrace, logrus.WithFields(logrus.Fields{}), buildlogger.Options{}),
			Config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: cfg,
				},
			},
		},
		kubeClient:              fake.NewClientset(),
		configurationOverwrites: &overwrites{namespace: "test-ns"},
	}
}

// --- predicate tests ---

func TestIsSuspendableJob_SuspendOnSuccess(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{
		SuspendOptions: spec.SuspendOptions{SuspendOnSuccess: true},
	}, true)

	assert.True(t, e.isSuspendableJob())
}

func TestIsSuspendableJob_SuspendOnFailure(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{
		SuspendOptions: spec.SuspendOptions{SuspendOnFailure: true},
	}, true)

	assert.True(t, e.isSuspendableJob())
}

func TestIsSuspendableJob_ResumeJob(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{
		SuspendOptions: spec.SuspendOptions{EnvironmentKey: "some-key"},
	}, true)

	assert.True(t, e.isSuspendableJob())
}

func TestIsSuspendableJob_NormalJob(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{}, true)

	assert.False(t, e.isSuspendableJob())
}

func TestIsSuspendableJob_FFDisabled(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{
		SuspendOptions: spec.SuspendOptions{SuspendOnSuccess: true},
	}, false)

	assert.False(t, e.isSuspendableJob())
}

func TestIsResumeJob_WithKey(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{
		SuspendOptions: spec.SuspendOptions{EnvironmentKey: "some-env-key"},
	}, true)

	assert.True(t, e.isResumeJob())
}

func TestIsResumeJob_NoKey(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{}, true)

	assert.False(t, e.isResumeJob())
}

func TestGenerateSuspendPVCName_Format(t *testing.T) {
	name := generateSuspendPVCName()

	require.True(t, strings.HasPrefix(name, "gl-runner-env-"), "expected prefix 'gl-runner-env-', got %q", name)
	// "gl-runner-env-" is 14 chars, plus 8 UUID chars = 22 total
	assert.Len(t, name, 22)
}

func TestGenerateSuspendBuildsVolumeClaimName_Format(t *testing.T) {
	name := generateSuspendBuildsVolumeClaimName()

	require.True(t, strings.HasPrefix(name, "gl-runner-builds-"), "expected prefix 'gl-runner-builds-', got %q", name)
	// "gl-runner-builds-" is 17 chars, plus 8 UUID chars = 25 total
	assert.Len(t, name, 25)
}

func TestOverlayConfigMapName(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{ID: 42}, false)

	assert.Equal(t, "gl-runner-overlay-42", e.overlayConfigMapName())
}

// --- PVC lifecycle tests ---

func TestEnsureSuspendRootfsPVC_Creates(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := context.Background()

	err := e.ensureSuspendRootfsPVC(ctx)

	require.NoError(t, err)

	pvc, getErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").Get(ctx, e.suspendRootfsPVCName, metav1.GetOptions{})
	require.NoError(t, getErr, "PVC should exist after ensureSuspendRootfsPVC")

	assert.True(t, strings.HasPrefix(pvc.Name, "gl-runner-env-"), "PVC name should have prefix gl-runner-env-")
	require.Len(t, pvc.Spec.AccessModes, 1)
	assert.Equal(t, "ReadWriteOnce", string(pvc.Spec.AccessModes[0]))
	assert.Equal(t, "42", pvc.Labels[overlayJobIDLabel])
	assert.Nil(t, pvc.Spec.StorageClassName, "StorageClassName should be nil when not configured")
	assert.Empty(t, pvc.OwnerReferences, "PVC must have no owner references so it survives pod deletion")
}

func TestEnsureSuspendRootfsPVC_StorageClassSet(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		SuspendPVCStorageClass: "fast-ssd",
	})
	ctx := context.Background()

	err := e.ensureSuspendRootfsPVC(ctx)
	require.NoError(t, err)

	pvc, getErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").Get(ctx, e.suspendRootfsPVCName, metav1.GetOptions{})
	require.NoError(t, getErr)

	require.NotNil(t, pvc.Spec.StorageClassName)
	assert.Equal(t, "fast-ssd", *pvc.Spec.StorageClassName)
}

func TestEnsureSuspendRootfsPVC_InvalidSize_Error(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		SuspendPVCSize: "not-a-quantity",
	})
	ctx := context.Background()

	err := e.ensureSuspendRootfsPVC(ctx)
	require.Error(t, err)

	// No PVC should have been created — verify by listing
	list, listErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").List(ctx, metav1.ListOptions{})
	require.NoError(t, listErr)
	assert.Empty(t, list.Items, "no PVC should be created when size is invalid")
}

func TestEnsureSuspendRootfsPVC_SetsNameOnExecutor(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := context.Background()

	require.Empty(t, e.suspendRootfsPVCName, "name should be empty before call")

	err := e.ensureSuspendRootfsPVC(ctx)
	require.NoError(t, err)

	assert.NotEmpty(t, e.suspendRootfsPVCName, "suspendRootfsPVCName should be set after call")
	assert.True(t, strings.HasPrefix(e.suspendRootfsPVCName, "gl-runner-env-"))
}

func TestEnsureSuspendBuildsPVC_Creates(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := context.Background()

	err := e.ensureSuspendBuildsPVC(ctx)
	require.NoError(t, err)

	pvc, getErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").Get(ctx, e.suspendBuildsPVCName, metav1.GetOptions{})
	require.NoError(t, getErr, "builds PVC should exist after ensureSuspendBuildsPVC")

	assert.True(t, strings.HasPrefix(pvc.Name, "gl-runner-builds-"), "builds PVC name should have prefix gl-runner-builds-")
	require.Len(t, pvc.Spec.AccessModes, 1)
	assert.Equal(t, "ReadWriteOnce", string(pvc.Spec.AccessModes[0]))
	assert.Equal(t, "42", pvc.Labels[overlayJobIDLabel])
	assert.Nil(t, pvc.Spec.StorageClassName)
	assert.Empty(t, pvc.OwnerReferences)
}

func TestDeleteSuspendRootfsPVC_NotFound_NoError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-nonexist"

	// Should not panic or propagate the 404 — the PVC is already gone, which is success.
	e.deleteSuspendRootfsPVC(context.Background())
}

func TestDeleteSuspendRootfsPVC_Empty_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	// Name is "" — should perform no API call at all.
	e.deleteSuspendRootfsPVC(context.Background())
}

func TestDeleteSuspendBuildsPVC_NotFound_NoError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendBuildsPVCName = "gl-runner-builds-nonexist"

	// Should not panic or propagate the 404 — the PVC is already gone, which is success.
	e.deleteSuspendBuildsPVC(context.Background())
}

// --- overlay entrypoint script tests ---

func TestOverlayEntrypointScript_ContainsKeySteps(t *testing.T) {
	script := overlayEntrypointScript()

	assert.Contains(t, script, "mount -t overlay", "script must mount overlayfs")
	assert.Contains(t, script, "--rbind /dev", "script must rbind /dev")
	assert.Contains(t, script, "pivot_root", "script must call pivot_root")
	assert.Contains(t, script, `exec "$@"`, "script must exec the given command")
	assert.Contains(t, script, "/builds", "script must bind-mount /builds for the two-PVC strategy")
}

// --- ConfigMap lifecycle tests ---

func TestCreateOverlayConfigMap_Creates(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := context.Background()

	err := e.createOverlayConfigMap(ctx)
	require.NoError(t, err)

	cm, getErr := e.kubeClient.CoreV1().ConfigMaps("test-ns").Get(ctx, e.overlayConfigMapName(), metav1.GetOptions{})
	require.NoError(t, getErr, "ConfigMap should exist after createOverlayConfigMap")

	assert.NotEmpty(t, cm.Data, "ConfigMap data should not be empty")
	assert.Equal(t, "42", cm.Labels[overlayJobIDLabel], "ConfigMap should carry the job-ID label")
	assert.Empty(t, cm.OwnerReferences, "ConfigMap must have no owner references to avoid pod-creation race")
}

func TestCreateOverlayConfigMap_DefaultMode(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := context.Background()

	err := e.createOverlayConfigMap(ctx)
	require.NoError(t, err)

	cm, getErr := e.kubeClient.CoreV1().ConfigMaps("test-ns").Get(ctx, e.overlayConfigMapName(), metav1.GetOptions{})
	require.NoError(t, getErr)

	val, ok := cm.Data[overlayScriptKey]
	require.True(t, ok, "ConfigMap data must contain key %q", overlayScriptKey)
	assert.Equal(t, overlayEntrypointScript(), val, "ConfigMap data[%q] must equal overlayEntrypointScript()", overlayScriptKey)
}

func TestDeleteOverlayConfigMap_NotFound_NoError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	// Deleting a ConfigMap that does not exist should not return an error or panic.
	// The 404 is success — the ConfigMap is already gone.
	e.deleteOverlayConfigMap(context.Background())
}

func TestDeleteOverlayConfigMap_Deletes(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := context.Background()

	// First create it so we have something to delete.
	err := e.createOverlayConfigMap(ctx)
	require.NoError(t, err, "createOverlayConfigMap must succeed before testing delete")

	// Now delete it.
	e.deleteOverlayConfigMap(ctx)

	// Verify it's gone.
	_, getErr := e.kubeClient.CoreV1().ConfigMaps("test-ns").Get(ctx, e.overlayConfigMapName(), metav1.GetOptions{})
	require.Error(t, getErr, "ConfigMap should not exist after deleteOverlayConfigMap")
}

// --- MG4: volume helpers tests ---

func TestSuspendVolumes_ReturnsThreeVolumes(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "test-rootfs-pvc"
	e.suspendBuildsPVCName = "test-builds-pvc"

	vols := e.suspendVolumes()

	require.Len(t, vols, 3, "suspendVolumes must return exactly 3 volumes")

	names := make([]string, len(vols))
	for i, v := range vols {
		names[i] = v.Name
	}
	assert.Contains(t, names, suspendPVCVolName)
	assert.Contains(t, names, suspendBuildsVolName)
	assert.Contains(t, names, suspendCMVolName)
}

func TestSuspendVolumes_PVCClaimNames(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "my-rootfs-pvc"
	e.suspendBuildsPVCName = "my-builds-pvc"

	vols := e.suspendVolumes()

	var rootfsVol, buildsVol api.Volume
	for _, v := range vols {
		switch v.Name {
		case suspendPVCVolName:
			rootfsVol = v
		case suspendBuildsVolName:
			buildsVol = v
		}
	}

	require.NotNil(t, rootfsVol.VolumeSource.PersistentVolumeClaim, "rootfs volume must be a PVC")
	assert.Equal(t, "my-rootfs-pvc", rootfsVol.VolumeSource.PersistentVolumeClaim.ClaimName)

	require.NotNil(t, buildsVol.VolumeSource.PersistentVolumeClaim, "builds volume must be a PVC")
	assert.Equal(t, "my-builds-pvc", buildsVol.VolumeSource.PersistentVolumeClaim.ClaimName)
}

func TestSuspendVolumes_ConfigMapDefaultMode(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "test-rootfs-pvc"
	e.suspendBuildsPVCName = "test-builds-pvc"

	vols := e.suspendVolumes()

	var cmVol api.Volume
	for _, v := range vols {
		if v.Name == suspendCMVolName {
			cmVol = v
			break
		}
	}

	require.NotNil(t, cmVol.VolumeSource.ConfigMap, "CM volume must be a ConfigMap volume")
	require.NotNil(t, cmVol.VolumeSource.ConfigMap.DefaultMode, "CM volume must have a DefaultMode set")
	assert.Equal(t, int32(0o755), *cmVol.VolumeSource.ConfigMap.DefaultMode)
}

func TestSuspendBuildContainerVolumeMounts_ThreeMounts(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	mounts := e.suspendBuildContainerVolumeMounts()

	require.Len(t, mounts, 3, "build container must have exactly 3 volume mounts")

	mountPaths := make([]string, len(mounts))
	for i, m := range mounts {
		mountPaths[i] = m.MountPath
	}
	assert.Contains(t, mountPaths, suspendPVCMountPath, "must mount rootfs PVC at /persist")
	assert.Contains(t, mountPaths, overlayScriptDir, "must mount ConfigMap at /runner-overlay-init")
	assert.Contains(t, mountPaths, suspendBuildsVolumeMount, "must mount builds PVC at /builds")
}

func TestSuspendHelperContainerVolumeMounts_OneBuildMount(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	mounts := e.suspendHelperContainerVolumeMounts()

	require.Len(t, mounts, 1, "helper container must have exactly 1 volume mount")
	assert.Equal(t, suspendBuildsVolName, mounts[0].Name)
	assert.Equal(t, suspendBuildsVolumeMount, mounts[0].MountPath)
}

// --- MG5: SuspendableExecutor interface tests ---

func TestSuspend_DeletesPodReturnsBothPVCFields(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pod",
			Namespace: "test-ns",
		},
	}
	e.suspendRootfsPVCName = "test-rootfs-pvc"
	e.suspendBuildsPVCName = "test-builds-pvc"

	// Pre-create the pod so the delete call can find it.
	ctx := context.Background()
	_, err := e.kubeClient.CoreV1().Pods("test-ns").Create(ctx, e.pod, metav1.CreateOptions{})
	require.NoError(t, err)

	fields, suspendErr := e.Suspend(ctx)
	require.NoError(t, suspendErr)

	assert.True(t, e.suspended, "suspended flag must be set after Suspend()")
	assert.Equal(t, "test-rootfs-pvc", fields.Get(envKeyPVC))
	assert.Equal(t, "test-builds-pvc", fields.Get(envKeyBuildsPVC))
	assert.Equal(t, "test-ns", fields.Get(envKeyNamespace))

	// Pod should be gone.
	_, getErr := e.kubeClient.CoreV1().Pods("test-ns").Get(ctx, "test-pod", metav1.GetOptions{})
	require.Error(t, getErr, "pod should have been deleted by Suspend()")
}

func TestSuspend_NilPod_Error(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "test-rootfs-pvc"
	// pod is nil

	_, err := e.Suspend(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no pod to delete")
}

func TestSuspend_NoRootfsPVCName_Error(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}}
	// suspendRootfsPVCName is ""

	_, err := e.Suspend(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no rootfs PVC was created")
}

func TestSuspend_PodNotFound_Success(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "already-gone-pod",
			Namespace: "test-ns",
		},
	}
	e.suspendRootfsPVCName = "test-rootfs-pvc"
	e.suspendBuildsPVCName = "test-builds-pvc"
	// Pod does NOT exist in the fake client — delete returns 404.

	fields, err := e.Suspend(context.Background())
	require.NoError(t, err, "404 on pod delete should be treated as success")
	assert.True(t, e.suspended)
	assert.Equal(t, "test-rootfs-pvc", fields.Get(envKeyPVC))
}

func TestResume_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	err := e.Resume(context.Background(), url.Values{})
	require.Error(t, err, "Resume() must always return a non-nil error")
}

// newTestExecutorForResume creates an executor pre-configured for prepareResume tests:
// feature flag enabled, runner credentials set, and configurationOverwrites namespace "test-ns".
func newTestExecutorForResume(t *testing.T, runnerID int64, systemID string) *executor {
	t.Helper()
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Runner.RunnerCredentials.ID = runnerID
	e.Build.Runner.SystemID = systemID
	// Enable the feature flag so Build.EnvironmentKey() does not return "".
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
	return e
}

func TestPrepareResume_ValidKey_SetsBothPVCNames(t *testing.T) {
	e := newTestExecutorForResume(t, 7, "my-system")

	envKey := common.EnvironmentKey{
		RunnerID: 7,
		SystemID: "my-system",
		Fields: url.Values{
			envKeyPVC:       {"rootfs-pvc"},
			envKeyBuildsPVC: {"builds-pvc"},
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	err := e.prepareResume()
	require.NoError(t, err)

	assert.Equal(t, "rootfs-pvc", e.suspendRootfsPVCName)
	assert.Equal(t, "builds-pvc", e.suspendBuildsPVCName)
}

func TestPrepareResume_RunnerIDMismatch_Error(t *testing.T) {
	e := newTestExecutorForResume(t, 7, "my-system")

	envKey := common.EnvironmentKey{
		RunnerID: 99, // wrong runner ID
		SystemID: "my-system",
		Fields: url.Values{
			envKeyPVC:       {"rootfs-pvc"},
			envKeyBuildsPVC: {"builds-pvc"},
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	err := e.prepareResume()
	require.Error(t, err)
}

func TestPrepareResume_SystemIDMismatch_Error(t *testing.T) {
	e := newTestExecutorForResume(t, 7, "my-system")

	envKey := common.EnvironmentKey{
		RunnerID: 7,
		SystemID: "other-system", // wrong system ID
		Fields: url.Values{
			envKeyPVC:       {"rootfs-pvc"},
			envKeyBuildsPVC: {"builds-pvc"},
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	err := e.prepareResume()
	require.Error(t, err)
}

func TestPrepareResume_NamespaceMismatch_Error(t *testing.T) {
	e := newTestExecutorForResume(t, 7, "my-system")

	envKey := common.EnvironmentKey{
		RunnerID: 7,
		SystemID: "my-system",
		Fields: url.Values{
			envKeyPVC:       {"rootfs-pvc"},
			envKeyBuildsPVC: {"builds-pvc"},
			envKeyNamespace: {"wrong-ns"}, // does not match "test-ns"
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	err := e.prepareResume()
	require.Error(t, err)
}

func TestPrepareResume_MissingPVCField_Error(t *testing.T) {
	e := newTestExecutorForResume(t, 7, "my-system")

	envKey := common.EnvironmentKey{
		RunnerID: 7,
		SystemID: "my-system",
		Fields: url.Values{
			// envKeyPVC is missing
			envKeyBuildsPVC: {"builds-pvc"},
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	err := e.prepareResume()
	require.Error(t, err)
}

func TestPrepareResume_MissingBuildsPVCField_Error(t *testing.T) {
	e := newTestExecutorForResume(t, 7, "my-system")

	envKey := common.EnvironmentKey{
		RunnerID: 7,
		SystemID: "my-system",
		Fields: url.Values{
			envKeyPVC: {"rootfs-pvc"},
			// envKeyBuildsPVC is missing
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	err := e.prepareResume()
	require.Error(t, err)
}
