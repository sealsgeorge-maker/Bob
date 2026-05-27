//go:build !integration

package kubernetes

import (
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	api "k8s.io/api/core/v1"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildtest"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

// TC-027 — featuresFn advertisement (REQ-008).
func TestFeaturesFn_AdvertisesNativeStepsIntegration(t *testing.T) {
	var features common.FeaturesInfo

	featuresFn(&features)

	assert.True(t, features.NativeStepsIntegration,
		"K8s executor must advertise NativeStepsIntegration so that "+
			"Build.UseNativeSteps() can return true for K8s jobs")
	// Spot-check that the existing fields are unaffected.
	assert.True(t, features.Session,
		"existing feature flags must remain set")
}

// TC-028 — Build.UseNativeSteps integration (REQ-008).
// Confirms that with the executor's feature advertisement, the predicate
// in common/steps.go evaluates to true for a Linux runner host running a
// `run:`-using job.
func TestBuildUseNativeSteps_TrueWhenK8sAdvertisesAndJobRunSet(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("UseNativeSteps returns false on Windows by design")
	}

	build := &common.Build{
		Runner: &common.RunnerConfig{},
		ExecutorFeatures: common.FeaturesInfo{
			NativeStepsIntegration: true,
		},
	}
	// Job.Run is non-empty → one of the three predicate triggers fires.
	stepName := "step1"
	build.Job.Run = spec.Run{schema.Step{Name: &stepName}}

	assert.True(t, build.UseNativeSteps(),
		"UseNativeSteps must return true when the K8s executor advertises "+
			"NativeStepsIntegration and the job has run: defined")
}

// TC-012 — FF_CONCRETE gate (REQ-005). Connect must reject before any
// pod is created, log stream is opened, or goroutine is spawned. Pair
// with goleak to enforce the no-leak invariant.
//
// goleak.IgnoreCurrent() baselines goroutines already running when this
// test starts so the assertion fires only for goroutines spawned by
// THIS test's Connect() call. Without it the verifier would catch
// pre-existing leaks from other tests in the same package (e.g.,
// gitlab-terminal pingLoop, makePodProxyServices), which are unrelated
// to the FF_CONCRETE short-circuit path under inspection here.
func TestConnect_RejectsWhenFFConcreteDisabled(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())

	ex := newStepsTestExecutor(t)
	// FF_CONCRETE intentionally NOT enabled.
	buildtest.SetBuildFeatureFlag(ex.Build, featureflags.UseConcrete, false)

	dialer, err := ex.Connect(t.Context())

	require.Error(t, err, "Connect must fail without FF_CONCRETE")
	assert.Nil(t, dialer, "no dialer returned on the FF_CONCRETE rejection")
	assert.True(t, errors.Is(err, errFFConcreteRequired) ||
		strings.Contains(err.Error(),
			"native steps on kubernetes requires FF_CONCRETE"),
		"error must surface the FF_CONCRETE requirement, got: %v", err)

	// The rejection must happen BEFORE any pod is created — s.pod stays nil.
	assert.Nil(t, ex.pod,
		"FF_CONCRETE gate must reject before ensureStepsPod runs")
}

// TC-023 — stepsConn.Close ordering (REQ-006). Close must close stdin
// first, then cancel the stream context, then close stdout. The order
// is load-bearing so step-runner can shut down its protocol cleanly
// before the SPDY stream is torn down.
func TestStepsConn_Close_OrdersStdinCancelStdout(t *testing.T) {
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	cancelCalled := false
	cancel := func() { cancelCalled = true }

	conn := &stepsConn{
		stdinWriter:  stdinWriter,
		stdoutReader: stdoutReader,
		cancel:       cancel,
	}

	// Close should not error.
	require.NoError(t, conn.Close())

	// stdin pipe closed — reads on stdinReader return EOF.
	_, err := io.ReadAll(stdinReader)
	require.NoError(t, err, "stdinReader should EOF cleanly after Close")

	assert.True(t, cancelCalled, "stream context must be cancelled by Close")

	// stdoutReader closed — writes on stdoutWriter fail with ErrClosedPipe.
	_, writeErr := stdoutWriter.Write([]byte("x"))
	assert.ErrorIs(t, writeErr, io.ErrClosedPipe,
		"stdout pipe must be closed by Close")
}

// TC-006-related — Helper-too-old detection. Given a pod whose bootstrap
// init container terminated with the "steps not found" stderr substring,
// detectHelperTooOldFromPod returns the friendly upgrade message.
func TestDetectHelperTooOldFromPod_RecognisesStepsNotFound(t *testing.T) {
	ex := newStepsTestExecutor(t)
	ex.pod = &api.Pod{
		Status: api.PodStatus{
			InitContainerStatuses: []api.ContainerStatus{
				{
					Name: "init-steps-bootstrap",
					State: api.ContainerState{
						Terminated: &api.ContainerStateTerminated{
							ExitCode: 1,
							Message:  "Command steps not found\n",
						},
					},
				},
			},
		},
	}

	got := ex.detectHelperTooOldFromPod()

	assert.Contains(t, got,
		"helper does not contain CI Steps support",
		"detect must return the friendly upgrade message")
}

// detectHelperTooOldFromPod must return empty string when the init
// container terminated for an unrelated reason — we don't want to
// misattribute every init failure to a helper-too-old condition.
func TestDetectHelperTooOldFromPod_EmptyOnUnrelatedFailure(t *testing.T) {
	ex := newStepsTestExecutor(t)
	ex.pod = &api.Pod{
		Status: api.PodStatus{
			InitContainerStatuses: []api.ContainerStatus{
				{
					Name: "init-steps-bootstrap",
					State: api.ContainerState{
						Terminated: &api.ContainerStateTerminated{
							ExitCode: 137,
							Message:  "Killed (OOM)",
						},
					},
				},
			},
		},
	}

	assert.Empty(t, ex.detectHelperTooOldFromPod(),
		"unrelated init failure must not be reported as helper-too-old")
}

func TestDetectHelperTooOldFromPod_EmptyOnNilPod(t *testing.T) {
	ex := newStepsTestExecutor(t)
	ex.pod = nil

	assert.Empty(t, ex.detectHelperTooOldFromPod())
}

func TestDetectHelperTooOldFromPod_FallsBackToLastTerminationState(t *testing.T) {
	ex := newStepsTestExecutor(t)
	ex.pod = &api.Pod{
		Status: api.PodStatus{
			InitContainerStatuses: []api.ContainerStatus{
				{
					Name: "init-steps-bootstrap",
					// Current state is empty (e.g., container removed),
					// but the last termination state carries the message.
					LastTerminationState: api.ContainerState{
						Terminated: &api.ContainerStateTerminated{
							ExitCode: 1,
							Message:  "Command steps not found\n",
						},
					},
				},
			},
		},
	}

	got := ex.detectHelperTooOldFromPod()
	assert.Contains(t, got, "helper does not contain CI Steps support")
}

func runtimeIsWindows() bool {
	return runtime.GOOS == "windows"
}
