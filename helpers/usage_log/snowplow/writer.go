package snowplow

import (
	"sync"
	"time"

	"github.com/snowplow/snowplow-golang-tracker/v3/tracker"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/usage_log"
)

const (
	eventType     = "runner_compute_usage"
	unitOfMeasure = "second"
	igluSchemaURI = "iglu:com.gitlab/billable_usage/jsonschema/1-0-1"
)

// BillingEvent represents the billable usage event structure
// This conforms to com.gitlab/billable_usage/jsonschema/1-0-1
type BillingEvent struct {
	EventID          string                 `json:"event_id"`
	EventType        string                 `json:"event_type"`
	UnitOfMeasure    string                 `json:"unit_of_measure"`
	Quantity         *int64                 `json:"quantity,omitempty"`
	Realm            string                 `json:"realm"`
	Timestamp        string                 `json:"timestamp"`
	InstanceID       *string                `json:"instance_id,omitempty"`
	UniqueInstanceID *string                `json:"unique_instance_id,omitempty"`
	ProjectID        *int64                 `json:"project_id,omitempty"`
	NamespaceID      *int64                 `json:"namespace_id,omitempty"`
	RootNamespaceID  *int64                 `json:"root_namespace_id,omitempty"`
	Subject          *string                `json:"subject,omitempty"` // runner_id
	Metadata         map[string]interface{} `json:"metadata,omitempty"`
}

type Writer struct {
	options options

	tracker *tracker.Tracker
	emitter *tracker.Emitter

	mu      sync.Mutex
	closed  bool

	// trackMu protects concurrent calls to tracker methods
	// The snowplow library's emitter is not concurrency-safe
	trackMu sync.Mutex
}

func New(collectorURI string, o ...Option) *Writer {
	w := &Writer{
		options: setupOptions(collectorURI, o...),
	}

	// Initialize emitter once
	w.emitter = tracker.InitEmitter(
		tracker.RequireCollectorUri(w.options.CollectorURI),
		tracker.RequireStorage(w.options.Storage),
		tracker.OptionRequestType(w.options.RequestType),
		tracker.OptionProtocol(w.options.Protocol),
		tracker.OptionSendLimit(w.options.SendLimit),
	)

	// Initialize tracker once
	trackerOptions := []func(*tracker.Tracker){
		tracker.RequireEmitter(w.emitter),
		tracker.OptionBase64Encode(w.options.Base64Encode),
	}

	if w.options.AppID != "" {
		trackerOptions = append(trackerOptions, tracker.OptionAppId(w.options.AppID))
	}
	if w.options.Namespace != "" {
		trackerOptions = append(trackerOptions, tracker.OptionNamespace(w.options.Namespace))
	}

	w.tracker = tracker.InitTracker(trackerOptions...)

	return w
}

func (w *Writer) Store(record usage_log.Record) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return usage_log.ErrStorageIsClosed
	}
	w.mu.Unlock()

	// Construct the billing event from the record
	event := w.buildBillingEvent(record)

	// Create self-describing event
	sdj := tracker.InitSelfDescribingJson(igluSchemaURI, event)
	sde := tracker.SelfDescribingEvent{Event: sdj}

	// Protect tracker access with mutex since the snowplow library's
	// emitter.start() has race conditions with concurrent calls
	w.trackMu.Lock()
	w.tracker.TrackSelfDescribingEvent(sde)
	w.trackMu.Unlock()

	return nil
}

func (w *Writer) buildBillingEvent(record usage_log.Record) BillingEvent {
	quantity := int64(record.Job.DurationSeconds)

	event := BillingEvent{
		EventID:       record.UUID,
		EventType:     eventType,
		UnitOfMeasure: unitOfMeasure,
		Quantity:      &quantity,
		Realm:         "SM", // Self-Managed
		Timestamp:     formatTimestamp(record.Timestamp),
	}

	// Set optional fields with pointers
	if record.Job.Instance.ID != "" {
		event.InstanceID = &record.Job.Instance.ID
	}
	if record.Job.Instance.UniqueID != "" {
		event.UniqueInstanceID = &record.Job.Instance.UniqueID
	}
	if record.Job.Project.ID != 0 {
		event.ProjectID = &record.Job.Project.ID
	}
	if record.Job.Namespace.ID != 0 {
		event.NamespaceID = &record.Job.Namespace.ID
	}
	if record.Job.RootNamespace.ID != 0 {
		event.RootNamespaceID = &record.Job.RootNamespace.ID
	}
	if record.Runner.ID != "" {
		event.Subject = &record.Runner.ID
	}

	// Build metadata map with job details
	metadata := map[string]interface{}{
		"job_status":  record.Job.Status,
		"started_at":  formatTimestamp(record.Job.StartedAt),
		"finished_at": formatTimestamp(record.Job.FinishedAt),
	}

	jobID := extractJobID(record.Job.URL)
	if jobID != "" {
		metadata["job_id"] = jobID
	}

	// Add runner metadata from labels if available
	if len(record.Labels) > 0 {
		for key, value := range record.Labels {
			metadata[key] = value
		}
	}

	event.Metadata = metadata

	return event
}

// formatTimestamp formats a time.Time to ISO 8601 format with milliseconds
func formatTimestamp(t time.Time) string {
	return t.Format("2006-01-02T15:04:05.000Z07:00")
}

// extractJobID extracts the job ID from the job URL
// TODO: Improve this extraction logic based on actual URL format
func extractJobID(jobURL string) string {
	// Placeholder implementation - extract from URL or return empty
	if jobURL == "" {
		return ""
	}
	// For now, return the URL itself or implement proper parsing
	return jobURL
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil
	}

	w.closed = true

	if w.tracker.Emitter != nil {
		// Flush any pending events
		w.tracker.Emitter.Flush()

		// Wait for sends to complete (only if events were queued)
		if w.tracker.Emitter.SendChannel != nil {
			w.tracker.Emitter.Stop()
		}
	}

	return nil
}
