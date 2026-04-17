//go:build !integration

package autoscaler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComposeResumeKey(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "abc-123",
	}
	assert.Equal(t, `1/sys-1/acquisition-key="abc-123"`, rk.String())
}

func TestComposeResumeKeyMultipleFields(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "abc-123",
		ExecutorData:   &testResumeData{fields: map[string]string{"container-id": "def-456"}},
	}
	result := rk.String()
	parsed, execFields, err := ParseAutoscalerResumeKey(result)
	require.NoError(t, err)
	assert.Equal(t, int64(1), parsed.RunnerID)
	assert.Equal(t, "sys-1", parsed.SystemID)
	assert.Equal(t, "abc-123", parsed.AcquisitionKey)
	assert.Equal(t, "def-456", execFields["container-id"])
}

func TestParseAutoscalerResumeKey(t *testing.T) {
	rk, execFields, err := ParseAutoscalerResumeKey(`1/sys-1/acquisition-key="abc-123"`)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rk.RunnerID)
	assert.Equal(t, "sys-1", rk.SystemID)
	assert.Equal(t, "abc-123", rk.AcquisitionKey)
	assert.Empty(t, execFields)
}

func TestParseAutoscalerResumeKeyUnknownKeysIgnored(t *testing.T) {
	rk, execFields, err := ParseAutoscalerResumeKey(`1/sys-1/acquisition-key="abc",unknown-key="xyz"`)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rk.RunnerID)
	assert.Equal(t, "sys-1", rk.SystemID)
	assert.Equal(t, "abc", rk.AcquisitionKey)
	assert.Equal(t, "xyz", execFields["unknown-key"])
}

func TestParseAutoscalerResumeKeyMalformed(t *testing.T) {
	_, _, err := ParseAutoscalerResumeKey("no-slash-here")
	assert.Error(t, err)

	_, _, err = ParseAutoscalerResumeKey("")
	assert.Error(t, err)

	// Has runner ID but missing system ID segment
	_, _, err = ParseAutoscalerResumeKey(`1/acquisition-key="abc"`)
	assert.Error(t, err)
}

func TestParseAutoscalerResumeKeyMissingAcquisitionKey(t *testing.T) {
	_, _, err := ParseAutoscalerResumeKey(`1/sys-1/container-id="abc"`)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "acquisition-key")
}

func TestRoundTripWithSpecialChars(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "acq-1",
		ExecutorData: &testResumeData{fields: map[string]string{
			"key-with-quotes":    `value with "quotes"`,
			"key-with-backslash": `path\to\file`,
		}},
	}
	key := rk.String()
	parsed, execFields, err := ParseAutoscalerResumeKey(key)
	require.NoError(t, err)
	assert.Equal(t, int64(1), parsed.RunnerID)
	assert.Equal(t, "sys-1", parsed.SystemID)
	assert.Equal(t, "acq-1", parsed.AcquisitionKey)
	assert.Equal(t, `value with "quotes"`, execFields["key-with-quotes"])
	assert.Equal(t, `path\to\file`, execFields["key-with-backslash"])
}

func TestRoundTrip(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       42,
		SystemID:       "machine-abc",
		AcquisitionKey: "uuid-1234",
		ExecutorData:   &testResumeData{fields: map[string]string{"container-id": "container-5678"}},
	}
	key := rk.String()
	parsed, execFields, err := ParseAutoscalerResumeKey(key)
	require.NoError(t, err)
	assert.Equal(t, int64(42), parsed.RunnerID)
	assert.Equal(t, "machine-abc", parsed.SystemID)
	assert.Equal(t, "uuid-1234", parsed.AcquisitionKey)
	assert.Equal(t, "container-5678", execFields["container-id"])
}

func TestComposeResumeKeyDeterministic(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "acq-1",
		ExecutorData: &testResumeData{fields: map[string]string{
			"zebra": "z-val",
			"alpha": "a-val",
			"mid":   "m-val",
		}},
	}
	key1 := rk.String()
	key2 := rk.String()
	assert.Equal(t, key1, key2, "AutoscalerResumeKey.String should be deterministic regardless of map iteration order")
}

func TestParseResumeKeyFieldsEmptyRunnerID(t *testing.T) {
	_, _, err := ParseAutoscalerResumeKey(`/sys-1/acquisition-key="abc"`)
	assert.Error(t, err, "empty runner ID (slash at index 0) should produce an error")
}

func TestParseResumeKeyFieldsEmptyFieldValue(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "acq-1",
		ExecutorData:   &testResumeData{fields: map[string]string{"key": ""}},
	}
	key := rk.String()
	parsed, execFields, err := ParseAutoscalerResumeKey(key)
	require.NoError(t, err)
	assert.Equal(t, int64(1), parsed.RunnerID)
	assert.Equal(t, "sys-1", parsed.SystemID)
	assert.Equal(t, "", execFields["key"], "empty value should survive round-trip")
}

func TestParseResumeKeyFieldsNoFields(t *testing.T) {
	runnerID, systemID, fields, err := parseResumeKeyFields("1/sys-1/")
	require.NoError(t, err)
	assert.Equal(t, int64(1), runnerID)
	assert.Equal(t, "sys-1", systemID)
	assert.Empty(t, fields, "no fields after slash should yield empty map")
}

func TestRoundTripWithEmbeddedCommaInQuotes(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "acq-1",
		ExecutorData:   &testResumeData{fields: map[string]string{"key": `value,with,commas`}},
	}
	key := rk.String()
	_, execFields, err := ParseAutoscalerResumeKey(key)
	require.NoError(t, err)
	assert.Equal(t, `value,with,commas`, execFields["key"])
}

func TestParseResumeKeyFieldsMalformedField(t *testing.T) {
	runnerID, systemID, fields, err := parseResumeKeyFields("1/sys-1/key-without-equals")
	require.NoError(t, err)
	assert.Equal(t, int64(1), runnerID)
	assert.Equal(t, "sys-1", systemID)
	assert.Empty(t, fields, "field without '=' should be skipped")
}

func TestRoundTripWithTrailingBackslash(t *testing.T) {
	rk := &AutoscalerResumeKey{
		RunnerID:       1,
		SystemID:       "sys-1",
		AcquisitionKey: "acq-1",
		ExecutorData:   &testResumeData{fields: map[string]string{"path": `C:\Users\`}},
	}
	key := rk.String()
	_, execFields, err := ParseAutoscalerResumeKey(key)
	require.NoError(t, err)
	assert.Equal(t, `C:\Users\`, execFields["path"])
}

// testResumeData is a test helper implementing common.ExecutorResumeData.
type testResumeData struct {
	fields map[string]string
}

func (d *testResumeData) Marshal() map[string]string { return d.fields }
