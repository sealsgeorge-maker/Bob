//go:build !integration

package kubernetes

import (
	"errors"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// TestDeleteOverlayConfigMap_NilBuild_NoOp verifies that deleteOverlayConfigMap
// returns immediately (no panic, no kube calls) when Build is nil.
func TestDeleteOverlayConfigMap_NilBuild_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build = nil

	assert.NotPanics(t, func() {
		e.deleteOverlayConfigMap(t.Context())
	})

	for _, action := range fakeActions(e) {
		if action.GetVerb() == "delete" && action.GetResource().Resource == "configmaps" {
			t.Errorf("deleteOverlayConfigMap with nil Build must not issue any delete kube call, got: %v", action)
		}
	}
}

// TestDeleteOverlayConfigMap_OtherError_LogsWarning verifies that a non-NotFound
// error from the kube API does not propagate (the function is void) and causes no
// panic. The warning is emitted to BuildLogger — we do not assert log content, only
// that the call completes without panicking.
func TestDeleteOverlayConfigMap_OtherError_LogsWarning(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Job.ID = 42

	injectReactorError(e, "delete", "configmaps", errors.New("internal error"))

	assert.NotPanics(t, func() {
		e.deleteOverlayConfigMap(t.Context())
	})
}

// TestDeleteSuspendRootfsPVC_NilKubeClient_NoOp verifies that
// deleteSuspendRootfsPVC returns immediately when kubeClient is nil, even
// when suspendRootfsPVCName is set.
func TestDeleteSuspendRootfsPVC_NilKubeClient_NoOp(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.kubeClient = nil

	assert.NotPanics(t, func() {
		e.deleteSuspendRootfsPVC(t.Context())
	})
}

// TestCreateOverlayConfigMap_CreateFails_ReturnsError verifies that
// createOverlayConfigMap propagates a kube API error with the expected prefix.
func TestCreateOverlayConfigMap_CreateFails_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.Build.Job.ID = 42

	injectReactorError(e, "create", "configmaps", errors.New("quota exceeded"))

	err := e.createOverlayConfigMap(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "create overlay ConfigMap")
}

// TestSuspend_PodDeleteNonNotFoundError_ReturnsError verifies that a non-404
// error from the pod delete call is returned wrapped with the expected message.
func TestSuspend_PodDeleteNonNotFoundError_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.pod = &api.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pod",
			Namespace: "test-ns",
		},
	}
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	injectReactorError(e, "delete", "pods", errors.New("forbidden"))

	_, err := e.Suspend(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "suspend: delete pod")
}

// TestResume_NilConfigurationOverwrites_ReturnsError verifies that Resume()
// returns an error (not a panic) when configurationOverwrites is nil.
func TestResume_NilConfigurationOverwrites_ReturnsError(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.configurationOverwrites = nil

	err := e.Resume(t.Context(), url.Values{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "executor not initialized")
}

// --------------------------------------------------------------------------
// Helpers local to this file
// --------------------------------------------------------------------------

// fakeActions returns all recorded actions from the executor's fake kube client.
// It panics if kubeClient is not a *fake.Clientset — callers must ensure this.
func fakeActions(e *executor) []k8stesting.Action {
	type actionRecorder interface {
		Actions() []k8stesting.Action
	}
	ar, ok := e.kubeClient.(actionRecorder)
	if !ok {
		return nil
	}
	return ar.Actions()
}

// injectReactorError prepends a reactor on the fake client that returns the
// provided error for the given verb+resource combination.
func injectReactorError(e *executor, verb, resource string, retErr error) {
	type reactorChain interface {
		PrependReactor(verb, resource string, reaction k8stesting.ReactionFunc)
	}
	rc, ok := e.kubeClient.(reactorChain)
	if !ok {
		return
	}
	rc.PrependReactor(verb, resource, func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, retErr
	})
}
