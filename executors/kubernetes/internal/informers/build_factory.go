package informers

import (
	"context"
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
// As soon as the context is cancelled, the factory shuts down.
func NewBuildInformerFactory(ctx context.Context, client kubernetes.Interface, namespace string, objLabels map[string]string) *BuildInformerFactory {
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

	f := &BuildInformerFactory{
		SharedInformerFactory: factory,
		ctx:                   ctx,
		namespace:             namespace,
	}

	go func() {
		<-ctx.Done()
		f.Shutdown()
	}()

	return f
}

type BuildInformerFactory struct {
	informers.SharedInformerFactory
	ctx       context.Context
	namespace string
}

// EnsureSynced waits for all informer caches to be synced.
// It calls Start on the factory, so that new informers / event handlers get started and synced, and waits for all
// caches to be successfully synced. It returns an error if any of the syncs failed.
func (f *BuildInformerFactory) EnsureSynced() error {
	f.Start(f.ctx.Done())

	var err error
	for informer, ok := range f.WaitForCacheSync(f.ctx.Done()) {
		if !ok {
			err = errors.Join(err, fmt.Errorf("%s not synced", informer))
		}
	}

	return err
}

func (f *BuildInformerFactory) Namespace() string {
	return f.namespace
}
