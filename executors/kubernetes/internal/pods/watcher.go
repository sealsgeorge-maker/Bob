package pods

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync/atomic"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pull"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/broadcast"

	v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/informers/core"
	coreV1 "k8s.io/client-go/informers/core/v1"
	"k8s.io/client-go/tools/cache"
)

type Watcher struct {
	informer         coreV1.PodInformer
	errorBroadcaster *broadcast.Broadcaster[error]
	podBroadcaster   *broadcast.Broadcaster[*v1.Pod]
	podNamespace     string

	podName atomic.Value
}

type InformerFactory interface {
	Core() core.Interface
	EnsureSynced() error
	Namespace() string
}

// NewWatcher is watching a pod throughout it's lifetime by using the build informer factory.
func NewWatcher(informerFactory InformerFactory) (*Watcher, error) {
	watcher := &Watcher{
		informer:     informerFactory.Core().V1().Pods(),
		podNamespace: informerFactory.Namespace(),

		errorBroadcaster: &broadcast.Broadcaster[error]{},
		podBroadcaster:   &broadcast.Broadcaster[*v1.Pod]{},
	}

	// we don't keep track of the handler registration, as we don't deregister this handler ever
	// kubeAPI: pods, list, watch
	_, err := watcher.informer.Informer().AddEventHandler(cache.FilteringResourceEventHandler{
		Handler: watcher,
		FilterFunc: func(obj interface{}) bool {
			pod, _ := obj.(*v1.Pod)
			podName, ok := watcher.podName.Load().(string)
			return ok && podName == pod.Name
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
	_ = hw.errorBroadcaster.Broadcast(err)
}

// Sets the filter on a specific pod name.
// On retry scenarios, the pod name changes and if we would not filter for specific pod names, we'd end up getting
// events for pods we don't care about (anymore).
// Note: until the pod name is set, no events will be acted on.
func (hw *Watcher) ForPod(podName string) {
	hw.podName.Store(podName)
}

// IsRunning waits for the pod to be able to run a build.
// It checks for
// - the pod to be in running phase
// - certain containers to have a ready status
// Logs are produced, if the logSink is non-nil, every time a pod update is observed, until either a terminal error
// occurs or the pod is deemed running.
func (hw *Watcher) IsRunning(ctx context.Context, logSink io.Writer, readyContainers ...string) error {
	return hw.isRunningWithCheck(ctx, logSink, WithReadyContainers(readyContainers))
}

// IsContainerRunning waits for containers to be running
// It checks for
// - the pod to be in running phase
// - certain containers to be in state running
// Logs are produced, if the logSink is non-nil, every time a pod update is observed, until either a terminal error
// occurs or the containers are deemed to be running.
func (hw *Watcher) IsContainerRunning(ctx context.Context, logSink io.Writer, runningContainers ...string) error {
	return hw.isRunningWithCheck(ctx, logSink, WithRunningOrSuccessfulContainers(runningContainers))
}

func (hw *Watcher) isRunningWithCheck(ctx context.Context, logSink io.Writer, checker PodStatusChecker) error {
	// fast path: check cached pod, if any
	if pod, err := hw.cachedPod(); pod != nil && err == nil {
		// if we get a cached pod, we still need to check for terminal errors
		if err := hw.checkTerminalErrors(pod); err != nil {
			return err
		}
		if err := checker.Check(ctx, pod); err == nil {
			return nil
		}
		hw.logPodPhaseAndConditions(logSink, pod)
	}

	// slow path: wait for pod updates and check those
	podErrs := hw.errorBroadcaster.Subscribe()
	defer podErrs.Stop()

	podUpdates := hw.podBroadcaster.Subscribe()
	defer podUpdates.Stop()

	for {
		select {
		case pod := <-podUpdates.Events():
			if err := checker.Check(ctx, pod); err == nil {
				return nil
			}
			hw.logPodPhaseAndConditions(logSink, pod)
		case err := <-podErrs.Events():
			return fmt.Errorf("pod %q failed: %w", hw.podName.Load(), err)
		case <-ctx.Done():
			return fmt.Errorf("pod %q not ready in time", hw.podName.Load())
		}
	}
}

// Errors returns all errors observed errors of the pod. It exposes all terminal pod errors, and additionally all
// errors resulting from the provided checkers.
func (hw *Watcher) Errors(ctx context.Context, checkers ...PodStatusChecker) <-chan error {
	// errs has a buffer size of 1, so that errors from the cached pod can be pushed out without blocking
	errs := make(chan error, 1)
	podErrs := hw.errorBroadcaster.Subscribe()
	podUpdates := hw.podBroadcaster.Subscribe()

	runChecks := func(ctx context.Context, pod *v1.Pod, ch chan error) {
		for _, checker := range checkers {
			if err := checker.Check(ctx, pod); err != nil {
				ch <- err
			}
		}
	}

	if pod, err := hw.cachedPod(); err == nil && pod != nil {
		if err := hw.checkTerminalErrors(pod); err != nil {
			errs <- err
		} else {
			runChecks(ctx, pod, errs)
		}
	}

	go func() {
		defer podErrs.Stop()
		defer podUpdates.Stop()
		defer close(errs)

		for {
			select {
			case err := <-podErrs.Events():
				errs <- err
			case pod := <-podUpdates.Events():
				runChecks(ctx, pod, errs)
			case <-ctx.Done():
				return
			}
		}
	}()

	return errs
}

func (hw *Watcher) logPodPhaseAndConditions(logSink io.Writer, pod *v1.Pod) {
	if logSink == nil {
		return
	}

	fmt.Fprintf(logSink, "Waiting for pod %s/%s to be running, status is %s\n", pod.GetNamespace(), pod.GetName(), pod.Status.Phase)

	for _, condition := range pod.Status.Conditions {
		if condition.Reason == "" {
			continue
		}

		fmt.Fprintf(logSink, "\t%s: %q\n", condition.Reason, condition.Message)
	}
}

// cachedPod pulls out the pod from the cache
func (hw *Watcher) cachedPod() (*v1.Pod, error) {
	podName, ok := hw.podName.Load().(string)
	if !ok {
		return nil, nil
	}
	return hw.informer.Lister().Pods(hw.podNamespace).Get(podName)
}

func (hw *Watcher) handlePod(pod *v1.Pod) {
	err := hw.checkTerminalErrors(pod)
	if err != nil {
		_ = hw.errorBroadcaster.Broadcast(err)
		return
	}

	_ = hw.podBroadcaster.Broadcast(pod)
}

func (hw *Watcher) checkTerminalErrors(pod *v1.Pod) error {
	fullPodName := fmt.Sprintf("%s/%s", pod.Namespace, pod.Name)

	dt := getPodCondition(pod, v1.DisruptionTarget)
	if dt != nil && dt.Status == v1.ConditionTrue {
		return fmt.Errorf("pod %q is disrupted: reason %q, message %q", fullPodName, dt.Reason, dt.Message)
	}

	if pod.DeletionTimestamp != nil {
		return fmt.Errorf("pod %q is being deleted", fullPodName)
	}

	if pod.Status.Phase == v1.PodSucceeded {
		return fmt.Errorf("pod %q already succeeded before it begins running", fullPodName)
	}

	if pod.Status.Phase == v1.PodFailed {
		return fmt.Errorf("pod %q has failed", fullPodName)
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

func getPodCondition(pod *v1.Pod, condition v1.PodConditionType) *v1.PodCondition {
	conditions := pod.Status.Conditions
	for i := range conditions {
		if conditions[i].Type == condition {
			return &conditions[i]
		}
	}
	return nil
}

func getContainerStatus(pod *v1.Pod, containerName string) *v1.ContainerStatus {
	for i := range pod.Status.ContainerStatuses {
		if pod.Status.ContainerStatuses[i].Name == containerName {
			return &pod.Status.ContainerStatuses[i]
		}
	}
	return nil
}

type PodStatusChecker interface {
	// Checks if a job pod is unhealthy
	Check(context.Context, *v1.Pod) error
}

type WithRunningOrSuccessfulContainers []string

func (rc WithRunningOrSuccessfulContainers) Check(_ context.Context, pod *v1.Pod) error {
	if pod.Status.Phase != v1.PodRunning {
		return fmt.Errorf("pod not running")
	}

	var containerCount int

	for _, c := range rc {
		cs := getContainerStatus(pod, c)
		if cs != nil {
			if r, t := cs.State.Running, cs.State.Terminated; r != nil || (t != nil && t.ExitCode == 0) {
				containerCount++
			}
		}
	}

	if len(rc) == containerCount {
		return nil
	}

	return fmt.Errorf("not all containers are running")
}

type WithReadyContainers []string

func (rc WithReadyContainers) Check(_ context.Context, pod *v1.Pod) error {
	if pod.Status.Phase != v1.PodRunning {
		return fmt.Errorf("pod not running")
	}

	containerCount := 0

	for _, c := range rc {
		cs := getContainerStatus(pod, c)
		if cs != nil && cs.Ready {
			containerCount++
		}
	}

	if len(rc) == containerCount {
		return nil
	}

	return fmt.Errorf("not all containers are ready")
}
