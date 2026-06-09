package log

import (
	"io"
	"testing"

	"github.com/sirupsen/logrus"
)

// BenchmarkLogrusPerformance provides detailed analysis of logrus (v1) performance
// to serve as a baseline for comparison with v2 slog implementations.
func BenchmarkLogrusPerformance(b *testing.B) {
	b.Run("basic_info", func(b *testing.B) {
		logger := logrus.New()
		logger.Out = io.Discard
		logger.Formatter = &logrus.JSONFormatter{}
		logger.Level = logrus.InfoLevel

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			logger.Info("test message")
		}
	})

	b.Run("with_single_field", func(b *testing.B) {
		logger := logrus.New()
		logger.Out = io.Discard
		logger.Formatter = &logrus.JSONFormatter{}
		logger.Level = logrus.InfoLevel

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			logger.WithField("key", "value").Info("test message")
		}
	})

	b.Run("with_two_fields", func(b *testing.B) {
		logger := logrus.New()
		logger.Out = io.Discard
		logger.Formatter = &logrus.JSONFormatter{}
		logger.Level = logrus.InfoLevel

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			logger.WithFields(Fields{
				"key1": "value1",
				"key2": "value2",
			}).Info("test message")
		}
	})

	b.Run("with_five_fields", func(b *testing.B) {
		logger := logrus.New()
		logger.Out = io.Discard
		logger.Formatter = &logrus.JSONFormatter{}
		logger.Level = logrus.InfoLevel

		fields := Fields{
			"key1": "value1",
			"key2": "value2",
			"key3": "value3",
			"key4": "value4",
			"key5": "value5",
		}

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			logger.WithFields(fields).Info("test message")
		}
	})

	b.Run("with_ten_fields", func(b *testing.B) {
		logger := logrus.New()
		logger.Out = io.Discard
		logger.Formatter = &logrus.JSONFormatter{}
		logger.Level = logrus.InfoLevel

		fields := Fields{
			"key1":  "value1",
			"key2":  "value2",
			"key3":  "value3",
			"key4":  "value4",
			"key5":  "value5",
			"key6":  "value6",
			"key7":  "value7",
			"key8":  "value8",
			"key9":  "value9",
			"key10": "value10",
		}

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			logger.WithFields(fields).Info("test message")
		}
	})

	b.Run("with_error", func(b *testing.B) {
		logger := logrus.New()
		logger.Out = io.Discard
		logger.Formatter = &logrus.JSONFormatter{}
		logger.Level = logrus.InfoLevel

		testErr := &testError{msg: "test error"}

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			logger.WithError(testErr).Info("test message")
		}
	})
}

// testError is a simple error type for benchmarking.
type testError struct {
	msg string
}

func (e *testError) Error() string {
	return e.msg
}
