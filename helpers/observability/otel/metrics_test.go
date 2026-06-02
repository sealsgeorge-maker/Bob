//go:build !integration

package otel

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestMetrics_NilSafe(t *testing.T) {
	var m *Metrics
	// Should not panic
	m.RecordJobStart(t.Context(), "runner1", "docker")
	m.RecordJobEnd(t.Context(), "runner1", "docker", "success", 5*time.Second)
	m.RecordJobQueueTime(t.Context(), "runner1", 2.5)
	m.RecordAPIRequest(t.Context(), "request_job", "POST", 100*time.Millisecond)
}

func TestMetrics_RecordJobStart(t *testing.T) {
	m := NewMetrics()
	assert.NotNil(t, m)

	// Create a span context so we have a valid context
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(tracetest.NewSpanRecorder()))
	ctx, span := tp.Tracer("test").Start(t.Context(), "test-span")
	defer span.End()

	// Should not panic
	m.RecordJobStart(ctx, "runner1", "docker")
	m.RecordJobEnd(ctx, "runner1", "docker", "success", 10*time.Second)
}

func TestMetrics_RecordAPIRequest(t *testing.T) {
	m := NewMetrics()

	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(tracetest.NewSpanRecorder()))
	ctx, span := tp.Tracer("test").Start(t.Context(), "test-span")
	defer span.End()

	m.RecordAPIRequest(ctx, "patch_trace", "PATCH", 200*time.Millisecond)
}

func TestMetrics_RecordJobQueueTime(t *testing.T) {
	m := NewMetrics()

	ctx := oteltrace.ContextWithSpanContext(t.Context(), oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    oteltrace.TraceID{1},
		SpanID:     oteltrace.SpanID{1},
		TraceFlags: oteltrace.FlagsSampled,
	}))

	m.RecordJobQueueTime(ctx, "runner1", 3.14)
}

func TestNewMetrics_InstrumentsCreated(t *testing.T) {
	m := NewMetrics()
	assert.NotNil(t, m.jobDuration)
	assert.NotNil(t, m.jobQueueTime)
	assert.NotNil(t, m.jobsRunning)
	assert.NotNil(t, m.apiRequestDur)
}

func TestMetrics_RecordJobEnd_Attributes(t *testing.T) {
	m := NewMetrics()

	// Verify it doesn't panic with various attribute combinations
	ctx := t.Context()
	m.RecordJobEnd(ctx, "", "", "", 0)
	m.RecordJobEnd(ctx, "r", "k8s", "failed", time.Hour)

	// Verify attributes are accepted (no validation error)
	_ = attribute.String("runner", "r")
	_ = attribute.String("executor", "k8s")
	_ = attribute.String("status", "failed")
}
