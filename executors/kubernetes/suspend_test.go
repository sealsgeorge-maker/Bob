//go:build !integration

package kubernetes

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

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

func TestEnsureSuspendRootfsPVC(t *testing.T) {
	tests := []struct {
		name             string
		storageClass     string
		pvcSize          string
		wantErr          bool
		wantStorageClass *string
	}{
		{name: "creates PVC with ReadWriteOnce"},
		{name: "storage class is set on PVC", storageClass: "fast-ssd", wantStorageClass: new("fast-ssd")},
		{name: "invalid size returns error", pvcSize: "not-a-quantity", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
				SuspendPVCStorageClass: tt.storageClass,
				SuspendPVCSize:         tt.pvcSize,
			})
			ctx := t.Context()
			err := e.ensureSuspendRootfsPVC(ctx)

			if tt.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			pvc, getErr := e.kubeClient.CoreV1().PersistentVolumeClaims("test-ns").Get(ctx, e.suspendRootfsPVCName, metav1.GetOptions{})
			require.NoError(t, getErr)
			require.Len(t, pvc.Spec.AccessModes, 1)
			assert.Equal(t, "ReadWriteOnce", string(pvc.Spec.AccessModes[0]))
			assert.Equal(t, tt.wantStorageClass, pvc.Spec.StorageClassName)
		})
	}
}

func TestDeleteSuspendRootfsPVC(t *testing.T) {
	tests := []struct {
		name       string
		pvcName    string
		isResume   bool
		pod        *api.Pod
		wantDelete bool
	}{
		{
			name:       "no PVC name — nothing to delete",
			pvcName:    "",
			pod:        &api.Pod{},
			wantDelete: false,
		},
		{
			name:       "non-resume job — delete PVC we created",
			pvcName:    "gl-runner-env-abc",
			pod:        &api.Pod{},
			wantDelete: true,
		},
		{
			name:       "non-resume job, no pod — still delete PVC we created",
			pvcName:    "gl-runner-env-abc",
			pod:        nil,
			wantDelete: true,
		},
		{
			name:       "resume job, pod created — delete inherited PVC",
			pvcName:    "gl-runner-env-abc",
			isResume:   true,
			pod:        &api.Pod{},
			wantDelete: true,
		},
		{
			name:       "resume job, no pod — retain inherited PVC (Prepare failed)",
			pvcName:    "gl-runner-env-abc",
			isResume:   true,
			pod:        nil,
			wantDelete: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
			e.suspendRootfsPVCName = tc.pvcName
			e.isResume = tc.isResume
			e.pod = tc.pod

			e.deleteSuspendRootfsPVC(t.Context())

			assert.Equal(t, tc.wantDelete, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"))
		})
	}
}

func TestOverlayEntrypointScript_ContainsKeySteps(t *testing.T) {
	script := overlayEntrypointScript

	assert.Contains(t, script, "mount --make-rprivate /", "script must make the root mount private before pivot_root")
	assert.Contains(t, script, "mount -t overlay", "script must mount overlayfs")
	assert.Contains(t, script, "--rbind /dev", "script must rbind /dev")
	assert.Contains(t, script, "pivot_root", "script must call pivot_root")
	assert.Contains(t, script, `exec "$@"`, "script must exec the given command")

	assert.Contains(t, script, "SUSPEND_BUILDS_DIR", "script must read the builds dir from the env var")
	assert.Contains(t, script, "SUSPEND_SCRIPTS_DIR", "script must read the scripts dir from the env var")
	assert.Contains(t, script, "SUSPEND_LOGS_DIR", "script must read the logs dir from the env var")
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

	pvcVol, cmVol := vols[0], vols[1]

	require.NotNil(t, pvcVol.VolumeSource.PersistentVolumeClaim)
	assert.Equal(t, "my-rootfs-pvc", pvcVol.VolumeSource.PersistentVolumeClaim.ClaimName)

	require.NotNil(t, cmVol.VolumeSource.ConfigMap)
	require.NotNil(t, cmVol.VolumeSource.ConfigMap.DefaultMode)
	assert.Equal(t, int32(0o755), *cmVol.VolumeSource.ConfigMap.DefaultMode)
}

func TestSuspend_ReturnsPVCField(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}}
	e.suspendRootfsPVCName = "test-rootfs-pvc"

	fields, err := e.Suspend(t.Context())
	require.NoError(t, err)

	assert.True(t, e.suspended)
	assert.Equal(t, "test-rootfs-pvc", fields.Get(envKeyPVC))
	assert.Equal(t, "test-ns", fields.Get(envKeyNamespace))
}

func TestSuspend_Errors(t *testing.T) {
	tests := []struct {
		name            string
		pod             *api.Pod
		pvcName         string
		wantErrContains string
	}{
		{
			name:            "nil pod",
			pvcName:         "test-rootfs-pvc",
			wantErrContains: "no pod",
		},
		{
			name:            "no rootfs PVC name",
			pod:             &api.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}},
			wantErrContains: "no rootfs PVC was created",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
			e.pod = tt.pod
			e.suspendRootfsPVCName = tt.pvcName

			_, err := e.Suspend(t.Context())

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErrContains)
		})
	}
}

func TestResume_ValidFields_SetsPVCNameAndIsResume(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	_, err := e.kubeClient.CoreV1().Namespaces().Create(t.Context(),
		&api.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "resume-ns"}}, metav1.CreateOptions{})
	require.NoError(t, err)

	err = e.Resume(t.Context(), url.Values{
		envKeyPVC:       {"rootfs-pvc"},
		envKeyNamespace: {"resume-ns"},
	})
	require.NoError(t, err)

	assert.Equal(t, "rootfs-pvc", e.suspendRootfsPVCName)
	assert.Equal(t, "resume-ns", e.configurationOverwrites.namespace)
	assert.True(t, e.isResume)
}

func TestResume_NamespaceDoesNotExist_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})

	err := e.Resume(t.Context(), url.Values{
		envKeyPVC:       {"rootfs-pvc"},
		envKeyNamespace: {"deleted-ns"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "deleted-ns")
	assert.Contains(t, err.Error(), "no longer exists")

	// Failed existence check must not leave partial state behind.
	assert.False(t, e.isResume)
	assert.Empty(t, e.suspendRootfsPVCName)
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

func TestGuardSuspendSecurityContext(t *testing.T) {
	tests := []struct {
		name            string
		cfg             *common.KubernetesConfig
		suspendable     bool
		wantErrContains string
	}{
		{
			// Not an error: runner injects SYS_ADMIN automatically via injectSuspendCap.
			name:        "no privileged or sys_admin is ok",
			cfg:         &common.KubernetesConfig{},
			suspendable: true,
		},
		{
			name: "privileged container is ok",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					Privileged: new(true),
				},
			},
			suspendable: true,
		},
		{
			name:        "privileged at config level falls back to container",
			cfg:         &common.KubernetesConfig{Privileged: new(true)},
			suspendable: true,
		},
		{
			name: "sys_admin capability is ok",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					Capabilities: &common.KubernetesContainerCapabilities{
						Add: []api.Capability{capSysAdmin},
					},
				},
			},
			suspendable: true,
		},
		{
			name: "container run_as_non_root returns error",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					Privileged:   new(true),
					RunAsNonRoot: new(true),
				},
			},
			suspendable:     true,
			wantErrContains: "run_as_non_root",
		},
		{
			name: "pod-level run_as_non_root returns error",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					Privileged: new(true),
				},
				PodSecurityContext: common.KubernetesPodSecurityContext{
					RunAsNonRoot: new(true),
				},
			},
			suspendable:     true,
			wantErrContains: "run_as_non_root",
		},
		{
			// Kubernetes lets the container-level run_as_non_root override the pod-level
			// one. A hardened pod (run_as_non_root=true) with the build container
			// explicitly opted out (false) runs as root, so the guard must not fire.
			name: "container run_as_non_root false overrides pod-level true",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					Privileged:   new(true),
					RunAsNonRoot: new(false),
				},
				PodSecurityContext: common.KubernetesPodSecurityContext{
					RunAsNonRoot: new(true),
				},
			},
			suspendable: true,
		},
		{
			// Writes target /persist + overlay, not the container rootfs, so a
			// read-only root filesystem is deliberately not a hard error.
			name: "read_only_root_filesystem is not a hard error",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					Privileged:             new(true),
					ReadOnlyRootFilesystem: new(true),
				},
			},
			suspendable: true,
		},
		{
			name: "non-suspendable job is a no-op",
			cfg: &common.KubernetesConfig{
				BuildContainerSecurityContext: common.KubernetesContainerSecurityContext{
					RunAsNonRoot: new(true),
				},
			},
			suspendable: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, tt.cfg)
			e.DefaultBuildsDir = "/builds"
			if tt.suspendable {
				markSuspendableFFOn(e)
				require.True(t, e.isSuspendableJob())
			} else {
				require.False(t, e.isSuspendableJob())
			}

			err := e.guardSuspendSecurityContext()

			if tt.wantErrContains != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErrContains)
			} else {
				require.NoError(t, err)
			}
		})
	}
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

func TestIsHostUserEnabled_SuspendableJob_ReturnsFalse(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.DefaultBuildsDir = "/builds"
	markSuspendableFFOn(e)
	hu := e.isHostUserEnabled()
	require.NotNil(t, hu)
	assert.False(t, *hu)
}

func TestIsHostUserEnabled_NonSuspendableJob_ReturnsNil(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	assert.Nil(t, e.isHostUserEnabled())
}

func TestGuardSuspendReservedMountPaths(t *testing.T) {
	tests := []struct {
		name            string
		cfg             *common.KubernetesConfig
		suspendable     bool
		setup           func(e *executor)
		wantErrContains []string
	}{
		{
			name: "volume at /builds returns error with path and volume name",
			cfg: &common.KubernetesConfig{
				Volumes: common.KubernetesVolumes{
					EmptyDirs: []common.KubernetesEmptyDir{
						{Name: "scratch", MountPath: "/builds"},
					},
				},
			},
			suspendable:     true,
			wantErrContains: []string{"/builds", "scratch"},
		},
		{
			name: "volume at suspend PVC mount path returns error",
			cfg: &common.KubernetesConfig{
				Volumes: common.KubernetesVolumes{
					HostPaths: []common.KubernetesHostPath{
						{Name: "hp", MountPath: suspendPVCMountPath, HostPath: "/data"},
					},
				},
			},
			suspendable:     true,
			wantErrContains: []string{suspendPVCMountPath},
		},
		{
			name: "volume at overlay script dir returns error",
			cfg: &common.KubernetesConfig{
				Volumes: common.KubernetesVolumes{
					EmptyDirs: []common.KubernetesEmptyDir{
						{Name: "init", MountPath: overlayScriptDir},
					},
				},
			},
			suspendable:     true,
			wantErrContains: []string{overlayScriptDir},
		},
		{
			name: "volume at custom builds_dir returns error",
			cfg: &common.KubernetesConfig{
				Volumes: common.KubernetesVolumes{
					EmptyDirs: []common.KubernetesEmptyDir{
						{Name: "scratch", MountPath: "/mnt/builds"},
					},
				},
			},
			suspendable:     true,
			setup:           func(e *executor) { e.Config.BuildsDir = "/mnt/builds" },
			wantErrContains: []string{"/mnt/builds"},
		},
		{
			// Self-collision: builds_dir set to /persist would mount two volumes there.
			name:            "builds_dir set to reserved path returns error",
			cfg:             &common.KubernetesConfig{},
			suspendable:     true,
			setup:           func(e *executor) { e.Config.BuildsDir = suspendPVCMountPath },
			wantErrContains: []string{"builds_dir"},
		},
		{
			name: "non-colliding volume is ok",
			cfg: &common.KubernetesConfig{
				Volumes: common.KubernetesVolumes{
					EmptyDirs: []common.KubernetesEmptyDir{
						{Name: "scratch", MountPath: "/data"},
					},
				},
			},
			suspendable: true,
		},
		{
			name: "non-suspendable job is a no-op",
			cfg: &common.KubernetesConfig{
				Volumes: common.KubernetesVolumes{
					EmptyDirs: []common.KubernetesEmptyDir{
						{Name: "scratch", MountPath: "/builds"},
					},
				},
			},
			suspendable: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTestExecutorWithKubeClient(t, tt.cfg)
			e.DefaultBuildsDir = "/builds"
			if tt.suspendable {
				markSuspendableFFOn(e)
				require.True(t, e.isSuspendableJob())
			} else {
				require.False(t, e.isSuspendableJob())
			}
			if tt.setup != nil {
				tt.setup(e)
			}

			err := e.guardSuspendReservedMountPaths()

			if len(tt.wantErrContains) > 0 {
				require.Error(t, err)
				for _, want := range tt.wantErrContains {
					assert.Contains(t, err.Error(), want)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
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

func TestCreateOverlayConfigMap_CreateFails_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Job.ID = 42
	injectReactorError(e, "create", "configmaps", errors.New("quota exceeded"))
	err := e.createOverlayConfigMap(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "create overlay ConfigMap")
}

func TestResume_NilConfigurationOverwrites_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.configurationOverwrites = nil
	err := e.Resume(t.Context(), url.Values{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "executor not initialized")
}

func TestSuspendServiceDataMount(t *testing.T) {
	m := suspendServiceDataMount("redis", "/data")

	assert.Equal(t, suspendPVCVolName, m.Name, "must reuse existing PVC volume, not declare a new one")
	assert.Equal(t, "/data", m.MountPath)
	assert.Equal(t, "services/redis", m.SubPath)
	assert.Empty(t, m.SubPathExpr, "SubPath and SubPathExpr are mutually exclusive; SubPathExpr must be empty")
}
