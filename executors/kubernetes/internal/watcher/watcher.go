package watcher

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"time"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/pull"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/informers/core"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

//go:generate mockery --name=Watcher --inpackage
type Watcher interface {
	ErrorsCh() <-chan error
}

type PodWatcher struct {
	pod   *v1.Pod
	errCh chan error
}

// Used only for mocking
//
//go:generate mockery --name=informerFactory --inpackage
type informerFactory interface {
	Core() core.Interface
	Start(stopCh <-chan struct{})
	WaitForCacheSync(stopCh <-chan struct{}) map[reflect.Type]bool
}

var newSharedInformerFactoryWithOptions = func(client kubernetes.Interface, defaultResync time.Duration, options ...informers.SharedInformerOption) informerFactory {
	return informers.NewSharedInformerFactoryWithOptions(client, defaultResync, options...)
}

func NewPodWatcher(ctx context.Context, client kubernetes.Interface, pod *v1.Pod) (*PodWatcher, error) {
	watcher := &PodWatcher{
		pod:   pod,
		errCh: make(chan error),
	}

	factory := newSharedInformerFactoryWithOptions(client,
		time.Minute*5,
		informers.WithNamespace(pod.Namespace),
		informers.WithTweakListOptions(func(listOpts *metav1.ListOptions) {
			listOpts.LabelSelector = labels.SelectorFromSet(pod.Labels).String()
		}),
	)

	// we don't keep track of the handler registration, as we don't deregister this handler ever
	_, err := factory.Core().V1().Pods().Informer().AddEventHandler(cache.FilteringResourceEventHandler{
		Handler: newInformerResourceHandlerFuncs(watcher),
		FilterFunc: func(obj any) bool {
			pod, _ := obj.(*v1.Pod)
			return pod.Name == watcher.pod.Name
		},
	})
	if err != nil {
		return nil, err
	}

	factory.Start(ctx.Done())

	// TODO?
	_ = factory.WaitForCacheSync(ctx.Done())

	return watcher, nil
}

func newInformerResourceHandlerFuncs(w *PodWatcher) cache.ResourceEventHandlerFuncs {
	return cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			w.handlePodChange(obj.(*v1.Pod))
		},
		UpdateFunc: func(_, newObj any) {
			w.handlePodChange(newObj.(*v1.Pod))
		},
		DeleteFunc: func(obj any) {
			pod := obj.(*v1.Pod)
			w.errCh <- fmt.Errorf("pod %q is deleted", pod.Namespace+"/"+pod.Name)
		},
	}
}

func (w *PodWatcher) ErrorsCh() <-chan error {
	return w.errCh
}

func (w *PodWatcher) handlePodChange(pod *v1.Pod) {
	err := checkTerminalErrors(pod)
	if err != nil {
		w.errCh <- err
	}
}

func checkTerminalErrors(pod *v1.Pod) error {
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
	if err := checkTerminalContainerErrors(allContainerStatuses); err != nil {
		return err
	}

	return nil
}

func checkTerminalContainerErrors(containerStatuses []v1.ContainerStatus) error {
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
