//go:build !integration

package kubernetes

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	"k8s.io/client-go/rest/fake"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pull"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/container/helperimage"
	"gitlab.com/gitlab-org/gitlab-runner/session/proxy"
)

func TestStepsVolumes(t *testing.T) {
	tests := map[string]struct {
		runnerConfig common.RunnerConfig
		build        *common.Build
		verifyFn     func(t *testing.T, volumes []api.Volume)
	}{
		"contains scripts volume but no logs volume": {
			runnerConfig: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			build: &common.Build{
				Runner: &common.RunnerConfig{},
			},
			verifyFn: func(t *testing.T, volumes []api.Volume) {
				names := volumeNames(volumes)
				assert.Contains(t, names, "scripts", "expected scripts volume")
				assert.Contains(t, names, "repo", "expected repo volume")
				assert.NotContains(t, names, "logs", "logs volume should not be present for steps")
			},
		},
		"includes config volumes": {
			runnerConfig: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{
						Volumes: common.KubernetesVolumes{
							EmptyDirs: []common.KubernetesEmptyDir{
								{Name: "custom-empty", MountPath: "/custom"},
							},
							HostPaths: []common.KubernetesHostPath{
								{Name: "docker", MountPath: "/var/run/docker.sock", HostPath: "/var/run/docker.sock"},
							},
						},
					},
				},
			},
			build: &common.Build{
				Runner: &common.RunnerConfig{},
			},
			verifyFn: func(t *testing.T, volumes []api.Volume) {
				names := volumeNames(volumes)
				assert.Contains(t, names, "scripts")
				assert.Contains(t, names, "repo")
				assert.Contains(t, names, "custom-empty")
				assert.Contains(t, names, "docker")
				assert.NotContains(t, names, "logs")
			},
		},
		"no repo volume when user provides builds dir volume": {
			runnerConfig: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{
						Volumes: common.KubernetesVolumes{
							HostPaths: []common.KubernetesHostPath{
								{Name: "user-builds", MountPath: "/builds", HostPath: "/mnt/builds"},
							},
						},
					},
				},
			},
			build: &common.Build{
				Runner: &common.RunnerConfig{},
			},
			verifyFn: func(t *testing.T, volumes []api.Volume) {
				names := volumeNames(volumes)
				assert.Contains(t, names, "scripts")
				assert.Contains(t, names, "user-builds")
				assert.NotContains(t, names, "repo", "repo volume should not be present when user provides builds dir")
				assert.NotContains(t, names, "logs")
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			e := newExecutor()
			e.AbstractExecutor.Build = tt.build
			e.AbstractExecutor.Config = tt.runnerConfig

			tt.verifyFn(t, e.stepsVolumes())
		})
	}
}

func TestStepsVolumeMounts(t *testing.T) {
	tests := map[string]struct {
		runnerConfig common.RunnerConfig
		build        *common.Build
		verifyFn     func(t *testing.T, mounts []api.VolumeMount)
	}{
		"contains scripts mount but no logs mount": {
			runnerConfig: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			build: &common.Build{
				Runner: &common.RunnerConfig{},
			},
			verifyFn: func(t *testing.T, mounts []api.VolumeMount) {
				names := mountNames(mounts)
				assert.Contains(t, names, "scripts")
				assert.Contains(t, names, "repo")
				assert.NotContains(t, names, "logs")
			},
		},
		"scripts mount points to scripts dir": {
			runnerConfig: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			build: &common.Build{
				Runner: &common.RunnerConfig{},
			},
			verifyFn: func(t *testing.T, mounts []api.VolumeMount) {
				for _, m := range mounts {
					if m.Name == "scripts" {
						assert.Contains(t, m.MountPath, "scripts")
						return
					}
				}
				t.Fatal("scripts mount not found")
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			e := newExecutor()
			e.AbstractExecutor.Build = tt.build
			e.AbstractExecutor.Config = tt.runnerConfig

			tt.verifyFn(t, e.stepsVolumeMounts())
		})
	}
}

func TestStepsBuildContainer(t *testing.T) {
	tests := map[string]struct {
		options     *kubernetesOptions
		config      common.RunnerConfig
		verifyFn    func(t *testing.T, container api.Container)
		expectError bool
	}{
		"command starts with step-runner serve": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				require.NotEmpty(t, container.Command)
				assert.Contains(t, container.Command[0], "gitlab-runner-helper")
				assert.Equal(t, "steps", container.Command[1])
				assert.Equal(t, "serve", container.Command[2])
			},
		},
		"env vars are nil": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				assert.Nil(t, container.Env, "build container should have no env vars for steps")
			},
		},
		"container name is build": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				assert.Equal(t, buildContainerName, container.Name)
			},
		},
		"uses configured image": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "my-custom-image:v1.2.3"},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				assert.Equal(t, "my-custom-image:v1.2.3", container.Image)
			},
		},
		"stdin is enabled": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				assert.True(t, container.Stdin, "stdin should be enabled for step-runner")
			},
		},
		"resource limits applied": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{
						CPULimit:    "2",
						MemoryLimit: "4Gi",
					},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				assert.NotEmpty(t, container.Resources.Limits)
			},
		},
		"ports from image definition": {
			options: &kubernetesOptions{
				Image: spec.Image{
					Name: "test-image",
					Ports: []spec.Port{
						{Number: 8080},
						{Number: 9090},
					},
				},
			},
			config: common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{},
				},
			},
			verifyFn: func(t *testing.T, container api.Container) {
				require.Len(t, container.Ports, 2)
				assert.Equal(t, int32(8080), container.Ports[0].ContainerPort)
				assert.Equal(t, int32(9090), container.Ports[1].ContainerPort)
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			mockPullManager := pull.NewMockManager(t)
			mockPullManager.On("GetPullPolicyFor", buildContainerName).
				Return(api.PullAlways, nil).
				Once()

			e := newExecutor()
			e.AbstractExecutor.Config = tt.config
			e.AbstractExecutor.BuildShell = &common.ShellConfiguration{}
			e.AbstractExecutor.Build = &common.Build{
				Runner: &tt.config,
			}
			e.options = tt.options
			e.pullManager = mockPullManager
			e.configurationOverwrites = &overwrites{
				buildLimits:   mustCreateResourceList(t, "2", "4Gi", ""),
				buildRequests: mustCreateResourceList(t, "1", "2Gi", ""),
			}

			container, err := e.stepsBuildContainer()
			if tt.expectError {
				assert.Error(t, err)
				return
			}

			require.NoError(t, err)
			tt.verifyFn(t, container)
		})
	}
}

func TestBuildStepsBootstrapInitContainer(t *testing.T) {
	tests := map[string]struct {
		helperImage string
		verifyFn    func(t *testing.T, container api.Container)
	}{
		"uses helper image": {
			helperImage: "custom/helper:latest",
			verifyFn: func(t *testing.T, container api.Container) {
				assert.Equal(t, "custom/helper:latest", container.Image)
			},
		},
		"container name is init-steps-bootstrap": {
			verifyFn: func(t *testing.T, container api.Container) {
				assert.Equal(t, "init-steps-bootstrap", container.Name)
			},
		},
		"command runs bootstrap": {
			verifyFn: func(t *testing.T, container api.Container) {
				require.NotEmpty(t, container.Command)
				assert.Equal(t, "gitlab-runner-helper", container.Command[0])
				assert.Equal(t, "steps", container.Command[1])
				assert.Equal(t, "bootstrap", container.Command[2])
				assert.Contains(t, container.Command[3], "scripts")
				assert.Contains(t, container.Command[3], stepsRunnerBinaryName)
			},
		},
		"has volume mounts": {
			verifyFn: func(t *testing.T, container api.Container) {
				names := mountNames(container.VolumeMounts)
				assert.Contains(t, names, "scripts")
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			mockPullManager := pull.NewMockManager(t)
			mockPullManager.On("GetPullPolicyFor", helperContainerName).
				Return(api.PullAlways, nil).
				Once()

			e := newExecutor()
			e.AbstractExecutor.Build = &common.Build{
				Runner: &common.RunnerConfig{},
			}
			e.AbstractExecutor.Config = common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{
						HelperImage: tt.helperImage,
					},
				},
			}
			e.pullManager = mockPullManager
			e.helperImageInfo = helperimage.Info{
				Name: "default-helper",
				Tag:  "latest",
			}
			e.configurationOverwrites = &overwrites{
				helperLimits:   api.ResourceList{},
				helperRequests: api.ResourceList{},
			}

			container, err := e.buildStepsBootstrapInitContainer()
			require.NoError(t, err)

			tt.verifyFn(t, container)
		})
	}
}

func TestStepsInitContainers(t *testing.T) {
	mockPullManager := pull.NewMockManager(t)
	mockPullManager.On("GetPullPolicyFor", helperContainerName).
		Return(api.PullAlways, nil).
		Once()

	e := newExecutor()
	e.AbstractExecutor.Build = &common.Build{
		Runner: &common.RunnerConfig{},
	}
	e.AbstractExecutor.Config = common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{},
		},
	}
	e.pullManager = mockPullManager
	e.configurationOverwrites = &overwrites{
		helperLimits:   api.ResourceList{},
		helperRequests: api.ResourceList{},
	}

	initContainers, err := e.stepsInitContainers()
	require.NoError(t, err)
	require.Len(t, initContainers, 1, "should have exactly one init container (bootstrap)")
	assert.Equal(t, "init-steps-bootstrap", initContainers[0].Name)
}

func TestStepsPreparePodConfig(t *testing.T) {
	tests := map[string]struct {
		options  *kubernetesOptions
		services []api.Container
		verifyFn func(t *testing.T, pod api.Pod)
	}{
		"no helper container": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				for _, c := range pod.Spec.Containers {
					assert.NotEqual(t, helperContainerName, c.Name, "helper container should not be present")
				}
			},
		},
		"has build container": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				found := false
				for _, c := range pod.Spec.Containers {
					if c.Name == buildContainerName {
						found = true
						break
					}
				}
				assert.True(t, found, "build container should be present")
			},
		},
		"only build container when no services": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				require.Len(t, pod.Spec.Containers, 1)
				assert.Equal(t, buildContainerName, pod.Spec.Containers[0].Name)
			},
		},
		"build container plus services": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			services: []api.Container{
				{Name: "svc-0", Image: "postgres"},
				{Name: "svc-1", Image: "redis"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				require.Len(t, pod.Spec.Containers, 3)
				assert.Equal(t, buildContainerName, pod.Spec.Containers[0].Name)
				assert.Equal(t, "svc-0", pod.Spec.Containers[1].Name)
				assert.Equal(t, "svc-1", pod.Spec.Containers[2].Name)
			},
		},
		"no logs volume": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				for _, v := range pod.Spec.Volumes {
					assert.NotEqual(t, "logs", v.Name, "logs volume should not be present")
				}
			},
		},
		"has scripts volume": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				names := volumeNames(pod.Spec.Volumes)
				assert.Contains(t, names, "scripts")
			},
		},
		"restart policy is never": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				assert.Equal(t, api.RestartPolicyNever, pod.Spec.RestartPolicy)
			},
		},
		"labels and annotations propagated": {
			options: &kubernetesOptions{
				Image: spec.Image{Name: "test-image"},
			},
			verifyFn: func(t *testing.T, pod api.Pod) {
				assert.Equal(t, "test-value", pod.Labels["test-label"])
				assert.Equal(t, "annotation-value", pod.Annotations["test-annotation"])
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			mockPullManager := pull.NewMockManager(t)
			mockPullManager.On("GetPullPolicyFor", buildContainerName).
				Return(api.PullAlways, nil).
				Maybe()

			mockFc := newMockFeatureChecker(t)
			mockFc.On("IsHostAliasSupported").Return(true, nil).Maybe()

			e := newExecutor()
			e.options = tt.options
			e.AbstractExecutor.Config = common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{
						Namespace: "default",
					},
				},
			}
			e.AbstractExecutor.BuildShell = &common.ShellConfiguration{}
			e.AbstractExecutor.Build = &common.Build{
				Runner: &e.AbstractExecutor.Config,
			}
			e.AbstractExecutor.ProxyPool = proxy.NewPool()
			e.pullManager = mockPullManager
			e.featureChecker = mockFc
			e.configurationOverwrites = &overwrites{
				namespace:       "default",
				buildLimits:     api.ResourceList{},
				buildRequests:   api.ResourceList{},
				serviceLimits:   api.ResourceList{},
				serviceRequests: api.ResourceList{},
				helperLimits:    api.ResourceList{},
				helperRequests:  api.ResourceList{},
				podLimits:       api.ResourceList{},
				podRequests:     api.ResourceList{},
			}

			err := e.prepareOverwrites(make(spec.Variables, 0))
			require.NoError(t, err)

			prepareOpts := podConfigPrepareOpts{
				labels:      map[string]string{"test-label": "test-value"},
				annotations: map[string]string{"test-annotation": "annotation-value"},
				services:    tt.services,
			}

			pod, err := e.stepsPreparePodConfig(prepareOpts)
			require.NoError(t, err)

			tt.verifyFn(t, pod)
		})
	}
}

func TestSetupStepsPod(t *testing.T) {
	version, _ := testVersionAndCodec()

	tests := map[string]struct {
		verifyPodFn      func(t *testing.T, pod *api.Pod)
		verifySetupErrFn func(t *testing.T, err error)
	}{
		"creates pod without helper container": {
			verifyPodFn: func(t *testing.T, pod *api.Pod) {
				for _, c := range pod.Spec.Containers {
					assert.NotEqual(t, helperContainerName, c.Name)
				}
			},
		},
		"creates pod with bootstrap init container": {
			verifyPodFn: func(t *testing.T, pod *api.Pod) {
				require.NotEmpty(t, pod.Spec.InitContainers)
				found := false
				for _, c := range pod.Spec.InitContainers {
					if c.Name == "init-steps-bootstrap" {
						found = true
						break
					}
				}
				assert.True(t, found, "bootstrap init container should be present")
			},
		},
		"creates pod with build container running step-runner": {
			verifyPodFn: func(t *testing.T, pod *api.Pod) {
				require.NotEmpty(t, pod.Spec.Containers)
				buildContainer := pod.Spec.Containers[0]
				assert.Equal(t, buildContainerName, buildContainer.Name)
				require.NotEmpty(t, buildContainer.Command)
				assert.Contains(t, buildContainer.Command[0], stepsRunnerBinaryName)
			},
		},
		"pod has no logs volume": {
			verifyPodFn: func(t *testing.T, pod *api.Pod) {
				for _, v := range pod.Spec.Volumes {
					assert.NotEqual(t, "logs", v.Name)
				}
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			var capturedPod *api.Pod

			rt := func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet && strings.Contains(req.URL.Path, "serviceaccounts") {
					return buildServiceAccountAPIResponse(t, "default")
				}

				if req.Method == http.MethodGet && strings.Contains(req.URL.Path, "secrets") {
					part := strings.Split(req.URL.Path, "/")
					return buildSecretAPIResponse(t, part[len(part)-1])
				}

				dataBytes, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}

				if strings.Contains(req.URL.Path, "pods") && req.Method == http.MethodPost {
					p := new(api.Pod)
					err = json.Unmarshal(dataBytes, p)
					if err != nil {
						return nil, err
					}
					capturedPod = p
				}

				resp := &http.Response{
					StatusCode: http.StatusOK,
					Body:       FakeReadCloser{Reader: bytes.NewBuffer(dataBytes)},
				}
				resp.Header = make(http.Header)
				resp.Header.Add(common.ContentType, "application/json")

				return resp, nil
			}

			mockFc := newMockFeatureChecker(t)
			mockFc.On("IsHostAliasSupported").Return(true, nil).Maybe()

			mockPullManager := pull.NewMockManager(t)
			mockPullManager.On("GetPullPolicyFor", mock.Anything).
				Return(api.PullAlways, nil).
				Maybe()

			mockPodWatcher := newMockPodWatcher(t)
			mockPodWatcher.On("UpdatePodName", mock.AnythingOfType("string")).Maybe()

			runnerConfig := common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Kubernetes: &common.KubernetesConfig{
						Namespace:   "default",
						HelperImage: "custom/helper-image",
					},
				},
			}

			e := newExecutor()
			e.kubeClient = testKubernetesClient(version, fake.CreateHTTPClient(rt))
			e.options = &kubernetesOptions{
				Image:    spec.Image{Name: "test-image"},
				Services: map[string]*spec.Image{},
			}
			e.AbstractExecutor.Config = runnerConfig
			e.AbstractExecutor.BuildShell = &common.ShellConfiguration{}
			e.AbstractExecutor.Build = &common.Build{
				Runner: &runnerConfig,
			}
			e.AbstractExecutor.ProxyPool = proxy.NewPool()
			e.featureChecker = mockFc
			e.pullManager = mockPullManager
			e.podWatcher = mockPodWatcher
			e.helperImageInfo = helperimage.Info{
				Name: "custom/helper-image",
				Tag:  "latest",
			}

			err := e.prepareOverwrites(make(spec.Variables, 0))
			require.NoError(t, err)

			initContainers, err := e.stepsInitContainers()
			require.NoError(t, err)

			err = e.setupStepsPod(t.Context(), initContainers)
			if tt.verifySetupErrFn != nil {
				tt.verifySetupErrFn(t, err)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, capturedPod)

			if tt.verifyPodFn != nil {
				tt.verifyPodFn(t, capturedPod)
			}
		})
	}
}

func TestStepsConnImplementsReadWriteCloser(t *testing.T) {
	var _ io.ReadWriteCloser = &stepsConn{}
}

func TestStepsRunnerBinaryPath(t *testing.T) {
	e := newExecutor()
	e.AbstractExecutor.Build = &common.Build{
		Runner: &common.RunnerConfig{},
	}
	e.AbstractExecutor.Config = common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{},
		},
	}

	path := e.stepsRunnerBinaryPath()
	assert.Contains(t, path, "scripts")
	assert.Contains(t, path, stepsRunnerBinaryName)
}

func TestStepsBuildContainerFailPullPolicy(t *testing.T) {
	mockPullManager := pull.NewMockManager(t)
	mockPullManager.On("GetPullPolicyFor", buildContainerName).
		Return(api.PullAlways, assert.AnError).
		Once()

	e := newExecutor()
	e.AbstractExecutor.Config = common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{},
		},
	}
	e.AbstractExecutor.BuildShell = &common.ShellConfiguration{}
	e.AbstractExecutor.Build = &common.Build{
		Runner: &e.AbstractExecutor.Config,
	}
	e.options = &kubernetesOptions{
		Image: spec.Image{Name: "test-image"},
	}
	e.pullManager = mockPullManager
	e.configurationOverwrites = &overwrites{
		buildLimits:   api.ResourceList{},
		buildRequests: api.ResourceList{},
	}

	_, err := e.stepsBuildContainer()
	assert.ErrorIs(t, err, assert.AnError)
}

func TestBootstrapInitContainerFailPullPolicy(t *testing.T) {
	mockPullManager := pull.NewMockManager(t)
	mockPullManager.On("GetPullPolicyFor", helperContainerName).
		Return(api.PullAlways, assert.AnError).
		Once()

	e := newExecutor()
	e.AbstractExecutor.Build = &common.Build{
		Runner: &common.RunnerConfig{},
	}
	e.AbstractExecutor.Config = common.RunnerConfig{
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{},
		},
	}
	e.pullManager = mockPullManager
	e.configurationOverwrites = &overwrites{
		helperLimits:   api.ResourceList{},
		helperRequests: api.ResourceList{},
	}

	_, err := e.buildStepsBootstrapInitContainer()
	assert.ErrorIs(t, err, assert.AnError)
}

// helpers

func volumeNames(volumes []api.Volume) []string {
	names := make([]string, len(volumes))
	for i, v := range volumes {
		names[i] = v.Name
	}
	return names
}

func mountNames(mounts []api.VolumeMount) []string {
	names := make([]string, len(mounts))
	for i, m := range mounts {
		names[i] = m.Name
	}
	return names
}
