//go:build !integration

package kubernetes

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// newSuspendableExecutor builds an executor with a fake kube client, PVC
// size config, and the SuspendableEnvironments FF enabled for a job that
// sets SuspendOnSuccess. It mirrors the pattern used by newTestExecutorForResume
// in suspend_test.go.
func newSuspendableExecutor(t *testing.T) *executor {
	t.Helper()

	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		SuspendPVCSize: "10Gi",
	})
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
	return e
}

// hasPVCCreate reports whether the kube action list contains at least one PVC
// "create" action.
func hasPVCCreate(actions []k8stesting.Action) bool {
	for _, a := range actions {
		if a.GetVerb() == "create" && a.GetResource().Resource == "persistentvolumeclaims" {
			return true
		}
	}
	return false
}

// hasConfigMapCreate reports whether the kube action list contains at least one
// ConfigMap "create" action.
func hasConfigMapCreate(actions []k8stesting.Action) bool {
	for _, a := range actions {
		if a.GetVerb() == "create" && a.GetResource().Resource == "configmaps" {
			return true
		}
	}
	return false
}

// TestEnsureSuspendResources_NonSuspendableJob_NoAPICallsAndNoError verifies
// that ensureSuspendResources is a no-op for jobs that are not suspendable.
func TestEnsureSuspendResources_NonSuspendableJob_NoAPICallsAndNoError(t *testing.T) {
	// Non-suspendable: SuspendOnSuccess=false and FF disabled (default from helper).
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{
		SuspendPVCSize: "10Gi",
	})
	// Ensure SuspendOnSuccess is false (zero value) and no FF variable is set.
	e.Build.Job.SuspendOptions = spec.SuspendOptions{}

	err := e.ensureSuspendResources(t.Context())

	require.NoError(t, err)
	actions := e.kubeClient.(*fake.Clientset).Actions()
	assert.Empty(t, actions, "no kube API calls expected for a non-suspendable job")
}

// TestEnsureSuspendResources_FirstRun_CreatesPVCAndConfigMap verifies that a
// first-run suspendable job (isResume=false) creates both a PVC and a ConfigMap.
func TestEnsureSuspendResources_FirstRun_CreatesPVCAndConfigMap(t *testing.T) {
	e := newSuspendableExecutor(t)
	// isResume is false by default (zero value).

	err := e.ensureSuspendResources(t.Context())

	require.NoError(t, err)
	actions := e.kubeClient.(*fake.Clientset).Actions()
	assert.True(t, hasPVCCreate(actions), "expected a PVC create action")
	assert.True(t, hasConfigMapCreate(actions), "expected a ConfigMap create action")
}

// TestEnsureSuspendResources_ResumeJob_SkipsPVCCreatesConfigMapOnly verifies
// that a resume job skips PVC creation but still creates the overlay ConfigMap.
func TestEnsureSuspendResources_ResumeJob_SkipsPVCCreatesConfigMapOnly(t *testing.T) {
	e := newSuspendableExecutor(t)
	e.isResume = true

	err := e.ensureSuspendResources(t.Context())

	require.NoError(t, err)
	actions := e.kubeClient.(*fake.Clientset).Actions()
	assert.False(t, hasPVCCreate(actions), "resume job must not create a PVC")
	assert.True(t, hasConfigMapCreate(actions), "resume job must still create the overlay ConfigMap")
}

// TestEnsureSuspendResources_PVCCreateFails_ReturnsError verifies that a
// failure from the PVC create call is surfaced with the expected error prefix.
func TestEnsureSuspendResources_PVCCreateFails_ReturnsError(t *testing.T) {
	e := newSuspendableExecutor(t)
	e.kubeClient.(*fake.Clientset).PrependReactor(
		"create", "persistentvolumeclaims",
		func(_ k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("quota exceeded")
		},
	)

	err := e.ensureSuspendResources(t.Context())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "creating suspend PVC")
}

// TestEnsureSuspendResources_ConfigMapCreateFails_ReturnsError verifies that
// a failure from the ConfigMap create call is surfaced with the expected error
// prefix. PVC creation succeeds (default fake behaviour).
func TestEnsureSuspendResources_ConfigMapCreateFails_ReturnsError(t *testing.T) {
	e := newSuspendableExecutor(t)
	e.kubeClient.(*fake.Clientset).PrependReactor(
		"create", "configmaps",
		func(_ k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("configmap quota exceeded")
		},
	)

	err := e.ensureSuspendResources(t.Context())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "creating overlay ConfigMap")
}
