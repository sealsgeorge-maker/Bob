package log

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDebugMessage(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "debug")

	Debug(ctx, "test debug message")

	output := buf.String()
	assert.Contains(t, output, "test debug message")
	assert.Contains(t, output, ANSI_GREY)
	assert.Contains(t, output, ANSI_RESET)
}

func TestInfoMessage(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "info")

	Info(ctx, "test info message")

	output := buf.String()
	assert.Equal(t, "test info message\n", output)
	// Info messages should not have ANSI colors
	assert.NotContains(t, output, ANSI_GREY)
	assert.NotContains(t, output, ANSI_BOLD_YELLOW)
	assert.NotContains(t, output, ANSI_BOLD_RED)
}

func TestNoticeMessage(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "info")

	Notice(ctx, "test notice message")

	output := buf.String()
	assert.Contains(t, output, "test notice message")
	assert.Contains(t, output, ANSI_BOLD_GREEN)
	assert.Contains(t, output, ANSI_RESET)
}

func TestWarnMessage(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "warn")

	Warn(ctx, "test warning message")

	output := buf.String()
	assert.Contains(t, output, "WARNING: test warning message")
	assert.Contains(t, output, ANSI_BOLD_YELLOW)
	assert.Contains(t, output, ANSI_RESET)
}

func TestErrorMessage(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "error")

	Error(ctx, "test error message")

	output := buf.String()
	assert.Contains(t, output, "ERROR: test error message")
	assert.Contains(t, output, ANSI_BOLD_RED)
	assert.Contains(t, output, ANSI_RESET)
}

func TestLogLevelFiltering(t *testing.T) {
	tests := []struct {
		name     string
		level    string
		logFunc  func(context.Context, string, ...any)
		message  string
		expected bool
	}{
		{"debug level allows debug", "debug", Debug, "debug msg", true},
		{"info level blocks debug", "info", Debug, "debug msg", false},
		{"warn level blocks info", "warn", Info, "info msg", false},
		{"error level blocks warn", "error", Warn, "warn msg", false},
		{"info level allows info", "info", Info, "info msg", true},
		{"warn level allows warn", "warn", Warn, "warn msg", true},
		{"error level allows error", "error", Error, "error msg", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			ctx := NewContext(context.Background(), &buf, tt.level)

			tt.logFunc(ctx, tt.message)

			if tt.expected {
				assert.NotEmpty(t, buf.String(), "Expected output but got none")
			} else {
				assert.Empty(t, buf.String(), "Expected no output but got: %s", buf.String())
			}
		})
	}
}

func TestArgumentsEvenNumber(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "info")

	Info(ctx, "test message", "key1", "value1", "key2", "value2")

	output := buf.String()
	assert.Equal(t, "test message key1=value1 key2=value2\n", output)
}

func TestArgumentsOddNumber(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "info")

	Info(ctx, "test message", "key1", "value1", "key2")

	output := buf.String()
	assert.Equal(t, "test message key1=value1 key2=!MISSING\n", output)
}

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expected    logLevel
		expectError bool
	}{
		{"empty string defaults to info", "", infoLevel, false},
		{"debug level", "debug", debugLevel, false},
		{"info level", "info", infoLevel, false},
		{"warn level", "warn", warnLevel, false},
		{"error level", "error", errorLevel, false},
		{"case insensitive", "DebUg", debugLevel, false},
		{"invalid level", "invalid", infoLevel, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			level, err := parseLogLevel(tt.input)

			assert.Equal(t, tt.expected, level)
			if tt.expectError {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), "failed to parse log level")
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestNewContextWithInvalidLevel(t *testing.T) {
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), &buf, "invalid")

	// Should default to info level and log a warning
	Info(ctx, "test")

	output := buf.String()
	// Should contain both the warning about invalid level and the test message
	assert.Contains(t, output, "WARNING:")
	assert.Contains(t, output, "failed to parse log level invalid")
	assert.Contains(t, output, "test")
}

func TestIsDebugMode(t *testing.T) {
	tests := []struct {
		name     string
		level    string
		expected bool
	}{
		{"debug mode is true when level is debug", "debug", true},
		{"debug mode is false when level is info", "info", false},
		{"debug mode is false when level is warn", "warn", false},
		{"debug mode is false when level is error", "error", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			ctx := NewContext(context.Background(), &buf, tt.level)
			assert.Equal(t, tt.expected, IsDebugMode(ctx))
		})
	}
}
