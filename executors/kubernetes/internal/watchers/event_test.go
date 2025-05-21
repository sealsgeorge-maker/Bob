package watchers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

type mockEventConsumer struct {
	mock.Mock
}

func (m *mockEventConsumer) ConsumeEvent(event *v1.Event) {
	m.Called(event)
}

type mockLogger struct {
	mock.Mock
}

func (m *mockLogger) Debugln(args ...any) {
	m.Called(args)
}

func TestEventWatcher_UpdatePodName(t *testing.T) {
	// Setup
	logger := new(mockLogger)
	logger.On("Debugln", mock.Anything).Maybe()

	watcher := NewEventWatcher(
		context.Background(),
		logger,
		fake.NewSimpleClientset(),
		"default",
		time.Second,
	)

	// Test
	watcher.UpdatePodName("test-pod")

	// Verify
	assert.Equal(t, "test-pod", watcher.currentPodName())
}

func TestEventWatcher_FilterFunc(t *testing.T) {
	// Setup
	logger := new(mockLogger)
	logger.On("Debugln", mock.Anything).Maybe()

	watcher := NewEventWatcher(
		context.Background(),
		logger,
		fake.NewSimpleClientset(),
		"default",
		time.Second,
	)

	event := &v1.Event{
		Type:    "Warning",
		Reason:  "TestReason",
		Message: "Test message",
	}

	called := false
	filterFunc := func(e *v1.Event) bool {
		called = true
		assert.Equal(t, event, e)
		return false
	}

	// Test
	watcher.SetFilterFunc(filterFunc)
	watcher.onEvent(event)

	// Verify
	assert.True(t, called)
}

func TestEventWatcher_ConsumerManagement(t *testing.T) {
	// Setup
	logger := new(mockLogger)
	logger.On("Debugln", mock.Anything).Maybe()

	watcher := NewEventWatcher(
		context.Background(),
		logger,
		fake.NewSimpleClientset(),
		"default",
		time.Second,
	)

	consumer1 := new(mockEventConsumer)
	consumer2 := new(mockEventConsumer)

	// Test add consumers
	watcher.AddEventConsumer(consumer1)
	watcher.AddEventConsumer(consumer2)

	// Verify consumers were added
	assert.Len(t, watcher.eventConsumers, 2)
	assert.Contains(t, watcher.eventConsumers, consumer1)
	assert.Contains(t, watcher.eventConsumers, consumer2)

	// Test remove consumer
	watcher.RemoveEventConsumer(consumer1)

	// Verify consumer was removed
	assert.Len(t, watcher.eventConsumers, 1)
	assert.NotContains(t, watcher.eventConsumers, consumer1)
	assert.Contains(t, watcher.eventConsumers, consumer2)
}

func TestEventWatcher_OnEvent(t *testing.T) {
	// Setup
	logger := new(mockLogger)
	logger.On("Debugln", mock.Anything).Maybe()

	watcher := NewEventWatcher(
		context.Background(),
		logger,
		fake.NewSimpleClientset(),
		"default",
		time.Second,
	)

	event := &v1.Event{
		ObjectMeta: metav1.ObjectMeta{
			UID: "test-uid",
		},
		Type:    "Warning",
		Reason:  "TestReason",
		Message: "Test message",
	}

	consumer := new(mockEventConsumer)
	consumer.On("ConsumeEvent", event).Once()
	watcher.AddEventConsumer(consumer)

	// Test processing an event
	watcher.onEvent(event)

	// Verify consumer was called and event was stored
	consumer.AssertExpectations(t)
	
	warningEvents := watcher.GetWarningEvents()
	assert.Len(t, warningEvents, 1)
	assert.Equal(t, event, warningEvents[0])
	
	allEvents := watcher.GetAllEvents()
	assert.Len(t, allEvents, 1)
	assert.Equal(t, event, allEvents[0])
}

func TestEventWatcher_ResourceHandler(t *testing.T) {
	// Setup
	logger := new(mockLogger)
	logger.On("Debugln", mock.Anything).Maybe()

	watcher := NewEventWatcher(
		context.Background(),
		logger,
		fake.NewSimpleClientset(),
		"default",
		time.Second,
	)

	watcher.UpdatePodName("test-pod")

	handler := watcher.resourceHandler()

	// Create test events
	matchingEvent := &v1.Event{
		ObjectMeta: metav1.ObjectMeta{
			UID: "matching-uid",
		},
		InvolvedObject: v1.ObjectReference{
			Name: "test-pod",
		},
		Type:    "Warning",
		Reason:  "TestReason",
		Message: "Test message",
	}

	nonMatchingEvent := &v1.Event{
		ObjectMeta: metav1.ObjectMeta{
			UID: "non-matching-uid",
		},
		InvolvedObject: v1.ObjectReference{
			Name: "other-pod",
		},
		Type:    "Warning",
		Reason:  "TestReason",
		Message: "Test message",
	}

	// Test filtering
	assert.True(t, handler.(cache.FilteringResourceEventHandler).FilterFunc(matchingEvent))
	assert.False(t, handler.(cache.FilteringResourceEventHandler).FilterFunc(nonMatchingEvent))
	assert.False(t, handler.(cache.FilteringResourceEventHandler).FilterFunc("not-an-event"))

	// Setup for handler test
	consumer := new(mockEventConsumer)
	consumer.On("ConsumeEvent", matchingEvent).Once()
	watcher.AddEventConsumer(consumer)

	// Test handlers
	handler.(cache.FilteringResourceEventHandler).Handler.(cache.ResourceEventHandlerFuncs).AddFunc(matchingEvent)
	handler.(cache.FilteringResourceEventHandler).Handler.(cache.ResourceEventHandlerFuncs).UpdateFunc(nil, matchingEvent)

	// Verify
	consumer.AssertExpectations(t)
	assert.Len(t, watcher.GetWarningEvents(), 2)
	assert.Len(t, watcher.GetAllEvents(), 2)
}

func TestNoopEventWatcher(t *testing.T) {
	watcher := NoopEventWatcher{}
	
	assert.NoError(t, watcher.Start())
	assert.Nil(t, watcher.GetWarningEvents())
	assert.Nil(t, watcher.GetAllEvents())
	
	// These should be no-ops and not panic
	watcher.Stop()
	watcher.UpdatePodName("test")
	watcher.SetFilterFunc(func(*v1.Event) bool { return true })
	watcher.AddEventConsumer(nil)
	watcher.RemoveEventConsumer(nil)
}

// This test simulates the interaction with the Kubernetes API
func TestEventWatcher_WithFakeClient(t *testing.T) {
	// Create a fake client set
	clientset := fake.NewSimpleClientset()
	
	// Setup event watcher
	logger := new(mockLogger)
	logger.On("Debugln", mock.Anything).Maybe()
	
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	
	watcher := NewEventWatcher(ctx, logger, clientset, "default", time.Second)
	watcher.UpdatePodName("test-pod")
	
	// Add reactor to simulate event responses
	clientset.PrependReactor("list", "events", func(action ktesting.Action) (bool, runtime.Object, error) {
		eventList := &v1.EventList{
			Items: []v1.Event{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name: "event1",
						UID:  "event1-uid",
					},
					InvolvedObject: v1.ObjectReference{
						Name: "test-pod",
						Kind: "Pod",
					},
					Type:    "Warning",
					Reason:  "FailedMount",
					Message: "Failed to mount volume",
				},
			},
		}
		return true, eventList, nil
	})
	
	// Create a consumer to track events
	consumer := new(mockEventConsumer)
	consumer.On("ConsumeEvent", mock.MatchedBy(func(e *v1.Event) bool {
		return e.InvolvedObject.Name == "test-pod"
	})).Maybe()
	
	watcher.AddEventConsumer(consumer)
	
	// Start watcher (this won't actually use the API with the fake clientset)
	// But we can test the handler logic directly
	
	// Manually trigger the event handler with a test event
	event := &v1.Event{
		ObjectMeta: metav1.ObjectMeta{
			Name: "manual-event",
			UID:  "manual-event-uid",
		},
		InvolvedObject: v1.ObjectReference{
			Name: "test-pod",
			Kind: "Pod",
		},
		Type:    "Warning",
		Reason:  "FailedScheduling",
		Message: "Failed to schedule pod",
	}
	
	// Process event manually
	watcher.onEvent(event)
	
	// Verify event was processed and stored
	assert.Len(t, watcher.GetWarningEvents(), 1)
	assert.Equal(t, "FailedScheduling", watcher.GetWarningEvents()[0].Reason)
	
	// Cleanup
	watcher.Stop()
	consumer.AssertExpectations(t)
}