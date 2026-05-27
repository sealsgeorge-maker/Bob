//go:build !integration

package kubernetes

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	restclient "k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pull"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/container/helperimage"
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

func TestPrepareResume_Error(t *testing.T) {
	tests := []struct {
		name            string
		envKey          string
		wantErrContains string
	}{
		{
			name:            "malformed env key",
			envKey:          "not/a/valid/env/key/with/too/many/slashes/and/garbage",
			wantErrContains: "parse environment key",
		},
		{
			name: "runner ID mismatch",
			envKey: common.EnvironmentKey{
				RunnerID: 99,
				SystemID: "my-system",
				Fields:   url.Values{envKeyPVC: {"rootfs-pvc"}},
			}.String(),
			wantErrContains: "runner ID",
		},
		{
			name: "system ID mismatch",
			envKey: common.EnvironmentKey{
				RunnerID: 7,
				SystemID: "other-system",
				Fields:   url.Values{envKeyPVC: {"rootfs-pvc"}},
			}.String(),
			wantErrContains: "system ID",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestExecutorForResume(t)
			e.Build.Job.SuspendOptions.EnvironmentKey = tc.envKey

			options := common.ExecutorPrepareOptions{
				Context: t.Context(),
				Build:   e.Build,
			}
			err := e.prepareResume(options)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErrContains)
		})
	}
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

func TestCleanup_PVCLifecycle(t *testing.T) {
	tests := []struct {
		name           string
		suspended      bool
		isResume       bool
		hasPod         bool
		wantPVCDeleted bool
	}{
		{
			name:           "suspended job retains PVC",
			suspended:      true,
			isResume:       false,
			hasPod:         false,
			wantPVCDeleted: false,
		},
		{
			name:           "first-run job deletes PVC",
			suspended:      false,
			isResume:       false,
			hasPod:         false,
			wantPVCDeleted: true,
		},
		{
			name:           "resume, Prepare failed (no pod) — retains inherited PVC",
			suspended:      false,
			isResume:       true,
			hasPod:         false,
			wantPVCDeleted: false,
		},
		{
			name:           "resume, pod created — deletes inherited PVC",
			suspended:      false,
			isResume:       true,
			hasPod:         true,
			wantPVCDeleted: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
			e.suspended = tc.suspended
			e.isResume = tc.isResume
			e.suspendRootfsPVCName = "gl-runner-env-abc"
			if tc.hasPod {
				e.pod = &api.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}}
			}

			e.Cleanup()

			assert.Equal(t, tc.wantPVCDeleted,
				hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"))
		})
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

func hasDelete(c *fake.Clientset, resource string) bool {
	for _, a := range c.Actions() {
		if a.GetVerb() == "delete" && a.GetResource().Resource == resource {
			return true
		}
	}
	return false
}

func markSuspendableFFOn(e *executor) {
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
}

func TestCleanup_ConfigMapLifecycle(t *testing.T) {
	tests := []struct {
		name                 string
		suspendable          bool
		suspended            bool
		wantConfigMapDeleted bool
		wantPVCDeleted       bool
	}{
		{
			name:                 "suspendable job deletes ConfigMap",
			suspendable:          true,
			suspended:            false,
			wantConfigMapDeleted: true,
			wantPVCDeleted:       false,
		},
		{
			name:                 "non-suspendable job does not delete ConfigMap",
			suspendable:          false,
			suspended:            false,
			wantConfigMapDeleted: false,
			wantPVCDeleted:       false,
		},
		{
			name:                 "suspended suspendable job deletes ConfigMap but retains PVC",
			suspendable:          true,
			suspended:            true,
			wantConfigMapDeleted: true,
			wantPVCDeleted:       false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
			if tc.suspendable {
				markSuspendableFFOn(e)
			}
			e.suspended = tc.suspended
			if tc.suspended {
				e.suspendRootfsPVCName = "gl-runner-env-abc"
			}

			e.Cleanup()

			c := e.kubeClient.(*fake.Clientset)
			assert.Equal(t, tc.wantConfigMapDeleted, hasDelete(c, "configmaps"))
			assert.Equal(t, tc.wantPVCDeleted, hasDelete(c, "persistentvolumeclaims"))
		})
	}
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

func newContainerTestExecutor(t *testing.T, imageName string, ffSuspendable bool) *executor {
	t.Helper()

	job := spec.Job{
		ID:      1,
		JobInfo: spec.JobInfo{ProjectID: 0},
		Variables: spec.Variables{
			{Key: "CI_PROJECT_ID", Value: "0"},
		},
	}
	if ffSuspendable {
		job.Variables = append(job.Variables,
			spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
		)
		job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	}

	cfg := common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{
				HelperImage: "test-helper:latest",
			},
		},
	}

	mockPullManager := pull.NewMockManager(t)
	mockPullManager.On("GetPullPolicyFor", buildContainerName).Return(api.PullAlways, nil).Maybe()
	mockPullManager.On("GetPullPolicyFor", helperContainerName).Return(api.PullAlways, nil).Maybe()

	return &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build:      &common.Build{Job: job, Runner: &cfg},
			Config:     cfg,
			BuildShell: &common.ShellConfiguration{DockerCommand: []string{"bash"}},
		},
		options: &kubernetesOptions{
			Image:    spec.Image{Name: imageName},
			Services: map[string]*spec.Image{},
		},
		configurationOverwrites: &overwrites{
			buildRequests:  api.ResourceList{},
			buildLimits:    api.ResourceList{},
			helperRequests: api.ResourceList{},
			helperLimits:   api.ResourceList{},
		},
		helperImageInfo: helperimage.Info{
			OSType: helperimage.OSTypeLinux,
			Name:   "registry.gitlab.com/gitlab-org/gitlab-runner/gitlab-runner-helper",
			Tag:    "test-tag",
			Cmd:    []string{"gitlab-runner-build"},
		},
		pullManager: mockPullManager,
	}
}

func TestCreateBuildAndHelperContainers_SuspendableJob_CommandIsOverlayScript(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command)
	assert.NotEmpty(t, buildContainer.Args)
}

func TestCreateBuildAndHelperContainers_SuspendableJob_HasSuspendImageTagEnvVar(t *testing.T) {
	const imageName = "test-image:v1.2.3"
	e := newContainerTestExecutor(t, imageName, true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	var found bool
	for _, env := range buildContainer.Env {
		if env.Name == "SUSPEND_IMAGE_TAG" {
			found = true
			assert.Equal(t, imageName, env.Value)
			break
		}
	}
	assert.True(t, found)
}

func TestCreateBuildAndHelperContainers_SuspendableJob_BuildContainerHasSuspendMounts(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	mountPaths := make([]string, len(buildContainer.VolumeMounts))
	for i, m := range buildContainer.VolumeMounts {
		mountPaths[i] = m.MountPath
	}

	assert.Contains(t, mountPaths, suspendPVCMountPath)
	assert.Contains(t, mountPaths, overlayScriptDir)
	assert.Contains(t, mountPaths, suspendBuildsVolumeMount)
}

func TestCreateBuildAndHelperContainers_SuspendableJob_HelperContainerHasSuspendMount(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	_, helperContainer, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	mountPaths := make([]string, len(helperContainer.VolumeMounts))
	for i, m := range helperContainer.VolumeMounts {
		mountPaths[i] = m.MountPath
	}
	assert.Contains(t, mountPaths, suspendBuildsVolumeMount)
}

func TestCreateBuildAndHelperContainers_BothFlags_EntrypointThreadedIntoArgs(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.options.Image.Entrypoint = []string{"/custom-entrypoint.sh", "--init"}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.KubernetesHonorEntrypoint, Value: "true"},
	)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	require.GreaterOrEqual(t, len(buildContainer.Args), 3)
	assert.Equal(t, "/custom-entrypoint.sh", buildContainer.Args[0])
	assert.Equal(t, "--init", buildContainer.Args[1])
	assert.Equal(t, "bash", buildContainer.Args[2])
	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command)
}

func TestCreateBuildAndHelperContainers_BothFlags_NoCustomEntrypoint_ArgsAreRunnerShell(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.KubernetesHonorEntrypoint, Value: "true"},
	)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	assert.Equal(t, []string{"bash"}, buildContainer.Args)
	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command)
}

func TestCreateBuildAndHelperContainers_NonSuspendableJob_NoOverlayCommand(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", false)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	assert.NotEqual(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command)
	for _, env := range buildContainer.Env {
		if env.Name == "SUSPEND_IMAGE_TAG" {
			t.Errorf("non-suspendable job must not have SUSPEND_IMAGE_TAG, got %v", env)
		}
	}
}

func newSuspendableExecutor(t *testing.T) *executor {
	t.Helper()
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{SuspendPVCSize: "10Gi"})
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
	return e
}

func injectReactorError(e *executor, verb, resource string, retErr error) {
	e.kubeClient.(*fake.Clientset).PrependReactor(verb, resource,
		func(_ k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, retErr
		},
	)
}

func TestEnsureSuspendResources(t *testing.T) {
	tests := []struct {
		name          string
		suspendable   bool
		isResume      bool
		setupReactor  func(e *executor)
		wantPVCCreate bool
		wantCMCreate  bool
		wantErr       string
	}{
		{
			name:          "non-suspendable — no API calls",
			suspendable:   false,
			wantPVCCreate: false,
			wantCMCreate:  false,
		},
		{
			name:          "first run — creates PVC and ConfigMap",
			suspendable:   true,
			isResume:      false,
			wantPVCCreate: true,
			wantCMCreate:  true,
		},
		{
			name:          "resume — skips PVC, creates ConfigMap",
			suspendable:   true,
			isResume:      true,
			wantPVCCreate: false,
			wantCMCreate:  true,
		},
		{
			name:        "PVC create fails",
			suspendable: true,
			setupReactor: func(e *executor) {
				injectReactorError(e, "create", "persistentvolumeclaims", errors.New("quota exceeded"))
			},
			wantErr: "creating suspend PVC",
		},
		{
			name:        "ConfigMap create fails",
			suspendable: true,
			setupReactor: func(e *executor) {
				injectReactorError(e, "create", "configmaps", errors.New("quota exceeded"))
			},
			wantErr: "creating overlay ConfigMap",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var e *executor
			if tc.suspendable {
				e = newSuspendableExecutor(t)
			} else {
				e = newTestExecutorWithKubeClient(t, &common.KubernetesConfig{SuspendPVCSize: "10Gi"})
			}
			e.isResume = tc.isResume
			if tc.setupReactor != nil {
				tc.setupReactor(e)
			}

			err := e.ensureSuspendResources(t.Context())

			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			actions := e.kubeClient.(*fake.Clientset).Actions()
			hasPVC := false
			hasCM := false
			for _, a := range actions {
				if a.GetVerb() == "create" && a.GetResource().Resource == "persistentvolumeclaims" {
					hasPVC = true
				}
				if a.GetVerb() == "create" && a.GetResource().Resource == "configmaps" {
					hasCM = true
				}
			}
			assert.Equal(t, tc.wantPVCCreate, hasPVC)
			assert.Equal(t, tc.wantCMCreate, hasCM)
		})
	}
}

func TestDeleteOverlayConfigMap_NilBuild_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build = nil
	assert.NotPanics(t, func() { e.deleteOverlayConfigMap(t.Context()) })
	assert.False(t, hasDelete(e.kubeClient.(*fake.Clientset), "configmaps"))
}

func TestDeleteOverlayConfigMap_OtherError_NoPanic(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Job.ID = 42
	injectReactorError(e, "delete", "configmaps", errors.New("internal error"))
	assert.NotPanics(t, func() { e.deleteOverlayConfigMap(t.Context()) })
}

func TestDeleteSuspendRootfsPVC_NilKubeClient_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.kubeClient = nil
	assert.NotPanics(t, func() { e.deleteSuspendRootfsPVC(t.Context()) })
}

func TestCreateOverlayConfigMap_CreateFails_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Job.ID = 42
	injectReactorError(e, "create", "configmaps", errors.New("quota exceeded"))
	err := e.createOverlayConfigMap(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "create overlay ConfigMap")
}

func TestSuspend_PodDeleteNonNotFoundError_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}}
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	injectReactorError(e, "delete", "pods", errors.New("forbidden"))
	_, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "suspend: delete pod")
}

func TestResume_NilConfigurationOverwrites_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.configurationOverwrites = nil
	err := e.Resume(t.Context(), url.Values{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "executor not initialized")
}
