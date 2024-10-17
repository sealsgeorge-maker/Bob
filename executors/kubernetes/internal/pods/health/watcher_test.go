//go:build !integration

package health_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/informers"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pods/health"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const (
	podNamespace = "some-namespace"
	podName      = "some-pod"
)

func TestPodHealthWatcher_TerminalErrors(t *testing.T) {
	tests := map[string]struct {
		pod         *v1.Pod
		expectedErr string
	}{
		"no error": {
			pod: simplePod(),
		},
		"with deletion timestamp": {
			pod:         podWithDeletionTimestamp(),
			expectedErr: `pod "some-namespace/some-pod" is being deleted`,
		},
		"with disruption": {
			pod:         podWithDisruption("some-reason", "some-message"),
			expectedErr: `pod "some-namespace/some-pod" is disrupted: reason "some-reason", message "some-message"`,
		},
		"with invalid image name": {
			pod:         podWithContainerStatus(containerStatusInvalidImage),
			expectedErr: `image pull failed: some-message-about-invalid-image`,
		},
		"with pull error": {
			pod:         podWithContainerStatus(containerStatusPullError),
			expectedErr: `pulling image "some-image" for container some-container: image pull failed: some-message-about-image-pull-error`,
		},
		"with pull backoff": {
			pod:         podWithContainerStatus(containerStatusPullBackoff),
			expectedErr: `pulling image "some-image" for container some-container: image pull failed: some-message-about-image-pull-backoff`,
		},
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			kubeClient := fake.NewSimpleClientset()
			ctx, cancel := context.WithCancel(context.TODO())
			defer cancel()

			factory := informers.NewBuildInformerFactory(ctx, kubeClient, podNamespace, nil)

			podWatcher, err := health.NewWatcher(factory)
			assert.NoError(t, err)
			assert.NotNil(t, podWatcher)

			podWatcher.ForPod(podName)

			podErrs := podWatcher.TerminalErrors()
			defer podErrs.Stop()

			_, err = kubeClient.CoreV1().Pods(tc.pod.Namespace).Create(ctx, tc.pod, metav1.CreateOptions{})
			assert.NoError(t, err, "pod creation")

			err = waitForError(podErrs.Events(), 20*time.Millisecond)

			if tc.expectedErr == "" {
				assert.NoError(t, err)
				return
			}

			assert.Error(t, err)
			assert.Equal(t, tc.expectedErr, err.Error())
		})
	}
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

	return pod
}

func podWithDisruption(reason, message string) *v1.Pod {
	pod := simplePod()

	pod.Status.Conditions = append(pod.Status.Conditions, v1.PodCondition{
		Type:    v1.DisruptionTarget,
		Status:  v1.ConditionTrue,
		Message: message,
		Reason:  reason,
	})

	return pod
}

func podWithDeletionTimestamp() *v1.Pod {
	pod := simplePod()
	pod.DeletionTimestamp = ptr(metav1.Now())
	return pod
}

func podWithContainerStatus(containerStatus v1.ContainerStatus) *v1.Pod {
	pod := simplePod()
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

func ptr[T any](val T) *T { return &val }
