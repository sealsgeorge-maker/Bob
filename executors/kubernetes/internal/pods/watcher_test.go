//go:build !integration

package pods_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/informers"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pods"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const (
	podNamespace = "some-namespace"
	podName      = "some-pod"
)

func TestPodWatcher_Errors(t *testing.T) {
	tests := map[string]struct {
		pod         *v1.Pod
		expectedErr string
	}{
		"no error": {
			pod: simplePod(),
		},
		"with deletion timestamp": {
			pod:         withDeletionTimestamp(simplePod()),
			expectedErr: `pod "some-namespace/some-pod" is being deleted`,
		},
		"with disruption": {
			pod:         withDisruption(simplePod(), "some-reason", "some-message"),
			expectedErr: `pod "some-namespace/some-pod" is disrupted: reason "some-reason", message "some-message"`,
		},
		"with invalid image name": {
			pod:         withContainerStatus(simplePod(), containerStatusInvalidImage),
			expectedErr: `image pull failed: some-message-about-invalid-image`,
		},
		"with pull error": {
			pod:         withContainerStatus(simplePod(), containerStatusPullError),
			expectedErr: `pulling image "some-image" for container some-container: image pull failed: some-message-about-image-pull-error`,
		},
		"with pull backoff": {
			pod:         withContainerStatus(simplePod(), containerStatusPullBackoff),
			expectedErr: `pulling image "some-image" for container some-container: image pull failed: some-message-about-image-pull-backoff`,
		},
		"with succeeded": {
			pod:         withPhase(simplePod(), v1.PodSucceeded),
			expectedErr: `pod "some-namespace/some-pod" already succeeded before it begins running`,
		},
		"with failed": {
			pod:         withPhase(simplePod(), v1.PodFailed),
			expectedErr: `pod "some-namespace/some-pod" has failed`,
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			kubeClient := fake.NewSimpleClientset()
			ctx, cancel := context.WithTimeout(context.TODO(), 10*time.Second)
			t.Cleanup(cancel)

			factory := informers.NewBuildInformerFactory(ctx, kubeClient, informers.BuildInformerFactoryConfig{
				Namespace: podNamespace,
			})

			podWatcher, err := pods.NewWatcher(factory)
			require.NoError(t, err)
			require.NotNil(t, podWatcher)

			podWatcher.ForPod(podName)

			_, err = kubeClient.CoreV1().Pods(tc.pod.Namespace).Create(ctx, tc.pod, metav1.CreateOptions{})
			assert.NoError(t, err, "pod creation")

			err = waitForError(podWatcher.Errors(ctx), 20*time.Millisecond)

			if tc.expectedErr == "" {
				assert.NoError(t, err)
				return
			}

			if assert.Error(t, err) {
				assert.Equal(t, tc.expectedErr, err.Error())
			}
		})
	}
}

func TestPodWatcher_IsRunning(t *testing.T) {
	tests := map[string]struct {
		podToAdd          *v1.Pod
		containersToCheck []string
		expectedErrMsg    string
		expectedLogMsg    string
	}{
		"no pods": {
			expectedErrMsg: "not ready in time",
		},
		"pod not running": {
			podToAdd:       simplePod(),
			expectedErrMsg: "not ready in time",
			expectedLogMsg: join(
				"Waiting for pod some-namespace/some-pod to be running, status is Pending",
				"\t"+`random-condition-reason: "random-condition-message"`,
			),
		},
		"pod running": {
			podToAdd: withPhase(simplePod(), v1.PodRunning),
		},
		"pod running, container not ready": {
			podToAdd:          withPhase(simplePod(), v1.PodRunning),
			containersToCheck: []string{"some-container"},
			expectedErrMsg:    "not ready in time",
			expectedLogMsg: join(
				"Waiting for pod some-namespace/some-pod to be running, status is Running",
				"\t"+`random-condition-reason: "random-condition-message"`,
			),
		},
		"pod running, container ready": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusReady("some-container")), v1.PodRunning),
			containersToCheck: []string{"some-container"},
		},
		"container ready, pod not running": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusReady("some-container")), v1.PodUnknown),
			containersToCheck: []string{"some-container"},
			expectedErrMsg:    "not ready in time",
			expectedLogMsg: join(
				"Waiting for pod some-namespace/some-pod to be running, status is Unknown",
				"\t"+`random-condition-reason: "random-condition-message"`,
			),
		},
		"all running but some terminal error": {
			podToAdd: withDisruption(
				withPhase(withContainerStatus(simplePod(), containerStatusReady("some-container")), v1.PodRunning),
				"blipp", "blupp",
			),
			containersToCheck: []string{"some-container"},
			expectedErrMsg:    `is disrupted: reason "blipp", message "blupp"`,
		},
		"all running, multiple containers": {
			podToAdd: withContainerStatus(
				withContainerStatus(
					withPhase(simplePod(), v1.PodRunning),
					containerStatusReady("some-container"),
				),
				containerStatusReady("some-other-container"),
			),
			containersToCheck: []string{"some-container", "some-other-container"},
		},
	}

	for _, cachedPod := range []bool{true, false} {
		t.Run(fmt.Sprintf("cachedPod:%t", cachedPod), func(t *testing.T) {
			for tn, tc := range tests {
				t.Run(tn, func(t *testing.T) {
					kubeClient := fake.NewSimpleClientset()

					ctx, cancel := context.WithCancel(context.TODO())
					defer cancel()

					// when mimicking cached pods, we add them before the informer is up
					if pod := tc.podToAdd; cachedPod && pod != nil {
						_, err := kubeClient.CoreV1().Pods(pod.GetNamespace()).Create(ctx, pod, metav1.CreateOptions{})
						require.NoError(t, err, "adding pod before informer is up")
					}

					factory := informers.NewBuildInformerFactory(ctx, kubeClient, informers.BuildInformerFactoryConfig{
						Namespace: podNamespace,
					})

					podWatcher, err := pods.NewWatcher(factory)
					assert.NoError(t, err)
					assert.NotNil(t, podWatcher)

					// when not mimicking cached pods, we add them after the informer is up
					if pod := tc.podToAdd; !cachedPod && pod != nil {
						_, err := kubeClient.CoreV1().Pods(pod.GetNamespace()).Create(ctx, pod, metav1.CreateOptions{})
						require.NoError(t, err, "adding pod after informer is up")
					}

					podWatcher.ForPod(podName)

					waitCtx, waitCancel := context.WithTimeout(ctx, time.Millisecond)
					defer waitCancel()

					logSink := &bytes.Buffer{}
					err = podWatcher.IsRunning(waitCtx, logSink, tc.containersToCheck...)

					assert.Equal(t, tc.expectedLogMsg, logSink.String())

					if msg := tc.expectedErrMsg; msg == "" {
						assert.NoError(t, err)
						return
					}

					if assert.Error(t, err) {
						assert.Contains(t, err.Error(), tc.expectedErrMsg)
					}
				})
			}
		})
	}
}

func TestPodWatcher_IsContainerRunning(t *testing.T) {
	tests := map[string]struct {
		podToAdd          *v1.Pod
		containersToCheck []string
		expectedErrMsg    string
	}{
		"pod not running": {
			podToAdd:       simplePod(),
			expectedErrMsg: "not ready in time",
		},
		"container not found": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusRunning("some-container")), v1.PodRunning),
			containersToCheck: []string{"some-other-container"},
			expectedErrMsg:    "not ready in time",
		},
		"container ready but not running": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusReady("some-container")), v1.PodRunning),
			containersToCheck: []string{"some-container"},
			expectedErrMsg:    "not ready in time",
		},
		"container ready and running": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusRunning("some-container")), v1.PodRunning),
			containersToCheck: []string{"some-container"},
		},
		"container terminated with non-zero": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusTerminated("some-container", 42)), v1.PodRunning),
			containersToCheck: []string{"some-container"},
			expectedErrMsg:    "not ready in time",
		},
		"container terminated with zero": {
			podToAdd:          withPhase(withContainerStatus(simplePod(), containerStatusTerminated("some-container", 0)), v1.PodRunning),
			containersToCheck: []string{"some-container"},
		},
		"multiple containers": {
			podToAdd:          withContainerStatus(withPhase(withContainerStatus(simplePod(), containerStatusTerminated("some-container", 0)), v1.PodRunning), containerStatusRunning("some-other-container")),
			containersToCheck: []string{"some-container", "some-other-container"},
		},
	}

	for _, cachedPod := range []bool{true, false} {
		t.Run(fmt.Sprintf("cachedPod:%t", cachedPod), func(t *testing.T) {
			for name, tc := range tests {
				t.Run(name, func(t *testing.T) {
					kubeClient := fake.NewSimpleClientset()

					ctx, cancel := context.WithCancel(context.TODO())
					defer cancel()

					// when mimicking cached pods, we add them before the informer is up
					if pod := tc.podToAdd; cachedPod && pod != nil {
						_, err := kubeClient.CoreV1().Pods(pod.GetNamespace()).Create(ctx, pod, metav1.CreateOptions{})
						require.NoError(t, err, "adding pod before informer is up")
					}

					factory := informers.NewBuildInformerFactory(ctx, kubeClient, informers.BuildInformerFactoryConfig{
						Namespace: podNamespace,
					})

					podWatcher, err := pods.NewWatcher(factory)
					assert.NoError(t, err)
					assert.NotNil(t, podWatcher)

					// when not mimicking cached pods, we add them after the informer is up
					if pod := tc.podToAdd; !cachedPod && pod != nil {
						_, err := kubeClient.CoreV1().Pods(pod.GetNamespace()).Create(ctx, pod, metav1.CreateOptions{})
						require.NoError(t, err, "adding pod after informer is up")
					}

					podWatcher.ForPod(podName)

					waitCtx, waitCancel := context.WithTimeout(ctx, time.Millisecond)
					defer waitCancel()

					err = podWatcher.IsContainerRunning(waitCtx, nil, tc.containersToCheck...)

					if msg := tc.expectedErrMsg; msg == "" {
						assert.NoError(t, err)
						return
					}

					if assert.Error(t, err) {
						assert.Contains(t, err.Error(), tc.expectedErrMsg)
					}
				})
			}
		})
	}
}

func join(items ...string) string {
	return strings.Join(items, "\n") + "\n"
}

func waitForError(ch <-chan error, timeout time.Duration) error {
	select {
	case err := <-ch:
		return err
	case <-time.After(timeout):
		return nil
	}
}

func simplePod() *v1.Pod {
	pod := &v1.Pod{}
	pod.Name = podName
	pod.Namespace = podNamespace
	pod.Status.Phase = v1.PodPending

	pod.Status.Conditions = append(
		pod.Status.Conditions,
		v1.PodCondition{
			Reason:  "",
			Message: "random-condition-message-without-reason",
		},
		v1.PodCondition{
			Reason:  "random-condition-reason",
			Message: "random-condition-message",
		},
	)

	return pod
}

func withDisruption(pod *v1.Pod, reason, message string) *v1.Pod {
	pod.Status.Conditions = append(pod.Status.Conditions, v1.PodCondition{
		Type:    v1.DisruptionTarget,
		Status:  v1.ConditionTrue,
		Message: message,
		Reason:  reason,
	})
	return pod
}

func withDeletionTimestamp(pod *v1.Pod) *v1.Pod {
	pod.DeletionTimestamp = ptr(metav1.Now())
	return pod
}

func withPhase(pod *v1.Pod, phase v1.PodPhase) *v1.Pod {
	pod.Status.Phase = phase
	return pod
}

func withContainerStatus(pod *v1.Pod, containerStatus v1.ContainerStatus) *v1.Pod {
	pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, containerStatus)
	return pod
}

var containerStatusPullError = v1.ContainerStatus{
	Name:  "some-container",
	Image: "some-image",
	State: v1.ContainerState{
		Waiting: &v1.ContainerStateWaiting{
			Reason:  "ErrImagePull",
			Message: "some-message-about-image-pull-error",
		},
	},
}

var containerStatusPullBackoff = v1.ContainerStatus{
	Name:  "some-container",
	Image: "some-image",
	State: v1.ContainerState{
		Waiting: &v1.ContainerStateWaiting{
			Reason:  "ImagePullBackOff",
			Message: "some-message-about-image-pull-backoff",
		},
	},
}

var containerStatusInvalidImage = v1.ContainerStatus{
	Name: "some-container",
	State: v1.ContainerState{
		Waiting: &v1.ContainerStateWaiting{
			Reason:  "InvalidImageName",
			Message: "some-message-about-invalid-image",
		},
	},
}

func containerStatusRunning(c string) v1.ContainerStatus {
	return v1.ContainerStatus{
		Name: c,
		State: v1.ContainerState{
			Running: &v1.ContainerStateRunning{
				StartedAt: metav1.Now(),
			},
		},
	}
}

func containerStatusTerminated(c string, code int32) v1.ContainerStatus {
	return v1.ContainerStatus{
		Name: c,
		State: v1.ContainerState{
			Terminated: &v1.ContainerStateTerminated{
				ExitCode: code,
			},
		},
	}
}

func containerStatusReady(c string) v1.ContainerStatus {
	return v1.ContainerStatus{
		Name:  c,
		Ready: true,
	}
}

func ptr[T any](val T) *T { return &val }
