//go:build !integration

package network

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
)

func TestDoMeasuredJSON_CreatesSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(tp)
	defer func() { _ = tp.Shutdown(t.Context()) }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		resp := spec.Job{ID: 1}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewGitLabClient()
	config := common.RunnerConfig{
		RunnerCredentials: common.RunnerCredentials{
			URL:   server.URL,
			Token: "test-token",
		},
		SystemID: "test-system",
	}

	_, _ = client.RequestJob(t.Context(), config, nil)

	spans := recorder.Ended()
	require.NotEmpty(t, spans)

	// Find the span for request_job
	var found bool
	for _, s := range spans {
		if s.Name() != "gitlab_api.request_job" {
			continue
		}
		found = true
		// Verify attributes
		attrMap := make(map[string]interface{})
		for _, attr := range s.Attributes() {
			attrMap[string(attr.Key)] = attr.Value.AsInterface()
		}
		assert.Equal(t, "POST", attrMap["http.method"])
		assert.Equal(t, "request_job", attrMap["gitlab.api.endpoint"])
		assert.Contains(t, attrMap, "http.status_code")
		break
	}
	assert.True(t, found, "expected to find a span named gitlab_api.request_job")
}

func TestDoMeasuredRaw_CreatesSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(tp)
	defer func() { _ = tp.Shutdown(t.Context()) }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "0-2")
		w.Header().Set("Job-Status", "running")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	client := NewGitLabClient()
	config := common.RunnerConfig{
		RunnerCredentials: common.RunnerCredentials{
			URL:   server.URL,
			Token: "test-token",
		},
		SystemID: "test-system",
	}

	_ = client.PatchTrace(config, &common.JobCredentials{
		ID:    1,
		Token: "job-token",
	}, []byte("log"), 0, false)

	spans := recorder.Ended()
	require.NotEmpty(t, spans)

	var found bool
	for _, s := range spans {
		if s.Name() != "gitlab_api.patch_trace" {
			continue
		}
		found = true
		attrMap := make(map[string]interface{})
		for _, attr := range s.Attributes() {
			attrMap[string(attr.Key)] = attr.Value.AsInterface()
		}
		assert.Equal(t, "PATCH", attrMap["http.method"])
		assert.Equal(t, "patch_trace", attrMap["gitlab.api.endpoint"])
		break
	}
	assert.True(t, found, "expected to find a span named gitlab_api.patch_trace")
}
