package otel

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics holds OTel metric instruments for the runner.
type Metrics struct {
	jobDuration   metric.Float64Histogram
	jobQueueTime  metric.Float64Histogram
	jobsRunning   metric.Int64UpDownCounter
	apiRequestDur metric.Float64Histogram
}

// NewMetrics creates OTel metric instruments.
func NewMetrics() *Metrics {
	meter := otel.Meter("gitlab-runner")

	jobDuration, _ := meter.Float64Histogram("gitlab_runner.job.duration",
		metric.WithDescription("Job execution duration in seconds"),
		metric.WithUnit("s"),
	)

	jobQueueTime, _ := meter.Float64Histogram("gitlab_runner.job.queue_time",
		metric.WithDescription("Time job spent in queue in seconds"),
		metric.WithUnit("s"),
	)

	jobsRunning, _ := meter.Int64UpDownCounter("gitlab_runner.jobs.running",
		metric.WithDescription("Number of currently running jobs"),
	)

	apiRequestDur, _ := meter.Float64Histogram("gitlab_runner.api.request_duration",
		metric.WithDescription("GitLab API request duration in seconds"),
		metric.WithUnit("s"),
	)

	return &Metrics{
		jobDuration:   jobDuration,
		jobQueueTime:  jobQueueTime,
		jobsRunning:   jobsRunning,
		apiRequestDur: apiRequestDur,
	}
}

// RecordJobStart records a job starting.
func (m *Metrics) RecordJobStart(ctx context.Context, runner, executor string) {
	if m == nil {
		return
	}
	m.jobsRunning.Add(ctx, 1,
		metric.WithAttributes(
			attribute.String("runner", runner),
			attribute.String("executor", executor),
		),
	)
}

// RecordJobEnd records a job ending with its duration.
func (m *Metrics) RecordJobEnd(ctx context.Context, runner, executor, status string, duration time.Duration) {
	if m == nil {
		return
	}
	attrs := metric.WithAttributes(
		attribute.String("runner", runner),
		attribute.String("executor", executor),
		attribute.String("status", status),
	)
	m.jobsRunning.Add(ctx, -1,
		metric.WithAttributes(
			attribute.String("runner", runner),
			attribute.String("executor", executor),
		),
	)
	m.jobDuration.Record(ctx, duration.Seconds(), attrs)
}

// RecordJobQueueTime records how long a job waited in queue.
func (m *Metrics) RecordJobQueueTime(ctx context.Context, runner string, queueTime float64) {
	if m == nil {
		return
	}
	m.jobQueueTime.Record(ctx, queueTime,
		metric.WithAttributes(attribute.String("runner", runner)),
	)
}

// RecordAPIRequest records an API request duration.
func (m *Metrics) RecordAPIRequest(ctx context.Context, endpoint, method string, duration time.Duration) {
	if m == nil {
		return
	}
	m.apiRequestDur.Record(ctx, duration.Seconds(),
		metric.WithAttributes(
			attribute.String("endpoint", endpoint),
			attribute.String("method", method),
		),
	)
}
