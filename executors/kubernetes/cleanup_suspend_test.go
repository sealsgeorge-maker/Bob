//go:build !integration

package kubernetes

import (
	"testing"

	"github.com/stretchr/testify/assert"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

// newCleanupTestExecutor creates a minimal executor wired with a fake
// Kubernetes client, suitable for driving Cleanup() in unit tests.
func newCleanupTestExecutor(t *testing.T) *executor {
	t.Helper()
	return newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
}

// hasDelete reports whether the recorded fake-client actions contain at least
// one delete action targeting the given resource kind (e.g. "persistentvolumeclaims",
// "configmaps").
func hasDelete(c *fake.Clientset, resource string) bool {
	for _, a := range c.Actions() {
		if a.GetVerb() == "delete" && a.GetResource().Resource == resource {
			return true
		}
	}
	return false
}

// markSuspendableFFOn enables the SuspendableEnvironments feature flag on the
// build's job and sets SuspendOnSuccess so isSuspendableJob() returns true.
func markSuspendableFFOn(e *executor) {
	e.Build.Job.SuspendOptions = spec.SuspendOptions{SuspendOnSuccess: true}
	e.Build.Job.Variables = append(e.Build.Job.Variables,
		spec.Variable{Key: featureflags.SuspendableEnvironments, Value: "true"},
	)
}

// TestCleanup_NotSuspended_FirstRunWithPVC_DeletesPVC verifies that a normal
// (non-suspended) Cleanup of a first-run job that created a suspend PVC
// actually issues a delete call for that PVC.
//
// This covers the "shouldDeleteSuspendRootfsPVC == true" branch of Cleanup.
func TestCleanup_NotSuspended_FirstRunWithPVC_DeletesPVC(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	// isResume = false (zero value) -> shouldDeleteSuspendRootfsPVC == true.

	e.Cleanup()

	assert.True(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"Cleanup() must delete the rootfs PVC for a first-run, non-suspended job")
}

// TestCleanup_NotSuspended_ResumeNoPod_RetainsPVC verifies that a resume job
// whose Prepare failed (pod == nil) does NOT delete the inherited PVC during
// Cleanup, so the user can retry the resume.
//
// This covers the "shouldDeleteSuspendRootfsPVC == false" branch of Cleanup
// (resume + no pod).
func TestCleanup_NotSuspended_ResumeNoPod_RetainsPVC(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.isResume = true
	e.pod = nil

	e.Cleanup()

	assert.False(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"Cleanup() must NOT delete the inherited PVC when a resume's Prepare failed")
}

// TestCleanup_NotSuspended_ResumeWithPod_DeletesPVC verifies that a resume job
// that successfully created a pod (Prepare succeeded, b.run() entered) deletes
// the inherited PVC on Cleanup once the workload completed.
func TestCleanup_NotSuspended_ResumeWithPod_DeletesPVC(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.isResume = true
	e.pod = &api.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"},
	}

	e.Cleanup()

	assert.True(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"Cleanup() must delete the inherited PVC when the resume actually ran")
}

// TestCleanup_SuspendableJob_DeletesOverlayConfigMap verifies that a
// suspendable job (FF on + SuspendOnSuccess) issues a delete for the overlay
// ConfigMap during Cleanup, regardless of whether the job was suspended.
//
// This covers the isSuspendableJob() == true branch in Cleanup that drives
// deleteOverlayConfigMap.
func TestCleanup_SuspendableJob_DeletesOverlayConfigMap(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	markSuspendableFFOn(e)
	// not suspended, no PVC; we only care about the ConfigMap delete branch.

	e.Cleanup()

	assert.True(t, hasDelete(e.kubeClient.(*fake.Clientset), "configmaps"),
		"Cleanup() must delete the overlay ConfigMap for a suspendable job")
}

// TestCleanup_NonSuspendableJob_DoesNotDeleteOverlayConfigMap verifies that a
// regular (non-suspendable) Cleanup does NOT issue a delete against ConfigMaps,
// covering the isSuspendableJob() == false branch.
func TestCleanup_NonSuspendableJob_DoesNotDeleteOverlayConfigMap(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	// No suspend options, no FF -> isSuspendableJob() == false.

	e.Cleanup()

	assert.False(t, hasDelete(e.kubeClient.(*fake.Clientset), "configmaps"),
		"Cleanup() must not delete ConfigMaps for a non-suspendable job")
}

// TestCleanup_Suspended_SuspendableJob_DeletesConfigMapButNotPVC verifies the
// combined invariants for a successfully suspended job: the PVC must be
// retained (so resume can re-attach) but the overlay ConfigMap must still be
// deleted (Cleanup is the canonical place where the CM is reaped — pod deletion
// does not garbage-collect it because no OwnerReference is set).
func TestCleanup_Suspended_SuspendableJob_DeletesConfigMapButNotPVC(t *testing.T) {
	e := newTestExecutorWithKubeClient(t, &common.KubernetesConfig{})
	markSuspendableFFOn(e)
	e.suspended = true
	e.suspendRootfsPVCName = "gl-runner-env-abc"

	e.Cleanup()

	c := e.kubeClient.(*fake.Clientset)
	assert.False(t, hasDelete(c, "persistentvolumeclaims"),
		"suspended Cleanup must retain the PVC")
	assert.True(t, hasDelete(c, "configmaps"),
		"suspended Cleanup must still delete the overlay ConfigMap")
}

// TestCleanup_NonResumeJob_WithPVC_DeletesPVC verifies that a non-resume job
// with a PVC name set issues a delete for that PVC during Cleanup.
// shouldDeleteSuspendRootfsPVC returns true when isResume==false.
func TestCleanup_NonResumeJob_WithPVC_DeletesPVC(t *testing.T) {
	e := newCleanupTestExecutor(t)
	e.isResume = false
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.suspended = false

	e.Cleanup()

	assert.True(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"Cleanup() must delete PVC when isResume=false and suspendRootfsPVCName is set")
}

// TestCleanup_ResumeJob_PodExists_DeletesPVC verifies that a resume job whose
// pod was successfully created issues a delete for the inherited PVC.
// shouldDeleteSuspendRootfsPVC returns true when isResume==true and pod!=nil.
func TestCleanup_ResumeJob_PodExists_DeletesPVC(t *testing.T) {
	e := newCleanupTestExecutor(t)
	e.isResume = true
	e.pod = &api.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"},
	}
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.suspended = false

	e.Cleanup()

	assert.True(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"Cleanup() must delete PVC when isResume=true and pod was created")
}

// TestCleanup_ResumeJob_NoPod_RetainsPVC verifies that a resume job that
// failed during Prepare (pod==nil) does NOT delete the inherited PVC.
// shouldDeleteSuspendRootfsPVC returns false when isResume==true and pod==nil.
func TestCleanup_ResumeJob_NoPod_RetainsPVC(t *testing.T) {
	e := newCleanupTestExecutor(t)
	e.isResume = true
	e.pod = nil
	e.suspendRootfsPVCName = "gl-runner-env-abc"
	e.suspended = false

	e.Cleanup()

	assert.False(t, hasDelete(e.kubeClient.(*fake.Clientset), "persistentvolumeclaims"),
		"Cleanup() must NOT delete PVC when isResume=true and pod is nil (Prepare failed)")
}
