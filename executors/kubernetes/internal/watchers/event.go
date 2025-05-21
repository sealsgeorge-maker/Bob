package watchers

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

type EventConsumer interface {
	// ConsumeEvent handles an event sent by the EventWatcher
	ConsumeEvent(event *v1.Event)
}

// EventWatcher uses informer to watch for events related to a specific pod
type EventWatcher struct {
	factory          *selfManagedInformerFactory
	logger           logger
	filterFunc       func(*v1.Event) bool
	eventConsumers   []EventConsumer
	consumersMutex   sync.RWMutex
	podName          atomic.Value
	warningEventsMap sync.Map
	allEventsMap     sync.Map
}

// NewEventWatcher creates a new EventWatcher with the provided configuration
func NewEventWatcher(
	ctx context.Context,
	logger logger,
	kubeClient kubernetes.Interface,
	namespace string,
	maxSyncDuration time.Duration,
) *EventWatcher {
	return &EventWatcher{
		factory: newEventInformerFactory(ctx, kubeClient, namespace, maxSyncDuration),
		logger:  logger,
	}
}

// newEventInformerFactory creates an informer factory for events in a specific namespace
func newEventInformerFactory(
	ctx context.Context,
	kubeClient kubernetes.Interface,
	namespaceScope string,
	maxSyncDuration time.Duration,
) *selfManagedInformerFactory {
	ctx, cancel := context.WithCancel(ctx)

	// Create an informer factory without label selectors for events
	// Field selectors will be applied when creating the actual informer
	f := &selfManagedInformerFactory{
		ctx:             ctx,
		cancel:          cancel,
		maxSyncDuration: maxSyncDuration,
		SharedInformerFactory: cache.NewSharedInformerFactory(
			&eventInformerClient{
				kubeClient: kubeClient,
				namespace:  namespaceScope,
			},
			defaultFactoryResync,
		),
	}

	return f
}

// eventInformerClient is a wrapper around kubernetes.Interface that implements cache.SharedInformerFactory
type eventInformerClient struct {
	kubeClient kubernetes.Interface
	namespace  string
	podName    string
}

func (c *eventInformerClient) List(options interface{}) (runtime.Object, error) {
	listOptions := options.(v1.ListOptions)
	//nolint:gocritic
	// kubeAPI: events, list, FF_GATHER_EVENTS_VIA_INFORMER=true
	return c.kubeClient.CoreV1().Events(c.namespace).List(context.Background(), listOptions)
}

func (c *eventInformerClient) Watch(options interface{}) (watch.Interface, error) {
	listOptions := options.(v1.ListOptions)
	//nolint:gocritic
	// kubeAPI: events, watch, FF_GATHER_EVENTS_VIA_INFORMER=true
	return c.kubeClient.CoreV1().Events(c.namespace).Watch(context.Background(), listOptions)
}

// Start initializes and starts the event watcher
func (e *EventWatcher) Start() error {
	// Create informer for events
	informer, err := e.factory.ForResource(v1.SchemeGroupVersion.WithResource("events"))
	if err != nil {
		return fmt.Errorf("creating informer for events: %w", err)
	}

	// Add event handler
	_, err = informer.Informer().AddEventHandler(e.resourceHandler())
	if err != nil {
		return fmt.Errorf("registering event handler: %w", err)
	}

	// Start informer factory
	e.factory.Start()

	// Wait for cache sync
	for informer, isSynced := range e.factory.WaitForCacheSync() {
		if !isSynced {
			return fmt.Errorf("event informer not synced: %s", informer)
		}
	}

	return nil
}

// UpdatePodName sets the pod name to filter events for
func (e *EventWatcher) UpdatePodName(podName string) {
	e.podName.Store(podName)
}

// Stop shuts down the event watcher
func (e *EventWatcher) Stop() {
	e.factory.Shutdown()
}

// SetFilterFunc sets a custom filter function for events
func (e *EventWatcher) SetFilterFunc(filterFunc func(*v1.Event) bool) {
	e.filterFunc = filterFunc
}

// AddEventConsumer registers a consumer to receive events
func (e *EventWatcher) AddEventConsumer(consumer EventConsumer) {
	e.consumersMutex.Lock()
	defer e.consumersMutex.Unlock()
	
	e.eventConsumers = append(e.eventConsumers, consumer)
}

// RemoveEventConsumer unregisters a consumer
func (e *EventWatcher) RemoveEventConsumer(consumer EventConsumer) {
	e.consumersMutex.Lock()
	defer e.consumersMutex.Unlock()
	
	for i, c := range e.eventConsumers {
		if c == consumer {
			e.eventConsumers = append(e.eventConsumers[:i], e.eventConsumers[i+1:]...)
			return
		}
	}
}

// onEvent processes incoming events
func (e *EventWatcher) onEvent(event *v1.Event) {
	// Apply custom filter if set
	if e.filterFunc != nil && !e.filterFunc(event) {
		return
	}

	// Store event in appropriate map based on type
	if event.Type == "Warning" {
		e.warningEventsMap.Store(event.UID, event)
	}
	e.allEventsMap.Store(event.UID, event)

	// Forward to all registered consumers
	e.consumersMutex.RLock()
	defer e.consumersMutex.RUnlock()
	
	for _, consumer := range e.eventConsumers {
		consumer.ConsumeEvent(event)
	}
}

// resourceHandler returns the resource handler for the event informer
func (e *EventWatcher) resourceHandler() cache.ResourceEventHandler {
	return cache.FilteringResourceEventHandler{
		FilterFunc: func(obj interface{}) bool {
			event, ok := obj.(*v1.Event)
			if !ok {
				return false
			}

			// Skip if not related to the current pod
			podName := e.currentPodName()
			if podName == "" || event.InvolvedObject.Name != podName {
				return false
			}

			return true
		},
		Handler: cache.ResourceEventHandlerFuncs{
			AddFunc: func(obj interface{}) {
				if event, ok := obj.(*v1.Event); ok {
					e.onEvent(event)
				}
			},
			UpdateFunc: func(_, newObj interface{}) {
				if event, ok := newObj.(*v1.Event); ok {
					e.onEvent(event)
				}
			},
			// We don't need DeleteFunc as deleting events isn't relevant for our use case
		},
	}
}

// currentPodName returns the current pod name or empty string
func (e *EventWatcher) currentPodName() string {
	if podName, ok := e.podName.Load().(string); ok {
		return podName
	}
	return ""
}

// GetWarningEvents returns all warning events that have been collected
func (e *EventWatcher) GetWarningEvents() []*v1.Event {
	var events []*v1.Event
	
	e.warningEventsMap.Range(func(_, value interface{}) bool {
		if event, ok := value.(*v1.Event); ok {
			events = append(events, event)
		}
		return true
	})
	
	return events
}

// GetAllEvents returns all events that have been collected
func (e *EventWatcher) GetAllEvents() []*v1.Event {
	var events []*v1.Event
	
	e.allEventsMap.Range(func(_, value interface{}) bool {
		if event, ok := value.(*v1.Event); ok {
			events = append(events, event)
		}
		return true
	})
	
	return events
}

// NoopEventWatcher is a no-op implementation of EventWatcher
type NoopEventWatcher struct{}

func (NoopEventWatcher) Start() error                      { return nil }
func (NoopEventWatcher) Stop()                             {}
func (NoopEventWatcher) UpdatePodName(string)              {}
func (NoopEventWatcher) SetFilterFunc(func(*v1.Event) bool) {}
func (NoopEventWatcher) AddEventConsumer(EventConsumer)    {}
func (NoopEventWatcher) RemoveEventConsumer(EventConsumer) {}
func (NoopEventWatcher) GetWarningEvents() []*v1.Event     { return nil }
func (NoopEventWatcher) GetAllEvents() []*v1.Event         { return nil }