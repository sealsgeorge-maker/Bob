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

func TestPodHealthWatcher_OnError(t *testing.T) {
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
	}

	for tn, tc := range tests {
		t.Run(tn, func(t *testing.T) {
			kubeClient := fake.NewSimpleClientset()
			ctx := context.TODO()
			factory := informers.NewBuildInformerFactory(kubeClient, podNamespace, nil)

			podWatcher, err := health.NewWatcher(factory)
			assert.NoError(t, err)
			assert.NotNil(t, podWatcher)

			podWatcher.ForPod(podName)

			podErr := podWatcher.OnError()

			_, err = kubeClient.CoreV1().Pods(tc.pod.Namespace).Create(ctx, tc.pod, metav1.CreateOptions{})
			assert.NoError(t, err, "pod creation")

			err = waitForError(podErr, 20*time.Millisecond)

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

func ptr[T any](val T) *T { return &val }
