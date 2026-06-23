//go:build !integration

package common

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	oteltrace "go.opentelemetry.io/otel/trace"

	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

func TestBuild_InjectTraceContext_NoSpan(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}

	build.injectTraceContext(t.Context())

	// No TRACEPARENT should be added when there's no valid span
	for _, v := range build.Variables {
		assert.NotEqual(t, "TRACEPARENT", v.Key)
	}
}

func TestBuild_InjectTraceContext_InvalidSpanContext(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}

	// Empty span context is invalid
	ctx := oteltrace.ContextWithSpanContext(t.Context(), oteltrace.SpanContext{})
	build.injectTraceContext(ctx)

	for _, v := range build.Variables {
		assert.NotEqual(t, "TRACEPARENT", v.Key)
	}
}

func TestBuild_InjectTraceContext_ValidSpan(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{
		{Key: "CI_JOB_ID", Value: "123", Public: true},
	}

	traceID := oteltrace.TraceID{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xab, 0xcd}
	spanID := oteltrace.SpanID{0, 0, 0, 0, 0, 0, 0xab, 0xcd}

	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: oteltrace.FlagsSampled,
	})
	ctx := oteltrace.ContextWithSpanContext(t.Context(), sc)

	build.injectTraceContext(ctx)

	var traceparent string
	for _, v := range build.Variables {
		if v.Key == "TRACEPARENT" {
			traceparent = v.Value
		}
	}

	require.NotEmpty(t, traceparent)
	assert.Equal(t, "00-0000000000000000000000000000abcd-000000000000abcd-01", traceparent)
}

func TestBuild_InjectTraceContext_NotSampled(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}

	traceID := oteltrace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := oteltrace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}

	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: 0, // not sampled
	})
	ctx := oteltrace.ContextWithSpanContext(t.Context(), sc)

	build.injectTraceContext(ctx)

	var traceparent string
	for _, v := range build.Variables {
		if v.Key == "TRACEPARENT" {
			traceparent = v.Value
		}
	}

	require.NotEmpty(t, traceparent)
	assert.Contains(t, traceparent, "-00") // ends with -00 (not sampled)
}

func TestBuild_InjectTraceContext_WithTraceState(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}

	traceID := oteltrace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := oteltrace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}

	ts, err := oteltrace.ParseTraceState("vendor1=value1")
	require.NoError(t, err)

	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: oteltrace.FlagsSampled,
		TraceState: ts,
	})
	ctx := oteltrace.ContextWithSpanContext(t.Context(), sc)

	build.injectTraceContext(ctx)

	var tracestate string
	for _, v := range build.Variables {
		if v.Key == "TRACESTATE" {
			tracestate = v.Value
		}
	}

	assert.Equal(t, "vendor1=value1", tracestate)
}

func TestBuild_InjectTraceContext_NoTraceState(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}

	traceID := oteltrace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := oteltrace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}

	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: oteltrace.FlagsSampled,
	})
	ctx := oteltrace.ContextWithSpanContext(t.Context(), sc)

	build.injectTraceContext(ctx)

	for _, v := range build.Variables {
		assert.NotEqual(t, "TRACESTATE", v.Key)
	}
}

func TestBuild_InjectTraceContext_InvalidatesCachedVariables(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}
	// Simulate cached variables
	build.allVariables = spec.Variables{{Key: "cached", Value: "yes"}}

	traceID := oteltrace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := oteltrace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}

	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: oteltrace.FlagsSampled,
	})
	ctx := oteltrace.ContextWithSpanContext(t.Context(), sc)

	build.injectTraceContext(ctx)

	assert.Nil(t, build.allVariables)
}

func TestBuild_InjectTraceContext_IsPublic(t *testing.T) {
	build := &Build{}
	build.Variables = spec.Variables{}

	traceID := oteltrace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := oteltrace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}

	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: oteltrace.FlagsSampled,
	})
	ctx := oteltrace.ContextWithSpanContext(t.Context(), sc)

	build.injectTraceContext(ctx)

	for _, v := range build.Variables {
		if v.Key == "TRACEPARENT" {
			assert.True(t, v.Public)
		}
	}
}
