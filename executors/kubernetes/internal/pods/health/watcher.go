package health

import (
	"fmt"
	"slices"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pull"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/broadcast"

	v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/informers/core"
	"k8s.io/client-go/tools/cache"
)

type Watcher struct {
	podName          string
	errorBroadcaster *broadcast.Broadcaster[error]
}

type InformerFactory interface {
	Core() core.Interface
	EnsureSynced() error
}

// NewWatcher is watching a pod throughout it's lifetime by using the build informer factory.
func NewWatcher(informerFactory InformerFactory) (*Watcher, error) {
	watcher := &Watcher{
		errorBroadcaster: &broadcast.Broadcaster[error]{},
	}

	// we don't keep track of the handler registration, as we don't deregister this handler ever
	_, err := informerFactory.Core().V1().Pods().Informer().AddEventHandler(cache.FilteringResourceEventHandler{
		Handler: watcher,
		FilterFunc: func(obj interface{}) bool {
			pod, _ := obj.(*v1.Pod)
			return pod.Name == watcher.podName
		},
	})
	if err != nil {
		return nil, err
	}

	if err := informerFactory.EnsureSynced(); err != nil {
		return nil, err
	}

	return watcher, nil
}

// to implement the ResourceEventHandler interface
func (hw *Watcher) OnAdd(obj any) {
	pod, _ := obj.(*v1.Pod)
	hw.handlePod(pod)
}
func (hw *Watcher) OnUpdate(oldObj, newObj any) {
	pod, _ := newObj.(*v1.Pod)
	hw.handlePod(pod)
}
func (hw *Watcher) OnDelete(obj any) {
	pod, _ := obj.(*v1.Pod)
	err := fmt.Errorf("pod %q is deleted", pod.Namespace+"/"+pod.Name)
	hw.sendError(err)
}

// Sets the filter on a specific pod name.
// On retry scenarios, the pod name changes and if we would not filter for specific pod names, we'd end up getting
// events for pods we don't care about (anymore).
// Note: until the pod name is set, no events will be acted on.
func (hw *Watcher) ForPod(podName string) {
	if hw != nil {
		hw.podName = podName
	}
}

// TerminalErrors signals "subscribers" that an error with the pod occurred.
func (hw *Watcher) TerminalErrors() *broadcast.Subscription[error] {
	return hw.errorBroadcaster.Subscribe()
}

func (hw *Watcher) sendError(err error) {
	_ = hw.errorBroadcaster.Broadcast(err)
}

func (hw *Watcher) handlePod(pod *v1.Pod) {
	err := hw.checkTerminalErrors(pod)
	if err != nil {
		hw.sendError(err)
	}
}

func (hw *Watcher) checkTerminalErrors(pod *v1.Pod) error {
	fullPodName := fmt.Sprintf("%s/%s", pod.Namespace, pod.Name)

	dt := podCondition(pod, v1.DisruptionTarget)
	if dt != nil && dt.Status == v1.ConditionTrue {
		return fmt.Errorf("pod %q is disrupted: reason %q, message %q", fullPodName, dt.Reason, dt.Message)
	}

	if pod.DeletionTimestamp != nil {
		return fmt.Errorf("pod %q is being deleted", fullPodName)
	}

	// TODO: check ephemeral containers?
	allContainerStatuses := slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses)
	if err := hw.checkTerminalContainerErrors(allContainerStatuses); err != nil {
		return err
	}

	return nil
}

func (hw *Watcher) checkTerminalContainerErrors(containerStatuses []v1.ContainerStatus) error {
	// TODO: dedup with ./executors/kubernetes/util.go
	for _, containerStatus := range containerStatuses {
		if containerStatus.Ready {
			continue
		}

		waiting := containerStatus.State.Waiting
		if waiting == nil {
			continue
		}

		switch waiting.Reason {
		case "InvalidImageName":
			return &common.BuildError{Inner: fmt.Errorf("image pull failed: %s", waiting.Message)}
		case "ErrImagePull", "ImagePullBackOff":
			msg := fmt.Sprintf("image pull failed: %s", waiting.Message)
			imagePullErr := &pull.ImagePullError{Message: msg, Container: containerStatus.Name, Image: containerStatus.Image}
			return &common.BuildError{Inner: imagePullErr, FailureReason: common.ImagePullFailure}
		}
	}

	return nil
}

func podCondition(pod *v1.Pod, condition v1.PodConditionType) *v1.PodCondition {
	conditions := pod.Status.Conditions
	for i := range conditions {
		if conditions[i].Type == condition {
			return &conditions[i]
		}
	}
	return nil
}
