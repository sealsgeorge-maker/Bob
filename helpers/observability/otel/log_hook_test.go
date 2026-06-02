//go:build !integration

package otel

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestLogHook_Levels_Default(t *testing.T) {
	h := NewLogHook()
	levels := h.Levels()
	assert.Contains(t, levels, logrus.ErrorLevel)
	assert.Contains(t, levels, logrus.WarnLevel)
	assert.Contains(t, levels, logrus.InfoLevel)
	assert.NotContains(t, levels, logrus.DebugLevel)
}

func TestLogHook_Levels_Custom(t *testing.T) {
	h := NewLogHook(logrus.DebugLevel, logrus.ErrorLevel)
	levels := h.Levels()
	assert.Equal(t, []logrus.Level{logrus.DebugLevel, logrus.ErrorLevel}, levels)
}

func TestLogHook_Fire_NoSpanInContext(t *testing.T) {
	h := NewLogHook()
	entry := &logrus.Entry{
		Logger:  logrus.StandardLogger(),
		Message: "test message",
		Level:   logrus.InfoLevel,
		Data:    logrus.Fields{"key": "value"},
	}
	// No context set — should not panic, should return nil
	err := h.Fire(entry)
	assert.NoError(t, err)
}

func TestLogHook_Fire_NonRecordingSpan(t *testing.T) {
	h := NewLogHook()
	// Use a non-recording span context (remote, not sampled)
	ctx := oteltrace.ContextWithSpanContext(t.Context(), oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID: oteltrace.TraceID{1},
		SpanID:  oteltrace.SpanID{1},
		Remote:  true,
	}))
	entry := &logrus.Entry{
		Logger:  logrus.StandardLogger(),
		Message: "test",
		Level:   logrus.WarnLevel,
		Data:    logrus.Fields{},
		Context: ctx,
	}
	err := h.Fire(entry)
	assert.NoError(t, err)
}

func TestLogHook_Fire_RecordingSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, span := tp.Tracer("test").Start(t.Context(), "test-span")

	h := NewLogHook()
	entry := &logrus.Entry{
		Logger:  logrus.StandardLogger(),
		Message: "something happened",
		Level:   logrus.ErrorLevel,
		Data:    logrus.Fields{"job": 123, "runner": "my-runner"},
		Context: ctx,
	}
	err := h.Fire(entry)
	assert.NoError(t, err)

	span.End()

	spans := recorder.Ended()
	require.Len(t, spans, 1)

	events := spans[0].Events()
	require.Len(t, events, 1)
	assert.Equal(t, "log", events[0].Name)

	// Check attributes
	attrMap := make(map[string]string)
	for _, attr := range events[0].Attributes {
		attrMap[string(attr.Key)] = attr.Value.AsString()
	}
	assert.Equal(t, "error", attrMap["log.level"])
	assert.Equal(t, "something happened", attrMap["log.message"])
	assert.Equal(t, "123", attrMap["log.field.job"])
	assert.Equal(t, "my-runner", attrMap["log.field.runner"])
}

func TestLogHook_Fire_MultipleEvents(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, span := tp.Tracer("test").Start(t.Context(), "multi-event-span")

	h := NewLogHook()

	for _, msg := range []string{"first", "second", "third"} {
		entry := &logrus.Entry{
			Logger:  logrus.StandardLogger(),
			Message: msg,
			Level:   logrus.InfoLevel,
			Data:    logrus.Fields{},
			Context: ctx,
		}
		require.NoError(t, h.Fire(entry))
	}

	span.End()

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	assert.Len(t, spans[0].Events(), 3)
}
