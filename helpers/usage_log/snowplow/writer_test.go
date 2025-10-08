//go:build !integration

package snowplow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/snowplow/snowplow-golang-tracker/v3/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/usage_log"
)

// mockHTTPClient captures HTTP requests for testing
type mockHTTPClient struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
}

func (m *mockHTTPClient) Do(req *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.requests = append(m.requests, req)

	// Read and store the body
	if req.Body != nil {
		bodyBytes, _ := io.ReadAll(req.Body)
		m.bodies = append(m.bodies, string(bodyBytes))
		// Reset body so it can be read again if needed
		req.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
	}

	// Return success response
	return &http.Response{
		StatusCode: 200,
		Body:       io.NopCloser(bytes.NewBufferString("OK")),
		Header:     make(http.Header),
	}, nil
}

func (m *mockHTTPClient) getRequests() []*http.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requests
}

func (m *mockHTTPClient) getBodies() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bodies
}

func TestWriter_Store(t *testing.T) {
	mockClient := &mockHTTPClient{}
	w := newTestWriterWithHTTPClient(mockClient)
	defer func() {
		err := w.Close()
		assert.NoError(t, err)
	}()

	record := testRecord()
	err := w.Store(record)
	assert.NoError(t, err)

	// Wait for async send to complete
	time.Sleep(100 * time.Millisecond)

	// Verify HTTP request was made
	requests := mockClient.getRequests()
	require.Len(t, requests, 1, "Expected exactly one HTTP request")

	req := requests[0]
	assert.Equal(t, "POST", req.Method)
	assert.Contains(t, req.URL.String(), "localhost:9090")

	// Verify the request body contains our event data
	bodies := mockClient.getBodies()
	require.Len(t, bodies, 1)

	var payload map[string]interface{}
	err = json.Unmarshal([]byte(bodies[0]), &payload)
	require.NoError(t, err)

	// The payload should have a "data" array with our event
	data, ok := payload["data"].([]interface{})
	require.True(t, ok, "Expected 'data' array in payload")
	require.Greater(t, len(data), 0, "Expected at least one event in data array")

	// Check that the event contains our custom data
	event := data[0].(map[string]interface{})

	// Verify core snowplow envelope fields
	assert.Equal(t, "ue", event["e"], "Expected event type to be 'ue' (unstructured event)")
	assert.NotEmpty(t, event["eid"], "Expected event ID to be present")
	assert.NotEmpty(t, event["dtm"], "Expected device timestamp to be present")

	// We disabled base64 encoding, so verify ue_pr contains plain JSON
	require.NotNil(t, event["ue_pr"], "Expected ue_pr field (plain JSON)")
	ueData := event["ue_pr"].(string)

	var outerWrapper map[string]interface{}
	err = json.Unmarshal([]byte(ueData), &outerWrapper)
	require.NoError(t, err)

	// Verify outer wrapper schema (Snowplow unstructured event schema)
	assert.Equal(t, "iglu:com.snowplowanalytics.snowplow/unstruct_event/jsonschema/1-0-0", outerWrapper["schema"])

	// Get inner self-describing event (our billing event)
	innerData, ok := outerWrapper["data"].(map[string]interface{})
	require.True(t, ok, "Expected inner data object")

	// Verify our billing event schema
	assert.Equal(t, igluSchemaURI, innerData["schema"])

	// Get our actual billing event data
	billingData, ok := innerData["data"].(map[string]interface{})
	require.True(t, ok, "Expected billing event data")

	// Spot check some billing event fields
	assert.Equal(t, "test-uuid", billingData["event_id"])
	assert.Equal(t, "runner_compute_usage", billingData["event_type"])
	assert.Equal(t, "second", billingData["unit_of_measure"])
	assert.Equal(t, float64(123), billingData["quantity"])
	assert.Equal(t, "runner-id", billingData["subject"])

	// Verify metadata is nested correctly
	metadata, ok := billingData["metadata"].(map[string]interface{})
	require.True(t, ok, "Expected metadata object")
	assert.Equal(t, "success", metadata["job_status"])

	t.Logf("Event successfully sent to collector with %d fields", len(event))

	// Verify that storage is empty after successful send
	eventRows := w.emitter.Storage.GetAllEventRows()
	assert.Len(t, eventRows, 0, "Expected storage to be empty after successful send")
}

// newTestWriter creates a writer with a memory storage backend for testing
func newTestWriter() *Writer {
	// Uses in-memory storage by default to avoid network calls during tests
	// Note: Don't include protocol in URI, it's added automatically
	return New("localhost:9090")
}

// newTestWriterWithHTTPClient creates a writer with a custom HTTP client for testing
func newTestWriterWithHTTPClient(httpClient *mockHTTPClient) *Writer {
	w := New("localhost:9090")

	// Replace the emitter's HTTP client with our mock
	// We need to wrap it in an http.Client
	w.emitter.HttpClient = &http.Client{
		Transport: &mockRoundTripper{client: httpClient},
	}

	// Recreate the tracker with the updated emitter, preserving options
	w.tracker = tracker.InitTracker(
		tracker.RequireEmitter(w.emitter),
		tracker.OptionBase64Encode(w.options.Base64Encode),
	)

	return w
}

// mockRoundTripper implements http.RoundTripper to use our mock client
type mockRoundTripper struct {
	client *mockHTTPClient
}

func (m *mockRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return m.client.Do(req)
}

func TestWriter_Store_ClosedStorage(t *testing.T) {
	w := newTestWriter()

	// Close the storage
	err := w.Close()
	require.NoError(t, err)

	// Try to store after close
	record := testRecord()
	err = w.Store(record)
	assert.ErrorIs(t, err, usage_log.ErrStorageIsClosed)
}

func TestWriter_Close_Idempotent(t *testing.T) {
	w := newTestWriter()

	err := w.Close()
	assert.NoError(t, err)

	// Second close should be safe
	err = w.Close()
	assert.NoError(t, err)
}

func TestWriter_BuildBillingEvent(t *testing.T) {
	w := newTestWriter()
	defer func() {
		err := w.Close()
		assert.NoError(t, err)
	}()

	record := testRecord()
	event := w.buildBillingEvent(record)

	// Verify top-level required fields
	assert.Equal(t, "test-uuid", event.EventID)
	assert.Equal(t, "runner_compute_usage", event.EventType)
	assert.Equal(t, "second", event.UnitOfMeasure)
	assert.Equal(t, "SM", event.Realm) // Self-Managed
	assert.NotEmpty(t, event.Timestamp)

	// Verify optional pointer fields
	require.NotNil(t, event.Quantity)
	assert.Equal(t, int64(123), *event.Quantity) // 123.45 -> 123 seconds

	require.NotNil(t, event.InstanceID)
	assert.Equal(t, "dedicated-instance-abc123", *event.InstanceID)

	require.NotNil(t, event.UniqueInstanceID)
	assert.Equal(t, "unique-dedicated-instance-abc123", *event.UniqueInstanceID)

	require.NotNil(t, event.ProjectID)
	assert.Equal(t, int64(42), *event.ProjectID)

	require.NotNil(t, event.NamespaceID)
	assert.Equal(t, int64(123), *event.NamespaceID)

	require.NotNil(t, event.RootNamespaceID)
	assert.Equal(t, int64(100), *event.RootNamespaceID)

	require.NotNil(t, event.Subject)
	assert.Equal(t, "runner-id", *event.Subject)

	// Verify metadata fields
	require.NotNil(t, event.Metadata)
	assert.Equal(t, "success", event.Metadata["job_status"])
	assert.Equal(t, "https://example.com/job/1", event.Metadata["job_id"])
	assert.NotEmpty(t, event.Metadata["started_at"])
	assert.NotEmpty(t, event.Metadata["finished_at"])

	// Verify labels are included in metadata
	assert.Equal(t, "test-value", event.Metadata["test-label"])
}

func TestFormatTimestamp(t *testing.T) {
	ts := time.Date(2024, 9, 23, 14, 30, 45, 123000000, time.UTC)
	formatted := formatTimestamp(ts)

	// Should be in ISO 8601 format with milliseconds
	assert.Equal(t, "2024-09-23T14:30:45.123Z", formatted)
}

func TestExtractJobID(t *testing.T) {
	tests := []struct {
		name     string
		jobURL   string
		expected string
	}{
		{
			name:     "empty URL",
			jobURL:   "",
			expected: "",
		},
		{
			name:     "valid URL",
			jobURL:   "https://example.com/job/12345",
			expected: "https://example.com/job/12345", // TODO: Will be improved to extract just "12345"
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractJobID(tt.jobURL)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestWriter_Store_Concurrent(t *testing.T) {
	mockClient := &mockHTTPClient{}
	w := newTestWriterWithHTTPClient(mockClient)
	defer func() {
		err := w.Close()
		assert.NoError(t, err)
	}()

	// Store multiple records concurrently
	const numRecords = 10
	var wg sync.WaitGroup
	wg.Add(numRecords)

	for i := 0; i < numRecords; i++ {
		go func(idx int) {
			defer wg.Done()
			record := testRecord()
			record.UUID = fmt.Sprintf("test-uuid-%d", idx)
			err := w.Store(record)
			assert.NoError(t, err)
		}(i)
	}

	wg.Wait()

	// Wait for async sends to complete
	time.Sleep(200 * time.Millisecond)

	// Verify all events were sent
	requests := mockClient.getRequests()
	assert.Greater(t, len(requests), 0, "Expected at least one HTTP request")

	// Verify storage is empty after all sends
	eventRows := w.emitter.Storage.GetAllEventRows()
	assert.Len(t, eventRows, 0, "Expected storage to be empty after concurrent sends")
}

func testRecord() usage_log.Record {
	startedAt := time.Date(2024, 9, 23, 14, 27, 45, 123000000, time.UTC)
	finishedAt := time.Date(2024, 9, 23, 14, 30, 45, 123000000, time.UTC)

	return usage_log.Record{
		UUID:      "test-uuid",
		Timestamp: time.Date(2024, 9, 23, 14, 30, 45, 123000000, time.UTC),
		Runner: usage_log.Runner{
			ID:       "runner-id",
			Name:     "runner-name",
			SystemID: "system-id",
		},
		Job: usage_log.Job{
			URL:             "https://example.com/job/1",
			DurationSeconds: 123.45,
			Status:          "success",
			StartedAt:       startedAt,
			FinishedAt:      finishedAt,
			Project: usage_log.Project{
				ID:       42,
				Name:     "test-project",
				FullPath: "group/test-project",
			},
			Namespace: usage_log.Namespace{
				ID:       123,
				Name:     "test-namespace",
				FullPath: "group",
			},
			RootNamespace: usage_log.Namespace{
				ID:       100,
				Name:     "root-namespace",
				FullPath: "group",
			},
			Organization: usage_log.Organization{
				ID:       1,
				Name:     "test-org",
				FullPath: "test-org",
			},
			Instance: usage_log.Instance{
				ID:       "dedicated-instance-abc123",
				UniqueID: "unique-dedicated-instance-abc123",
			},
		},
		Labels: map[string]string{
			"test-label": "test-value",
		},
	}
}
