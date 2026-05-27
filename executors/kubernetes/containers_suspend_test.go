//go:build !integration

package kubernetes

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pull"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/container/helperimage"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// newContainerTestExecutor builds the minimal executor state required to call
// createBuildAndHelperContainers without entering Prepare(). It wires up:
//   - options.Image with the supplied image name
//   - configurationOverwrites with empty resource lists
//   - a mock pullManager that always returns PullAlways
//   - BuildShell.DockerCommand for getContainerCommand
//   - helperImageInfo so getHelperImage() works without config
//   - Build.JobInfo and Build.Job populated so scriptsDir() doesn't panic
//
// If ffSuspendable is true the SuspendableEnvironments feature flag is set and
// the job's SuspendOnSuccess is enabled.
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
				// HelperImage is set so getHelperImage() returns a fixed name
				// without needing helperImageInfo.String() to be populated.
				HelperImage: "test-helper:latest",
			},
		},
	}

	mockPullManager := pull.NewMockManager(t)
	mockPullManager.On("GetPullPolicyFor", buildContainerName).
		Return(api.PullAlways, nil).
		Maybe()
	mockPullManager.On("GetPullPolicyFor", helperContainerName).
		Return(api.PullAlways, nil).
		Maybe()

	e := &executor{
		AbstractExecutor: executors.AbstractExecutor{
			Build: &common.Build{
				Job:    job,
				Runner: &cfg,
			},
			Config: cfg,
			BuildShell: &common.ShellConfiguration{
				DockerCommand: []string{"bash"},
			},
		},
		options: &kubernetesOptions{
			Image: spec.Image{
				Name: imageName,
			},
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

	return e
}

// TestCreateBuildAndHelperContainers_SuspendableJob_CommandIsOverlayScript asserts
// that for a suspendable job the build container Command is replaced with the overlay
// entrypoint script invocation and the original build command is placed in Args.
func TestCreateBuildAndHelperContainers_SuspendableJob_CommandIsOverlayScript(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command,
		"build container Command must be the overlay entrypoint script for suspendable jobs")
	assert.NotEmpty(t, buildContainer.Args,
		"build container Args must carry the original command when the job is suspendable")
}

// TestCreateBuildAndHelperContainers_SuspendableJob_HasSuspendImageTagEnvVar asserts
// that for a suspendable job the SUSPEND_IMAGE_TAG env var is appended to the build
// container with the image name as its value.
func TestCreateBuildAndHelperContainers_SuspendableJob_HasSuspendImageTagEnvVar(t *testing.T) {
	const imageName = "test-image:v1.2.3"
	e := newContainerTestExecutor(t, imageName, true)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	var found bool
	for _, env := range buildContainer.Env {
		if env.Name == "SUSPEND_IMAGE_TAG" {
			found = true
			assert.Equal(t, imageName, env.Value,
				"SUSPEND_IMAGE_TAG value must equal the build image name")
			break
		}
	}
	assert.True(t, found, "SUSPEND_IMAGE_TAG env var must be present in build container for suspendable jobs")
}

// TestCreateBuildAndHelperContainers_SuspendableJob_BuildContainerHasSuspendMounts
// asserts that the build container for a suspendable job includes the three suspend
// volume mounts (PVC at /persist, ConfigMap at /runner-overlay-init, PVC subPath at
// /builds).
func TestCreateBuildAndHelperContainers_SuspendableJob_BuildContainerHasSuspendMounts(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	mountPaths := make([]string, len(buildContainer.VolumeMounts))
	for i, m := range buildContainer.VolumeMounts {
		mountPaths[i] = m.MountPath
	}

	assert.Contains(t, mountPaths, suspendPVCMountPath,
		"build container must mount PVC at %s", suspendPVCMountPath)
	assert.Contains(t, mountPaths, overlayScriptDir,
		"build container must mount ConfigMap at %s", overlayScriptDir)
	assert.Contains(t, mountPaths, suspendBuildsVolumeMount,
		"build container must mount PVC subPath at %s", suspendBuildsVolumeMount)
}

// TestCreateBuildAndHelperContainers_SuspendableJob_HelperContainerHasSuspendMount
// asserts that for a suspendable job the helper container receives the builds-dir
// volume mount produced by suspendHelperContainerVolumeMounts() (the PVC subPath
// mount at /builds).
func TestCreateBuildAndHelperContainers_SuspendableJob_HelperContainerHasSuspendMount(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	_, helperContainer, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	mountPaths := make([]string, len(helperContainer.VolumeMounts))
	for i, m := range helperContainer.VolumeMounts {
		mountPaths[i] = m.MountPath
	}

	assert.Contains(t, mountPaths, suspendBuildsVolumeMount,
		"helper container must have the builds-dir volume mount from suspendHelperContainerVolumeMounts()")
}

// TestCreateBuildAndHelperContainers_BothFlags_EntrypointThreadedIntoArgs asserts
// that when both suspend and KubernetesHonorEntrypoint are active the image's
// custom entrypoint is prepended to args so the overlay script chains:
// pivot_root → exec image_entrypoint runner_shell.
func TestCreateBuildAndHelperContainers_BothFlags_EntrypointThreadedIntoArgs(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	e.options.Image.Entrypoint = []string{"/custom-entrypoint.sh", "--init"}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.KubernetesHonorEntrypoint, Value: "true"},
	)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	// Full args: [entrypoint..., runner_shell_script_args...]
	require.GreaterOrEqual(t, len(buildContainer.Args), 3,
		"args must contain entrypoint (2 parts) + runner shell script")
	assert.Equal(t, "/custom-entrypoint.sh", buildContainer.Args[0])
	assert.Equal(t, "--init", buildContainer.Args[1])
	assert.Equal(t, "bash", buildContainer.Args[2],
		"runner shell must follow the entrypoint in args")
	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command,
		"overlay script must always be Command when job is suspendable")
}

// TestCreateBuildAndHelperContainers_BothFlags_NoCustomEntrypoint_ArgsAreRunnerShell
// asserts that when both flags are on but the image has no custom entrypoint,
// args are just the runner shell — no empty entries prepended.
func TestCreateBuildAndHelperContainers_BothFlags_NoCustomEntrypoint_ArgsAreRunnerShell(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", true)
	// no Entrypoint set on the image
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.KubernetesHonorEntrypoint, Value: "true"},
	)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	// When no image entrypoint is set, args must be exactly the runner shell —
	// no empty or spurious entries prepended.
	assert.Equal(t, []string{"bash"}, buildContainer.Args,
		"args must be exactly the runner shell when no custom entrypoint is configured")
	assert.Equal(t, []string{"/bin/sh", overlayScriptPath}, buildContainer.Command,
		"overlay script must always be Command when job is suspendable")
}

// TestCreateBuildAndHelperContainers_NonSuspendableJob_NoOverlayCommand asserts
// that for a non-suspendable job the build container Command is NOT the overlay
// script and SUSPEND_IMAGE_TAG is not present in its env vars.
func TestCreateBuildAndHelperContainers_NonSuspendableJob_NoOverlayCommand(t *testing.T) {
	e := newContainerTestExecutor(t, "test-image:latest", false)

	buildContainer, _, err := e.createBuildAndHelperContainers()
	require.NoError(t, err)

	overlayCmd := []string{"/bin/sh", overlayScriptPath}
	assert.NotEqual(t, overlayCmd, buildContainer.Command,
		"non-suspendable job must not use the overlay entrypoint script as Command")

	for _, env := range buildContainer.Env {
		if env.Name == "SUSPEND_IMAGE_TAG" {
			t.Errorf("non-suspendable job must not have SUSPEND_IMAGE_TAG in build container env, but found %v", env)
		}
	}
}
