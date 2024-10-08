package informers

import (
	"errors"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
)

// NewBuildInformerFactory creates a [buildInformerFactory] set up to track resources in the build namespace and labeled
// with build specific labels.
func NewBuildInformerFactory(client kubernetes.Interface, namespace string, objLabels map[string]string) *BuildInformerFactory {
	// TODO: make configurable?
	resyncPeriod := time.Minute * 5

	labelFilter := labels.SelectorFromSet(objLabels).String()

	factory := informers.NewSharedInformerFactoryWithOptions(
		client,
		resyncPeriod,
		// only in the build namespace
		informers.WithNamespace(namespace),
		// only with specific labels
		informers.WithTweakListOptions(func(listOpts *metav1.ListOptions) {
			listOpts.LabelSelector = labelFilter
		}),
	)

	return &BuildInformerFactory{
		stopCh:                make(chan struct{}),
		SharedInformerFactory: factory,
	}
}

type BuildInformerFactory struct {
	informers.SharedInformerFactory
	stopCh chan struct{}
}

// EnsureSynced waits for all informer caches to be synced.
// It calls Start on the factory, so that new informers / event handlers get started and synced, and waits for all
// caches to be successfully synced. It returns an error if any of the syncs failed.
func (f *BuildInformerFactory) EnsureSynced() error {
	f.Start(f.stopCh)

	var err error
	for informer, ok := range f.WaitForCacheSync(f.stopCh) {
		if !ok {
			err = errors.Join(err, fmt.Errorf("%s not synced", informer))
		}
	}

	return err
}

func (f *BuildInformerFactory) Stop() {
	if f == nil {
		return
	}
	close(f.stopCh)
	f.Shutdown()
}
