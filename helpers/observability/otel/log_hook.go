package otel

import (
	"context"
	"fmt"

	"github.com/sirupsen/logrus"
	"go.opentelemetry.io/otel/attribute"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// LogHook is a logrus hook that adds log entries as span events
// on the active span in the log entry's context.
type LogHook struct {
	levels []logrus.Level
}

// NewLogHook creates a logrus hook that records log entries as OTel span events.
func NewLogHook(levels ...logrus.Level) *LogHook {
	if len(levels) == 0 {
		levels = []logrus.Level{
			logrus.ErrorLevel,
			logrus.WarnLevel,
			logrus.InfoLevel,
		}
	}
	return &LogHook{levels: levels}
}

// Levels returns the log levels this hook fires for.
func (h *LogHook) Levels() []logrus.Level {
	return h.levels
}

// Fire is called by logrus when a log entry is fired.
func (h *LogHook) Fire(entry *logrus.Entry) error {
	ctx := entry.Context
	if ctx == nil {
		ctx = context.Background()
	}

	span := oteltrace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return nil
	}

	attrs := make([]attribute.KeyValue, 0, len(entry.Data)+2)
	attrs = append(attrs,
		attribute.String("log.level", entry.Level.String()),
		attribute.String("log.message", entry.Message),
	)

	for k, v := range entry.Data {
		attrs = append(attrs, attribute.String("log.field."+k, fmt.Sprint(v)))
	}

	span.AddEvent("log", oteltrace.WithAttributes(attrs...))

	return nil
}
