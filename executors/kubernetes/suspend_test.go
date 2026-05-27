//go:build !integration

package kubernetes

import (
	"net/url"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	restclient "k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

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

func TestGenerateSuspendPVCName_Format(t *testing.T) {
	name := generateSuspendPVCName()

	require.True(t, strings.HasPrefix(name, "gl-runner-env-"), "expected prefix 'gl-runner-env-', got %q", name)
	assert.Len(t, name, 26) // "gl-runner-env-" (14) + 12 hex chars
}

func TestOverlayConfigMapName(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{ID: 42}, false)

	assert.Equal(t, "gl-runner-overlay-42", e.overlayConfigMapName())
}

func TestEnsureSuspendRootfsPVC_Creates(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := t.Context()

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

func TestEnsureSuspendRootfsPVC_OnlyOnePVCCreated(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := t.Context()

	err := e.ensureSuspendRootfsPVC(ctx)
	require.NoError(t, err)

	list, listErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").List(ctx, metav1.ListOptions{})
	require.NoError(t, listErr)
	assert.Len(t, list.Items, 1, "exactly one PVC should exist after ensureSuspendRootfsPVC")
}

func TestEnsureSuspendRootfsPVC_StorageClassSet(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		SuspendPVCStorageClass: "fast-ssd",
	})
	ctx := t.Context()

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
	ctx := t.Context()

	err := e.ensureSuspendRootfsPVC(ctx)
	require.Error(t, err)

	list, listErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").List(ctx, metav1.ListOptions{})
	require.NoError(t, listErr)
	assert.Empty(t, list.Items, "no PVC should be created when size is invalid")
}

func TestEnsureSuspendRootfsPVC_SetsNameOnExecutor(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := t.Context()

	require.Empty(t, e.suspendRootfsPVCName, "name should be empty before call")

	err := e.ensureSuspendRootfsPVC(ctx)
	require.NoError(t, err)

	assert.NotEmpty(t, e.suspendRootfsPVCName, "suspendRootfsPVCName should be set after call")
	assert.True(t, strings.HasPrefix(e.suspendRootfsPVCName, "gl-runner-env-"))
}

func TestDeleteSuspendRootfsPVC_NotFound_NoError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-nonexist"

	e.deleteSuspendRootfsPVC(t.Context())
}

func TestDeleteSuspendRootfsPVC_Empty_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	e.deleteSuspendRootfsPVC(t.Context())
}

func TestOverlayEntrypointScript_ContainsKeySteps(t *testing.T) {
	script := overlayEntrypointScript()

	assert.Contains(t, script, "mount -t overlay", "script must mount overlayfs")
	assert.Contains(t, script, "--rbind /dev", "script must rbind /dev")
	assert.Contains(t, script, "pivot_root", "script must call pivot_root")
	assert.Contains(t, script, `exec "$@"`, "script must exec the given command")
	assert.Contains(t, script, "/builds", "script must bind-mount /builds")
}

func TestCreateOverlayConfigMap_Creates(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := t.Context()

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
	ctx := t.Context()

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

	e.deleteOverlayConfigMap(t.Context())
}

func TestDeleteOverlayConfigMap_Deletes(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := t.Context()

	err := e.createOverlayConfigMap(ctx)
	require.NoError(t, err, "createOverlayConfigMap must succeed before testing delete")

	e.deleteOverlayConfigMap(ctx)

	_, getErr := e.kubeClient.CoreV1().ConfigMaps("test-ns").Get(ctx, e.overlayConfigMapName(), metav1.GetOptions{})
	require.Error(t, getErr, "ConfigMap should not exist after deleteOverlayConfigMap")
}

func TestSuspendVolumes_ReturnsTwoVolumes(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "test-rootfs-pvc"

	vols := e.suspendVolumes()

	require.Len(t, vols, 2, "suspendVolumes must return exactly 2 volumes (PVC + ConfigMap)")

	names := make([]string, len(vols))
	for i, v := range vols {
		names[i] = v.Name
	}
	assert.Contains(t, names, suspendPVCVolName)
	assert.Contains(t, names, suspendCMVolName)
}

func TestSuspendVolumes_PVCClaimName(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "my-rootfs-pvc"

	vols := e.suspendVolumes()

	var rootfsVol api.Volume
	for _, v := range vols {
		if v.Name == suspendPVCVolName {
			rootfsVol = v
			break
		}
	}

	require.NotNil(t, rootfsVol.VolumeSource.PersistentVolumeClaim, "rootfs volume must be a PVC")
	assert.Equal(t, "my-rootfs-pvc", rootfsVol.VolumeSource.PersistentVolumeClaim.ClaimName)
}

func TestSuspendVolumes_ConfigMapDefaultMode(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "test-rootfs-pvc"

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
	assert.Contains(t, mountPaths, suspendBuildsVolumeMount, "must mount builds at /builds via subPath")
}

func TestSuspendBuildContainerVolumeMounts_BuildsMountUsesSubPath(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	mounts := e.suspendBuildContainerVolumeMounts()

	var buildsMount api.VolumeMount
	for _, m := range mounts {
		if m.MountPath == suspendBuildsVolumeMount {
			buildsMount = m
			break
		}
	}

	require.NotEmpty(t, buildsMount.MountPath, "builds mount must be present")
	assert.Equal(t, suspendPVCVolName, buildsMount.Name, "builds mount must reuse the single PVC volume")
	assert.Equal(t, suspendBuildsSubPath, buildsMount.SubPath, "builds mount must use the suspendBuildsSubPath")
}

func TestSuspendHelperContainerVolumeMounts_OneBuildMount(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	mounts := e.suspendHelperContainerVolumeMounts()

	require.Len(t, mounts, 1, "helper container must have exactly 1 volume mount")
	assert.Equal(t, suspendPVCVolName, mounts[0].Name, "helper builds mount must reuse the single PVC volume")
	assert.Equal(t, suspendBuildsVolumeMount, mounts[0].MountPath)
	assert.Equal(t, suspendBuildsSubPath, mounts[0].SubPath, "helper builds mount must use the suspendBuildsSubPath")
}

func TestSuspend_DeletesPodReturnsPVCField(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pod",
			Namespace: "test-ns",
		},
	}
	e.suspendRootfsPVCName = "test-rootfs-pvc"

	ctx := t.Context()
	_, err := e.kubeClient.CoreV1().Pods("test-ns").Create(ctx, e.pod, metav1.CreateOptions{})
	require.NoError(t, err)

	fields, suspendErr := e.Suspend(ctx)
	require.NoError(t, suspendErr)

	assert.True(t, e.suspended, "suspended flag must be set after Suspend()")
	assert.Equal(t, "test-rootfs-pvc", fields.Get(envKeyPVC))
	assert.Equal(t, "test-ns", fields.Get(envKeyNamespace))
	assert.Empty(t, fields.Get("builds-pvc"), "Suspend must not emit a builds-pvc field in single-PVC design")

	_, getErr := e.kubeClient.CoreV1().Pods("test-ns").Get(ctx, "test-pod", metav1.GetOptions{})
	require.Error(t, getErr, "pod should have been deleted by Suspend()")
}

func TestSuspend_NilPod_Error(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "test-rootfs-pvc"

	_, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no pod to delete")
}

func TestSuspend_NoRootfsPVCName_Error(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}}

	_, err := e.Suspend(t.Context())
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

	fields, err := e.Suspend(t.Context())
	require.NoError(t, err, "404 on pod delete should be treated as success")
	assert.True(t, e.suspended)
	assert.Equal(t, "test-rootfs-pvc", fields.Get(envKeyPVC))
}

func TestResume_ValidFields_SetsPVCNameAndIsResume(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	err := e.Resume(t.Context(), url.Values{
		envKeyPVC:       {"rootfs-pvc"},
		envKeyNamespace: {"test-ns"},
	})
	require.NoError(t, err)

	assert.Equal(t, "rootfs-pvc", e.suspendRootfsPVCName)
	assert.True(t, e.isResume, "isResume must be set after Resume()")
}

func TestResume_SecondCallOverwritesPVCName(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	first := url.Values{envKeyPVC: {"first-pvc"}, envKeyNamespace: {"test-ns"}}
	err := e.Resume(t.Context(), first)
	require.NoError(t, err)
	assert.Equal(t, "first-pvc", e.suspendRootfsPVCName)

	second := url.Values{envKeyPVC: {"second-pvc"}, envKeyNamespace: {"test-ns"}}
	err = e.Resume(t.Context(), second)
	require.NoError(t, err)
	assert.Equal(t, "second-pvc", e.suspendRootfsPVCName, "second call overwrites PVC name")
	assert.True(t, e.isResume)
}

func newTestExecutorForResume(t *testing.T) *executor {
	t.Helper()
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Runner.RunnerCredentials.ID = 7
	e.Build.Runner.SystemID = "my-system"
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
	return e
}

func TestPrepareResume_MalformedEnvKey_Error(t *testing.T) {
	e := newTestExecutorForResume(t)

	e.Build.Job.SuspendOptions.EnvironmentKey = "not/a/valid/env/key/with/too/many/slashes/and/garbage"

	options := common.ExecutorPrepareOptions{
		Context: t.Context(),
		Build:   e.Build,
	}
	err := e.prepareResume(options)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse environment key")
}

func TestPrepareResume_RunnerIDMismatch_Error(t *testing.T) {
	e := newTestExecutorForResume(t)

	envKey := common.EnvironmentKey{
		RunnerID: 99,
		SystemID: "my-system",
		Fields: url.Values{
			envKeyPVC: {"rootfs-pvc"},
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	options := common.ExecutorPrepareOptions{
		Context: t.Context(),
		Build:   e.Build,
	}
	err := e.prepareResume(options)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "runner ID")
}

func TestPrepareResume_SystemIDMismatch_Error(t *testing.T) {
	e := newTestExecutorForResume(t)

	envKey := common.EnvironmentKey{
		RunnerID: 7,
		SystemID: "other-system",
		Fields: url.Values{
			envKeyPVC: {"rootfs-pvc"},
		},
	}
	e.Build.Job.SuspendOptions.EnvironmentKey = envKey.String()

	options := common.ExecutorPrepareOptions{
		Context: t.Context(),
		Build:   e.Build,
	}
	err := e.prepareResume(options)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "system ID")
}

func TestResume_NamespaceMismatch_Error(t *testing.T) {
	e := newTestExecutorForResume(t)

	err := e.Resume(t.Context(), url.Values{
		envKeyPVC:       {"rootfs-pvc"},
		envKeyNamespace: {"wrong-ns"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "namespace")
}

func TestResume_MissingNamespaceField_Error(t *testing.T) {
	e := newTestExecutorForResume(t)

	err := e.Resume(t.Context(), url.Values{envKeyPVC: {"rootfs-pvc"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "namespace")
}

func TestResume_MissingPVCField_Error(t *testing.T) {
	e := newTestExecutorForResume(t)

	err := e.Resume(t.Context(), url.Values{envKeyNamespace: {"test-ns"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pvc")
}

func TestResume_OldV1KeyWithBuildsPVC_Succeeds(t *testing.T) {
	e := newTestExecutorForResume(t)

	err := e.Resume(t.Context(), url.Values{
		envKeyPVC:       {"rootfs-pvc"},
		envKeyNamespace: {"test-ns"},
		"builds-pvc":    {"builds-pvc-old"},
	})
	require.NoError(t, err, "v1 keys with builds-pvc field should still be accepted")
	assert.Equal(t, "rootfs-pvc", e.suspendRootfsPVCName)
}

func Test_shouldDeleteSuspendPVC(t *testing.T) {
	tests := []struct {
		name       string
		pvcName    string
		isResume   bool
		podCreated bool
		want       bool
	}{
		{
			name:       "no PVC name — nothing to delete",
			pvcName:    "",
			isResume:   false,
			podCreated: true,
			want:       false,
		},
		{
			name:       "non-resume job — delete PVC we created",
			pvcName:    "gl-runner-env-abc",
			isResume:   false,
			podCreated: true,
			want:       true,
		},
		{
			name:       "non-resume job, no pod — still delete PVC we created",
			pvcName:    "gl-runner-env-abc",
			isResume:   false,
			podCreated: false,
			want:       true,
		},
		{
			name:       "resume job, pod created — delete inherited PVC",
			pvcName:    "gl-runner-env-abc",
			isResume:   true,
			podCreated: true,
			want:       true,
		},
		{
			name:       "resume job, no pod — retain inherited PVC (Prepare failed)",
			pvcName:    "gl-runner-env-abc",
			isResume:   true,
			podCreated: false,
			want:       false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldDeleteSuspendPVC(tc.pvcName, tc.isResume, tc.podCreated)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCleanup_Suspended_RetainsPVC(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspended = true
	e.suspendRootfsPVCName = "gl-runner-env-test"

	e.Cleanup()

	for _, action := range e.kubeClient.(*fake.Clientset).Actions() {
		if action.GetVerb() == "delete" && action.GetResource().Resource == "persistentvolumeclaims" {
			t.Errorf("Cleanup() must not delete PVC when job is suspended, but got action: %v", action)
		}
	}
}

func TestCleanup_Suspended_DeletesCredentialsSecret(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspended = true
	e.suspendRootfsPVCName = "gl-runner-env-test"
	e.credentials = &api.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "gl-creds-test", Namespace: "test-ns"},
	}

	e.Cleanup()

	var deletedSecret bool
	for _, action := range e.kubeClient.(*fake.Clientset).Actions() {
		if action.GetVerb() == "delete" && action.GetResource().Resource == "secrets" {
			deletedSecret = true
		}
	}
	assert.True(t, deletedSecret, "Cleanup() must delete credentials secret even when job is suspended")
}

func TestIsDefaultBuildsDirVolumeRequired_SuspendableJob_ReturnsFalse(t *testing.T) {
	e := newTestExecutorWithBuild(spec.Job{
		SuspendOptions: spec.SuspendOptions{SuspendOnSuccess: true},
	}, true)

	got := e.isDefaultBuildsDirVolumeRequired()

	assert.False(t, got, "isDefaultBuildsDirVolumeRequired() must return false for a suspendable job")
}

func newSuspendablePrepareExecutor(t *testing.T, cfg *common.KubernetesConfig) (*executor, buildlogger.Logger) {
	t.Helper()

	fakeClient := fake.NewClientset()
	e := newExecutor()
	e.newKubeClient = func(_ *restclient.Config) (kubernetes.Interface, error) {
		return fakeClient, nil
	}
	e.getKubeConfig = func(_ *common.KubernetesConfig, _ *overwrites) (*restclient.Config, error) {
		return nil, nil
	}
	e.AbstractExecutor.Config = common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Kubernetes: cfg,
		},
	}

	mockTrace := buildlogger.NewMockTrace(t)
	mockTrace.EXPECT().IsStdout().Return(true).Once()
	mockTrace.EXPECT().Write(mock.Anything).Return(0, nil).Maybe()

	logger := buildlogger.New(mockTrace, logrus.WithFields(logrus.Fields{}), buildlogger.Options{})
	return e, logger
}

func TestPrepare_NamespacePerJobWithSuspend_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image:           "test-image",
		NamespacePerJob: true,
	}
	e, logger := newSuspendablePrepareExecutor(t, cfg)

	build := &common.Build{
		Job: spec.Job{
			ID: 42,
			Variables: spec.Variables{
				{Key: featureflags.SuspendableEnvironments, Value: "true"},
			},
			SuspendOptions: spec.SuspendOptions{SuspendOnSuccess: true},
		},
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				Kubernetes: cfg,
			},
		},
	}

	err := e.Prepare(common.ExecutorPrepareOptions{
		Context:     t.Context(),
		Config:      build.Runner,
		Build:       build,
		BuildLogger: logger,
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "namespace_per_job")
}

func TestPrepareConnections_InitializesKubeClient(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image: "test-image",
	}
	e, logger := newSuspendablePrepareExecutor(t, cfg)

	build := &common.Build{
		Job: spec.Job{
			ID: 42,
		},
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				Kubernetes: cfg,
			},
		},
	}
	options := common.ExecutorPrepareOptions{
		Context:     t.Context(),
		Config:      build.Runner,
		Build:       build,
		BuildLogger: logger,
	}

	err := e.prepareConnections(options)
	require.NoError(t, err)
	assert.NotNil(t, e.kubeClient, "kubeClient must be initialized after prepareConnections()")
}

func TestPrepareInfrastructure_NamespacePerJobWithSuspend_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image:           "test-image",
		NamespacePerJob: true,
	}
	e, _ := newSuspendablePrepareExecutor(t, cfg)
	e.configurationOverwrites = &overwrites{namespace: "test-ns"}
	e.Build = &common.Build{
		Job: spec.Job{
			ID: 42,
			Variables: spec.Variables{
				{Key: featureflags.SuspendableEnvironments, Value: "true"},
			},
			SuspendOptions: spec.SuspendOptions{SuspendOnSuccess: true},
		},
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				Kubernetes: cfg,
			},
		},
	}

	err := e.prepareInfrastructure(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "namespace_per_job")
}

var _ k8stesting.Action = (k8stesting.Action)(nil)
