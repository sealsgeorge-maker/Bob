package snowplow

import (
	"fmt"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/usage_log"
	labkitsnowplow "gitlab.com/gitlab-org/labkit/v2/events/snowplow"
	"gitlab.com/gitlab-org/labkit/v2/events/snowplow/oidc"
)

const (
	eventType     = "runner_compute_usage"
	unitOfMeasure = "seconds"
)

type Writer struct {
	options options

	tracker *labkitsnowplow.Tracker

	mu     sync.Mutex
	closed bool
}

func New(collectorURI string, o ...Option) (*Writer, error) {
	opts := setupOptions(collectorURI, o...)

	emitterOpts := make([]labkitsnowplow.EmitterOption, 0, len(opts.EmitterOptions)+2)
	emitterOpts = append(emitterOpts, opts.EmitterOptions...)

	if opts.Callback != nil {
		emitterOpts = append(emitterOpts, labkitsnowplow.WithCallback(opts.Callback))
	}

	if opts.EnableOIDC {
		oidcOpts := opts.OIDCOptions
		if len(oidcOpts) == 0 {
			// Default: skip if not running on a supported cloud provider
			oidcOpts = []oidc.Option{oidc.WithSkipIfUnsupportedCloud(true)}
		}
		ts := oidc.NewSource(oidcOpts...)
		emitterOpts = append(emitterOpts, labkitsnowplow.WithTokenSource(ts))
	}

	emitter, err := labkitsnowplow.NewEmitter(collectorURI, emitterOpts...)
	if err != nil {
		return nil, fmt.Errorf("creating snowplow emitter: %w", err)
	}

	appID := opts.AppID
	if appID == "" {
		appID = "gitlab-runner"
	}

	tracker, err := labkitsnowplow.NewTracker(appID, emitter)
	if err != nil {
		return nil, fmt.Errorf("creating snowplow tracker: %w", err)
	}

	return &Writer{
		options: opts,
		tracker: tracker,
	}, nil
}

func (w *Writer) Store(record usage_log.Record) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return usage_log.ErrStorageIsClosed
	}
	w.mu.Unlock()

	requiredInput, optionalInput := w.buildBillingInputs(record)

	if err := w.tracker.TrackBillingEventWithOptionalInput(requiredInput, optionalInput); err != nil {
		return fmt.Errorf("tracking billing event: %w", err)
	}

	return nil
}

func (w *Writer) buildBillingInputs(record usage_log.Record) (labkitsnowplow.BillingEventRequiredInput, labkitsnowplow.BillingEventOptionalInput) {
	category := w.options.Category
	if category == "" {
		category = eventType
	}

	realm := w.options.Realm
	if realm == "" {
		realm = "Dedicated"
	}

	required := labkitsnowplow.BillingEventRequiredInput{
		Category:      category,
		EventType:     eventType,
		Realm:         realm,
		UnitOfMeasure: unitOfMeasure,
		Quantity:      record.Job.DurationSeconds,
	}

	// Build metadata map with job details and labels
	metadata := map[string]any{
		"job_status":       record.Job.Status,
		"failure_reason":   record.Job.FailureReason,
		"started_at":       formatTimestamp(record.Job.StartedAt),
		"finished_at":      formatTimestamp(record.Job.FinishedAt),
		"runner_name":      record.Runner.Name,
		"runner_system_id": record.Runner.SystemID,
		"runner_executor":  record.Runner.Executor,
		"job_url":          record.Job.URL,
	}

	if record.Job.Project.Name != "" {
		metadata["project_name"] = record.Job.Project.Name
	}
	if record.Job.Project.FullPath != "" {
		metadata["project_full_path"] = record.Job.Project.FullPath
	}

	// Add labels to metadata
	for key, value := range record.Labels {
		metadata[key] = value
	}

	optional := labkitsnowplow.BillingEventOptionalInput{
		Subject:        record.Runner.ID,
		DeploymentType: w.options.DeploymentType,
		Metadata:       metadata,
	}

	if record.Job.Instance.ID != "" {
		optional.InstanceID = record.Job.Instance.ID
	}
	if record.Job.Instance.UniqueID != "" {
		optional.UniqueInstanceID = record.Job.Instance.UniqueID
	}
	if record.Job.Project.ID != 0 {
		optional.ProjectID = record.Job.Project.ID
	}
	if record.Job.Namespace.ID != 0 {
		optional.NamespaceID = record.Job.Namespace.ID
	}
	if record.Job.RootNamespace.ID != 0 {
		optional.RootNamespaceID = record.Job.RootNamespace.ID
	}
	if record.Job.Organization.ID != 0 {
		optional.OrganizationID = record.Job.Organization.ID
	}

	return required, optional
}

// formatTimestamp formats a time.Time to ISO 8601 format with milliseconds
func formatTimestamp(t time.Time) string {
	return t.Format("2006-01-02T15:04:05.000Z07:00")
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil
	}

	w.closed = true

	logrus.Debug("Stopping snowplow tracker")
	w.tracker.Stop()

	return nil
}
