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

// BuildInformerFactoryConfig is configuration for the setup of the BuildInformerFactory
type BuildInformerFactoryConfig struct {
	// Namespace is the namespace the factory is set up for, thus informers will only see objects in that namespace
	Namespace string
	// Labels is a set of labels the factory is set up for, thus informers will only see objects with those labels
	Labels map[string]string
	// ResyncPeriod is the resync (not relist!) period that is set for this factory, thus being also the default for all
	// informers
	ResyncPeriod time.Duration
}

// NewBuildInformerFactory creates a [buildInformerFactory] set up to track resources in the build namespace and labeled
// with build specific labels.
// As soon as the context is cancelled, the factory shuts down.
func NewBuildInformerFactory(ctx context.Context, client kubernetes.Interface, config BuildInformerFactoryConfig) *BuildInformerFactory {
	labelFilter := labels.SelectorFromSet(config.Labels).String()

	factory := informers.NewSharedInformerFactoryWithOptions(
		client,
		config.ResyncPeriod,
		// only in the build namespace
		informers.WithNamespace(config.Namespace),
		// only with specific labels
		informers.WithTweakListOptions(func(listOpts *metav1.ListOptions) {
			listOpts.LabelSelector = labelFilter
		}),
	)

	f := &BuildInformerFactory{
		SharedInformerFactory: factory,
		ctx:                   ctx,
		namespace:             config.Namespace,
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
