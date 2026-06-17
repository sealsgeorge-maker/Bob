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

func TestIsSuspendableJob(t *testing.T) {
	tests := []struct {
		name           string
		suspendOptions spec.SuspendOptions
		ffEnabled      bool
		want           bool
	}{
		{name: "SuspendOnSuccess", suspendOptions: spec.SuspendOptions{SuspendOnSuccess: true}, ffEnabled: true, want: true},
		{name: "SuspendOnFailure", suspendOptions: spec.SuspendOptions{SuspendOnFailure: true}, ffEnabled: true, want: true},
		{name: "resume job (EnvironmentKey set)", suspendOptions: spec.SuspendOptions{EnvironmentKey: "some-key"}, ffEnabled: true, want: true},
		{name: "normal job", suspendOptions: spec.SuspendOptions{}, ffEnabled: true, want: false},
		{name: "FF disabled", suspendOptions: spec.SuspendOptions{SuspendOnSuccess: true}, ffEnabled: false, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			job := spec.Job{SuspendOptions: tc.suspendOptions}
			if tc.ffEnabled {
				job.Variables = append(job.Variables, spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"})
			}
			e := &executor{
				AbstractExecutor: executors.AbstractExecutor{
					Build: &common.Build{Job: job, Runner: &common.RunnerConfig{}},
				},
			}
			assert.Equal(t, tc.want, e.isSuspendableJob())
		})
	}
}

func TestIsSharedBuildsDirRequired_SuspendableJob(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"})
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	require.True(t, e.isSuspendableJob())

	// /builds is backed by the per-job suspend PVC, which is private to this
	// job. SharedBuildsDir must be false so the build dir path does not embed a
	// concurrency slot that a resumed job (a fresh pod with a new slot) cannot
	// reproduce.
	require.False(t, e.isSharedBuildsDirRequired(),
		"suspendable job /builds is backed by a private per-job PVC")

	// Pin the consequence: the project dir must be independent of the
	// concurrency slot (ProjectRunnerID) so it stays stable across resume.
	e.Build.ProjectRunnerID = 0
	dirSlot0 := e.Build.ProjectUniqueDir(e.isSharedBuildsDirRequired())
	e.Build.ProjectRunnerID = 7
	dirSlot7 := e.Build.ProjectUniqueDir(e.isSharedBuildsDirRequired())

	assert.Equal(t, dirSlot0, dirSlot7,
		"suspendable build dir must not vary with the concurrency slot")
	assert.NotContains(t, dirSlot0, "/7/", "build dir must not embed the concurrency slot")
}

func TestGenerateSuspendPVCName_Format(t *testing.T) {
	name := generateSuspendPVCName()

	require.True(t, strings.HasPrefix(name, "gl-runner-env-"), "expected prefix 'gl-runner-env-', got %q", name)
	assert.Len(t, name, 26) // "gl-runner-env-" (14) + 12 hex chars
}

func TestOverlayConfigMapName(t *testing.T) {
	e := &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build: &common.Build{Job: spec.Job{ID: 42}, Runner: &common.RunnerConfig{}},
		},
	}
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
	assert.Equal(t, "ReadWriteOncePod", string(pvc.Spec.AccessModes[0]))
	assert.Equal(t, "42", pvc.Labels[overlayJobIDLabel])
	assert.Nil(t, pvc.Spec.StorageClassName, "StorageClassName should be nil when not configured")
	assert.Empty(t, pvc.OwnerReferences, "PVC must have no owner references so it survives pod deletion")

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

func TestDeleteSuspendRootfsPVC_SkipsWhenNameUnset(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	e.deleteSuspendRootfsPVC(t.Context())

	assert.False(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"no Kubernetes call must be made when suspendRootfsPVCName is empty")
}

func TestOverlayEntrypointScript_ContainsKeySteps(t *testing.T) {
	script := overlayEntrypointScript

	assert.Contains(t, script, "mount --make-rprivate /", "script must make the root mount private before pivot_root")
	assert.Contains(t, script, "mount -t overlay", "script must mount overlayfs")
	assert.Contains(t, script, "--rbind /dev", "script must rbind /dev")
	assert.Contains(t, script, "pivot_root", "script must call pivot_root")
	assert.Contains(t, script, `exec "$@"`, "script must exec the given command")

	// Paths come from the runner via env vars so custom builds_dir,
	// scripts_base_dir, and logs_base_dir are honored.
	assert.Contains(t, script, "SUSPEND_BUILDS_DIR", "script must read the builds dir from the env var")
	assert.Contains(t, script, "SUSPEND_SCRIPTS_DIR", "script must read the scripts dir from the env var")
	assert.Contains(t, script, "SUSPEND_LOGS_DIR", "script must read the logs dir from the env var")

	// The legacy hardcoded glob is replaced by exact env-var paths to avoid
	// breaking custom base dirs and to remove the accidental-match risk.
	assert.NotContains(t, script, "for d in /scripts-* /logs-*", "script must not use the legacy scripts/logs glob")
}

func TestCreateOverlayConfigMap(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	ctx := t.Context()

	err := e.createOverlayConfigMap(ctx)
	require.NoError(t, err)

	cm, getErr := e.kubeClient.CoreV1().ConfigMaps("test-ns").Get(ctx, e.overlayConfigMapName(), metav1.GetOptions{})
	require.NoError(t, getErr)

	assert.Equal(t, "42", cm.Labels[overlayJobIDLabel])
	assert.Empty(t, cm.OwnerReferences)
	val, ok := cm.Data[overlayScriptKey]
	require.True(t, ok)
	assert.Equal(t, overlayEntrypointScript, val)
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

func TestSuspendVolumes(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "my-rootfs-pvc"

	vols := e.suspendVolumes()

	require.Len(t, vols, 2)

	var pvcVol, cmVol api.Volume
	for _, v := range vols {
		switch v.Name {
		case suspendPVCVolName:
			pvcVol = v
		case suspendCMVolName:
			cmVol = v
		}
	}

	require.NotNil(t, pvcVol.VolumeSource.PersistentVolumeClaim)
	assert.Equal(t, "my-rootfs-pvc", pvcVol.VolumeSource.PersistentVolumeClaim.ClaimName)

	require.NotNil(t, cmVol.VolumeSource.ConfigMap)
	require.NotNil(t, cmVol.VolumeSource.ConfigMap.DefaultMode)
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

func TestResume_FieldValidation_Error(t *testing.T) {
	tests := []struct {
		name            string
		fields          url.Values
		wantErrContains string
	}{
		{
			name:            "missing namespace field",
			fields:          url.Values{envKeyPVC: {"rootfs-pvc"}},
			wantErrContains: "namespace",
		},
		{
			name:            "namespace mismatch",
			fields:          url.Values{envKeyPVC: {"rootfs-pvc"}, envKeyNamespace: {"wrong-ns"}},
			wantErrContains: "namespace",
		},
		{
			name:            "missing pvc field",
			fields:          url.Values{envKeyNamespace: {"test-ns"}},
			wantErrContains: "pvc",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestExecutorForResume(t)
			err := e.Resume(t.Context(), tc.fields)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErrContains)
		})
	}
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
	job := spec.Job{SuspendOptions: spec.SuspendOptions{SuspendOnSuccess: true}}
	job.Variables = append(job.Variables, spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"})
	e := &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build: &common.Build{Job: job, Runner: &common.RunnerConfig{}},
		},
	}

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

func TestPrepare_LegacyExecutionStrategyWithSuspend_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image: "test-image",
	}
	e, logger := newSuspendablePrepareExecutor(t, cfg)

	build := &common.Build{
		Job: spec.Job{
			ID: 42,
			Variables: spec.Variables{
				{Key: featureflags.SuspendableEnvironments, Value: "true"},
				{Key: featureflags.UseLegacyKubernetesExecutionStrategy, Value: "true"},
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
	assert.Contains(t, err.Error(), "FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY")
}

func boolPtr(b bool) *bool { return &b }

// newSuspendGuardExecutor returns a suspendable executor wired with a
// BuildLogger so guardSuspendSecurityContext can be exercised directly,
// without driving the full Prepare path (which fails later in the fake
// harness for unrelated reasons).
func newSuspendGuardExecutor(t *testing.T, cfg *common.KubernetesConfig) *executor {
	t.Helper()

	e := newTestExecutorWithKubeClient(t, cfg)
	// Mirror production so RootDir() resolves to /builds when builds_dir is unset.
	e.DefaultBuildsDir = "/builds"
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"})
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	require.True(t, e.isSuspendableJob())
	return e
}

func TestGuardSuspendSecurityContext_NotPrivileged_NoError(t *testing.T) {
	// Neither privileged nor SYS_ADMIN in config: not an error because the
	// runner injects SYS_ADMIN automatically via injectSuspendCap.
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{})
	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestGuardSuspendSecurityContext_Privileged_OK(t *testing.T) {
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged: boolPtr(true),
		},
	})

	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestGuardSuspendSecurityContext_PrivilegedFromConfigFallback_OK(t *testing.T) {
	// Privileged unset at container level but set at config level — the merged
	// effective context must pick it up.
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{
		Privileged: boolPtr(true),
	})

	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestGuardSuspendSecurityContext_SysAdminCap_OK(t *testing.T) {
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Capabilities: &common.KubernetesContainerCapabilities{
				Add: []api.Capability{capSysAdmin},
			},
		},
	})

	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestGuardSuspendSecurityContext_RunAsNonRoot_ReturnsError(t *testing.T) {
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged:   boolPtr(true),
			RunAsNonRoot: boolPtr(true),
		},
	})

	err := e.guardSuspendSecurityContext()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "run_as_non_root")
}

func TestGuardSuspendSecurityContext_PodLevelRunAsNonRoot_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged: boolPtr(true),
		},
	}
	cfg.PodSecurityContext.RunAsNonRoot = boolPtr(true)
	e := newSuspendGuardExecutor(t, cfg)

	err := e.guardSuspendSecurityContext()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "run_as_non_root")
}

func TestGuardSuspendSecurityContext_ContainerRunAsNonRootFalseOverridesPodTrue_OK(t *testing.T) {
	// Kubernetes lets the container-level run_as_non_root override the pod-level
	// one. A hardened pod (run_as_non_root=true) with the build container
	// explicitly opted out (false) runs as root, so the guard must not fire.
	cfg := &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged:   boolPtr(true),
			RunAsNonRoot: boolPtr(false),
		},
	}
	cfg.PodSecurityContext.RunAsNonRoot = boolPtr(true)
	e := newSuspendGuardExecutor(t, cfg)

	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestGuardSuspendSecurityContext_ReadOnlyRootFs_NoHardError(t *testing.T) {
	// Writes target /persist + overlay, not the container rootfs, so a
	// read-only root filesystem is deliberately not a hard error.
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged:             boolPtr(true),
			ReadOnlyRootFilesystem: boolPtr(true),
		},
	})

	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestGuardSuspendSecurityContext_NonSuspendableJob_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			RunAsNonRoot: boolPtr(true),
		},
	})
	require.False(t, e.isSuspendableJob())

	// run_as_non_root is irrelevant when the job is not suspendable.
	require.NoError(t, e.guardSuspendSecurityContext())
}

func TestInjectSuspendCap_NilSecurityContext_AddsCapAndContext(t *testing.T) {
	c := &api.Container{}
	injectSuspendCap(c)
	require.NotNil(t, c.SecurityContext)
	require.NotNil(t, c.SecurityContext.Capabilities)
	assert.Contains(t, c.SecurityContext.Capabilities.Add, capSysAdmin)
}

func TestInjectSuspendCap_ExistingCaps_AppendsWithoutDuplicate(t *testing.T) {
	c := &api.Container{
		SecurityContext: &api.SecurityContext{
			Capabilities: &api.Capabilities{Add: []api.Capability{"NET_ADMIN"}},
		},
	}
	injectSuspendCap(c)
	injectSuspendCap(c) // call twice — must not duplicate
	count := 0
	for _, cap := range c.SecurityContext.Capabilities.Add {
		if cap == capSysAdmin {
			count++
		}
	}
	assert.Equal(t, 1, count, "SYS_ADMIN must appear exactly once")
	assert.Contains(t, c.SecurityContext.Capabilities.Add, api.Capability("NET_ADMIN"), "existing caps must be preserved")
}

func TestInjectSuspendCap_AlreadyHasSysAdmin_Idempotent(t *testing.T) {
	c := &api.Container{
		SecurityContext: &api.SecurityContext{
			Capabilities: &api.Capabilities{Add: []api.Capability{capSysAdmin}},
		},
	}
	injectSuspendCap(c)
	assert.Len(t, c.SecurityContext.Capabilities.Add, 1)
}

func TestSuspendHostUsers_SuspendableJob_ReturnsFalse(t *testing.T) {
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{})
	hu := e.suspendHostUsers()
	require.NotNil(t, hu)
	assert.False(t, *hu)
}

func TestSuspendHostUsers_NonSuspendableJob_ReturnsNil(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	assert.Nil(t, e.suspendHostUsers())
}

func TestCreateBuildAndHelperContainers_SuspendableJob_InjectsSysAdmin(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	require.NotNil(t, buildContainer.SecurityContext)
	require.NotNil(t, buildContainer.SecurityContext.Capabilities)
	assert.Contains(t, buildContainer.SecurityContext.Capabilities.Add, capSysAdmin)
}

func TestCreateBuildAndHelperContainers_NonSuspendableJob_NoSysAdminInjected(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", false)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	if buildContainer.SecurityContext != nil && buildContainer.SecurityContext.Capabilities != nil {
		assert.NotContains(t, buildContainer.SecurityContext.Capabilities.Add, capSysAdmin)
	}
}

func TestGuardSuspendReservedMountPaths_VolumeAtBuildsDir_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Volumes: common.KubernetesVolumes{
			EmptyDirs: []common.KubernetesEmptyDir{
				{Name: "scratch", MountPath: "/builds"},
			},
		},
	}
	e := newSuspendGuardExecutor(t, cfg)

	err := e.guardSuspendReservedMountPaths()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "/builds")
	assert.Contains(t, err.Error(), "scratch")
}

func TestGuardSuspendReservedMountPaths_VolumeAtPersist_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Volumes: common.KubernetesVolumes{
			HostPaths: []common.KubernetesHostPath{
				{Name: "hp", MountPath: suspendPVCMountPath, HostPath: "/data"},
			},
		},
	}
	e := newSuspendGuardExecutor(t, cfg)

	err := e.guardSuspendReservedMountPaths()
	require.Error(t, err)
	assert.Contains(t, err.Error(), suspendPVCMountPath)
}

func TestGuardSuspendReservedMountPaths_VolumeAtOverlayScriptDir_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Volumes: common.KubernetesVolumes{
			EmptyDirs: []common.KubernetesEmptyDir{
				{Name: "init", MountPath: overlayScriptDir},
			},
		},
	}
	e := newSuspendGuardExecutor(t, cfg)

	err := e.guardSuspendReservedMountPaths()
	require.Error(t, err)
	assert.Contains(t, err.Error(), overlayScriptDir)
}

func TestGuardSuspendReservedMountPaths_VolumeAtCustomBuildsDir_ReturnsError(t *testing.T) {
	// The reserved builds path tracks a custom builds_dir, not the /builds constant.
	cfg := &common.KubernetesConfig{
		Volumes: common.KubernetesVolumes{
			EmptyDirs: []common.KubernetesEmptyDir{
				{Name: "scratch", MountPath: "/mnt/builds"},
			},
		},
	}
	e := newSuspendGuardExecutor(t, cfg)
	e.Config.BuildsDir = "/mnt/builds"

	err := e.guardSuspendReservedMountPaths()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "/mnt/builds")
}

func TestGuardSuspendReservedMountPaths_BuildsDirIsReservedPath_ReturnsError(t *testing.T) {
	// Self-collision: builds_dir set to /persist would mount two volumes there.
	e := newSuspendGuardExecutor(t, &common.KubernetesConfig{})
	e.Config.BuildsDir = suspendPVCMountPath

	err := e.guardSuspendReservedMountPaths()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "builds_dir")
}

func TestGuardSuspendReservedMountPaths_NoCollision_OK(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Volumes: common.KubernetesVolumes{
			EmptyDirs: []common.KubernetesEmptyDir{
				{Name: "scratch", MountPath: "/data"},
			},
		},
	}
	e := newSuspendGuardExecutor(t, cfg)

	require.NoError(t, e.guardSuspendReservedMountPaths())
}

func TestGuardSuspendReservedMountPaths_NonSuspendableJob_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		Volumes: common.KubernetesVolumes{
			EmptyDirs: []common.KubernetesEmptyDir{
				{Name: "scratch", MountPath: "/builds"},
			},
		},
	})
	e.DefaultBuildsDir = "/builds"
	require.False(t, e.isSuspendableJob())

	require.NoError(t, e.guardSuspendReservedMountPaths())
}

func TestPrepare_SuspendVolumeCollidesWithBuildsDir_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image: "test-image",
		Volumes: common.KubernetesVolumes{
			EmptyDirs: []common.KubernetesEmptyDir{
				{Name: "scratch", MountPath: "/builds"},
			},
		},
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged: boolPtr(true),
		},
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
			RunnerSettings: common.RunnerSettings{Kubernetes: cfg},
		},
	}

	err := e.Prepare(common.ExecutorPrepareOptions{
		Context:     t.Context(),
		Config:      build.Runner,
		Build:       build,
		BuildLogger: logger,
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "/builds")
}

func TestPrepare_SuspendRunAsNonRoot_ReturnsError(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image: "test-image",
		BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
			Privileged:   boolPtr(true),
			RunAsNonRoot: boolPtr(true),
		},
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
	assert.Contains(t, err.Error(), "run_as_non_root")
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
			// Mirror production: RootDir() falls back to DefaultBuildsDir when
			// Config.BuildsDir is unset (set in executorOptions, kubernetes.go).
			ExecutorOptions: executors.ExecutorOptions{DefaultBuildsDir: "/builds"},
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
	const imageName = "test-image:v1.2.3"
	e := newContainerTestExecutor(t, imageName, true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command)
	assert.NotEmpty(t, buildContainer.Args)

	var found bool
	for _, env := range buildContainer.Env {
		if env.Name == "SUSPEND_IMAGE_TAG" {
			found = true
			assert.Equal(t, imageName, env.Value)
			break
		}
	}
	assert.True(t, found, "SUSPEND_IMAGE_TAG env var must be set")
}

func TestCreateBuildAndHelperContainers_SuspendableJob_BuildContainerHasSuspendMounts(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	buildContainer, helperContainer, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	buildMountPaths := make([]string, len(buildContainer.VolumeMounts))
	for i, m := range buildContainer.VolumeMounts {
		buildMountPaths[i] = m.MountPath
	}
	assert.Contains(t, buildMountPaths, suspendPVCMountPath)
	assert.Contains(t, buildMountPaths, overlayScriptDir)
	assert.Contains(t, buildMountPaths, suspendBuildsVolumeMount)

	helperMountPaths := make([]string, len(helperContainer.VolumeMounts))
	for i, m := range helperContainer.VolumeMounts {
		helperMountPaths[i] = m.MountPath
	}
	assert.Contains(t, helperMountPaths, suspendBuildsVolumeMount)
}

// suspendBuildsMount returns the suspend PVC builds-subPath mount from a
// container, or false if absent.
func suspendBuildsMount(t *testing.T, c api.Container) (api.VolumeMount, bool) {
	t.Helper()
	for _, m := range c.VolumeMounts {
		if m.Name == suspendPVCVolName && m.SubPath == suspendBuildsSubPath {
			return m, true
		}
	}
	return api.VolumeMount{}, false
}

func TestCreateBuildAndHelperContainers_CustomBuildsDir_MountUsesRootDir(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.Config.BuildsDir = "/mnt/builds"
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	buildContainer, helperContainer, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	buildMount, ok := suspendBuildsMount(t, buildContainer)
	require.True(t, ok, "build container must have the suspend builds mount")
	assert.Equal(t, "/mnt/builds", buildMount.MountPath, "build mount must track custom builds_dir")

	helperMount, ok := suspendBuildsMount(t, helperContainer)
	require.True(t, ok, "helper container must have the suspend builds mount")
	assert.Equal(t, "/mnt/builds", helperMount.MountPath, "helper mount must track custom builds_dir")
}

func TestCreateBuildAndHelperContainers_DefaultBuildsDir_MountIsBuilds(t *testing.T) {
	// No BuildsDir set: RootDir() falls back to DefaultBuildsDir ("/builds").
	e := newContainerTestExecutor(t, "test-image:latest", true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	buildMount, ok := suspendBuildsMount(t, buildContainer)
	require.True(t, ok)
	assert.Equal(t, suspendBuildsVolumeMount, buildMount.MountPath)
}

func TestCreateBuildAndHelperContainers_SuspendableJob_SetsSuspendPathEnvVars(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.Config.BuildsDir = "/mnt/builds"
	e.Config.Kubernetes.ScriptsBaseDir = "/custom-scripts"
	e.Config.Kubernetes.LogsBaseDir = "/custom-logs"

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	env := make(map[string]string, len(buildContainer.Env))
	for _, ev := range buildContainer.Env {
		env[ev.Name] = ev.Value
	}

	assert.Equal(t, "/mnt/builds", env["SUSPEND_BUILDS_DIR"])
	assert.Equal(t, e.scriptsDir(), env["SUSPEND_SCRIPTS_DIR"])
	assert.Equal(t, e.logsDir(), env["SUSPEND_LOGS_DIR"])
	// scriptsDir/logsDir embed the custom base dir + project/job IDs.
	assert.Contains(t, env["SUSPEND_SCRIPTS_DIR"], "/custom-scripts")
	assert.Contains(t, env["SUSPEND_LOGS_DIR"], "/custom-logs")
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

// --- service suspend helpers ---

func TestServiceSuspendSubPath(t *testing.T) {
	assert.Equal(t, "services/redis", serviceSuspendSubPath("redis"))
	assert.Equal(t, "services/svc-0", serviceSuspendSubPath("svc-0"))
}

func TestSuspendServiceDataMount(t *testing.T) {
	m := suspendServiceDataMount("redis", "/data")

	assert.Equal(t, suspendPVCVolName, m.Name, "must reuse existing PVC volume, not declare a new one")
	assert.Equal(t, "/data", m.MountPath)
	assert.Equal(t, "services/redis", m.SubPath)
	assert.Empty(t, m.SubPathExpr, "SubPath and SubPathExpr are mutually exclusive; SubPathExpr must be empty")
}

func TestSuspendServiceDataMount_IsolatesServices(t *testing.T) {
	redis := suspendServiceDataMount("redis", "/data")
	pg := suspendServiceDataMount("postgres", "/var/lib/postgresql/data")

	assert.NotEqual(t, redis.SubPath, pg.SubPath, "different services must use different subpaths")
	assert.Equal(t, redis.Name, pg.Name, "both reuse the same PVC volume")
}

// --- preparePodServices wiring ---

func newSuspendableExecutorWithServices(t *testing.T, services []common.Service) *executor {
	t.Helper()
	cfg := &common.KubernetesConfig{
		Image:    "test-image",
		Services: services,
	}
	e := newTestExecutorWithKubeClient(t, cfg)
	// Mirror production so RootDir() resolves to /builds; the builds-collision
	// skip in preparePodServices compares the service data path against RootDir().
	e.DefaultBuildsDir = "/builds"
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
	e.suspendRootfsPVCName = "gl-runner-env-test"

	// populate options + suspendServiceDataPaths mirroring prepareOptions logic
	e.suspendServiceDataPaths = make(map[string]string)
	e.options = &kubernetesOptions{Services: make(map[string]*spec.Image)}
	usedAliases := map[string]struct{}{}
	idx := 0
	for i := range services {
		img := services[i].ToImageDefinition()
		var name string
		idx, name = e.getServiceDefinition(&img, usedAliases, idx)
		imgCopy := img
		e.options.Services[name] = &imgCopy
		if services[i].SuspendDataPath != "" {
			e.suspendServiceDataPaths[name] = services[i].SuspendDataPath
		}
	}

	// buildContainer calls pullManager — mock it for every service name
	mockPM := pull.NewMockManager(t)
	for name := range e.options.Services {
		mockPM.On("GetPullPolicyFor", name).Return(api.PullAlways, nil).Maybe()
	}
	e.pullManager = mockPM
	return e
}

func TestPreparePodServices_SuspendableJob_AddsDataMount(t *testing.T) {
	e := newSuspendableExecutorWithServices(t, []common.Service{
		{Name: "redis:7", SuspendDataPath: "/data"},
	})

	containers, err := e.preparePodServices()
	require.NoError(t, err)
	require.Len(t, containers, 1)

	var found *api.VolumeMount
	for i, m := range containers[0].VolumeMounts {
		if m.MountPath == "/data" {
			found = &containers[0].VolumeMounts[i]
			break
		}
	}
	require.NotNil(t, found, "expected a VolumeMount at /data")
	assert.Equal(t, suspendPVCVolName, found.Name)
	assert.Equal(t, "services/svc-0", found.SubPath, "canonical name for redis:7 (no alias) is svc-0")
	assert.Empty(t, found.SubPathExpr)
}

func TestPreparePodServices_NonSuspendableJob_NoDataMount(t *testing.T) {
	cfg := &common.KubernetesConfig{
		Image:    "test-image",
		Services: []common.Service{{Name: "redis:7", SuspendDataPath: "/data"}},
	}
	e := newTestExecutorWithKubeClient(t, cfg)
	// FF off — not suspendable
	e.suspendServiceDataPaths = map[string]string{"redis": "/data"}
	e.options = &kubernetesOptions{Services: make(map[string]*spec.Image)}
	img := cfg.Services[0].ToImageDefinition()
	imgCopy := img
	e.options.Services["redis"] = &imgCopy
	mockPM := pull.NewMockManager(t)
	mockPM.On("GetPullPolicyFor", "redis").Return(api.PullAlways, nil).Maybe()
	e.pullManager = mockPM

	containers, err := e.preparePodServices()
	require.NoError(t, err)
	require.Len(t, containers, 1)

	for _, m := range containers[0].VolumeMounts {
		assert.NotEqual(t, "/data", m.MountPath, "non-suspendable job must not add service data mounts")
	}
}

func TestPreparePodServices_EmptySuspendDataPath_NoMount(t *testing.T) {
	e := newSuspendableExecutorWithServices(t, []common.Service{
		{Name: "redis:7", SuspendDataPath: ""},
	})

	containers, err := e.preparePodServices()
	require.NoError(t, err)
	require.Len(t, containers, 1)

	for _, m := range containers[0].VolumeMounts {
		assert.NotEqual(t, suspendPVCVolName, m.Name, "empty SuspendDataPath must not add a suspend mount")
	}
}

func TestPreparePodServices_BuildsPathCollision_NoMount(t *testing.T) {
	// SuspendDataPath == suspendBuildsVolumeMount (/builds) must be silently skipped
	// to avoid a duplicate MountPath that fails pod creation.
	e := newSuspendableExecutorWithServices(t, []common.Service{
		{Name: "redis:7", SuspendDataPath: suspendBuildsVolumeMount},
	})
	e.suspendServiceDataPaths["redis"] = suspendBuildsVolumeMount

	containers, err := e.preparePodServices()
	require.NoError(t, err)
	require.Len(t, containers, 1)

	suspendMounts := 0
	for _, m := range containers[0].VolumeMounts {
		if m.Name == suspendPVCVolName && m.MountPath == suspendBuildsVolumeMount {
			suspendMounts++
		}
	}
	assert.LessOrEqual(t, suspendMounts, 1, "/builds must not appear twice as a suspend mount")
}
