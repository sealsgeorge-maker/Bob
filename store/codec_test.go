//go:build !integration

package store

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestGobJobCodec_Encode(t *testing.T) {
	codec := gobJobCodec{}

	tests := []struct {
		name        string
		job         *common.Job
		expectError bool
		errorMsg    string
	}{
		{
			name:        "nil job",
			job:         nil,
			expectError: true,
			errorMsg:    "cannot encode nil job",
		},
		{
			name: "valid job",
			job: common.NewJob(&common.JobResponse{
				ID:    1,
				Token: "test-token",
				JobInfo: common.JobInfo{
					Name:  "test-job",
					Stage: "test",
				},
				GitInfo: common.GitInfo{
					RepoURL:   "https://example.com/repo.git",
					Ref:       "refs/heads/main",
					Sha:       "abc123",
					BeforeSha: "def456",
				},
				Variables: common.JobVariables{
					{Key: "TEST_VAR", Value: "test-value"},
				},
			}),
			expectError: false,
		},
		{
			name: "job with artifacts",
			job: common.NewJob(&common.JobResponse{
				ID:    2,
				Token: "test-token-2",
				JobInfo: common.JobInfo{
					Name:  "artifact-job",
					Stage: "build",
				},
				GitInfo: common.GitInfo{
					RepoURL:   "https://example.com/repo2.git",
					Ref:       "refs/heads/develop",
					Sha:       "xyz789",
					BeforeSha: "uvw012",
				},
				Variables: common.JobVariables{
					{Key: "CI_JOB_ID", Value: "2"},
					{Key: "CI_COMMIT_SHA", Value: "xyz789"},
				},
				Artifacts: common.Artifacts{
					{
						Paths: common.ArtifactPaths{"build/", "dist/"},
					},
				},
			}),
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := codec.Encode(&buf, tt.job)

			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				return
			}

			require.NoError(t, err)
			assert.Greater(t, buf.Len(), 0, "encoded data should not be empty")
		})
	}
}

func TestGobJobCodec_Decode(t *testing.T) {
	codec := gobJobCodec{}

	tests := []struct {
		name        string
		setupJob    *common.Job
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid encoded job",
			setupJob: common.NewJob(&common.JobResponse{
				ID:    1,
				Token: "test-token",
				JobInfo: common.JobInfo{
					Name:  "test-job",
					Stage: "test",
				},
				GitInfo: common.GitInfo{
					RepoURL:   "https://example.com/repo.git",
					Ref:       "refs/heads/main",
					Sha:       "abc123",
					BeforeSha: "def456",
				},
				Variables: common.JobVariables{
					{Key: "TEST_VAR", Value: "test-value"},
				},
			}),
			expectError: false,
		},
		{
			name: "job with complex data",
			setupJob: common.NewJob(&common.JobResponse{
				ID:    2,
				Token: "complex-token",
				JobInfo: common.JobInfo{
					Name:        "complex-job",
					Stage:       "integration",
					ProjectID:   42,
					ProjectName: "test-project",
				},
				GitInfo: common.GitInfo{
					RepoURL:   "https://example.com/complex-repo.git",
					Ref:       "refs/heads/feature/complex",
					Sha:       "complex123",
					BeforeSha: "before123",
				},
				Variables: common.JobVariables{
					{Key: "CI_JOB_ID", Value: "2"},
					{Key: "CI_COMMIT_SHA", Value: "complex123"},
					{Key: "KUBERNETES_NAMESPACE", Value: "test-ns"},
				},
				Steps: common.Steps{
					{
						Name:         "script",
						Script:       []string{"echo 'test'", "make build"},
						When:         "on_success",
						AllowFailure: false,
					},
				},
				Artifacts: common.Artifacts{
					{
						Paths:    common.ArtifactPaths{"build/", "dist/", "reports/"},
						ExpireIn: "1 week",
						When:     "always",
					},
				},
			}),
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// First encode the job
			var encodeBuf bytes.Buffer
			err := codec.Encode(&encodeBuf, tt.setupJob)
			require.NoError(t, err)

			// Then decode it back
			decodedJob, err := codec.Decode(&encodeBuf)

			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, decodedJob)

			// Verify key fields are preserved
			assert.Equal(t, tt.setupJob.ID, decodedJob.ID)
			assert.Equal(t, tt.setupJob.Token, decodedJob.Token)
			assert.Equal(t, tt.setupJob.GitInfo.RepoURL, decodedJob.GitInfo.RepoURL)
			assert.Equal(t, tt.setupJob.GitInfo.Ref, decodedJob.GitInfo.Ref)
			assert.Equal(t, tt.setupJob.GitInfo.Sha, decodedJob.GitInfo.Sha)
			assert.Equal(t, tt.setupJob.GitInfo.BeforeSha, decodedJob.GitInfo.BeforeSha)
			assert.Equal(t, tt.setupJob.JobInfo.Name, decodedJob.JobInfo.Name)
			assert.Equal(t, tt.setupJob.JobInfo.Stage, decodedJob.JobInfo.Stage)

			// Verify variables are preserved
			assert.Len(t, decodedJob.Variables, len(tt.setupJob.Variables))
			for i, variable := range tt.setupJob.Variables {
				assert.Equal(t, variable.Key, decodedJob.Variables[i].Key)
				assert.Equal(t, variable.Value, decodedJob.Variables[i].Value)
			}
		})
	}
}

func TestGobJobCodec_DecodeInvalidData(t *testing.T) {
	codec := gobJobCodec{}

	tests := []struct {
		name     string
		data     string
		errorMsg string
	}{
		{
			name:     "empty data",
			data:     "",
			errorMsg: "EOF",
		},
		{
			name:     "invalid gob data",
			data:     "invalid gob data",
			errorMsg: "unexpected EOF",
		},
		{
			name:     "partial gob data",
			data:     "\x07\x55\x01\x01",
			errorMsg: "unexpected EOF",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := strings.NewReader(tt.data)
			job, err := codec.Decode(reader)

			require.Error(t, err)
			assert.Nil(t, job)
			assert.Contains(t, err.Error(), tt.errorMsg)
		})
	}
}

func TestGobJobCodec_RoundTrip(t *testing.T) {
	codec := gobJobCodec{}

	originalJob := common.NewJob(&common.JobResponse{
		ID:    123,
		Token: "roundtrip-token",
		JobInfo: common.JobInfo{
			Name:        "roundtrip-job",
			Stage:       "test",
			ProjectID:   99,
			ProjectName: "roundtrip-project",
		},
		GitInfo: common.GitInfo{
			RepoURL:   "https://example.com/roundtrip.git",
			Ref:       "refs/heads/main",
			Sha:       "roundtrip123",
			BeforeSha: "roundtripbefore",
		},
		Variables: common.JobVariables{
			{Key: "CI_JOB_ID", Value: "123"},
			{Key: "CI_COMMIT_SHA", Value: "roundtrip123"},
			{Key: "DOCKER_IMAGE", Value: "golang:1.19"},
		},
		Steps: common.Steps{
			{
				Name:   "test",
				Script: []string{"go test ./..."},
				When:   "on_success",
			},
		},
	})

	// Encode
	var buf bytes.Buffer
	err := codec.Encode(&buf, originalJob)
	require.NoError(t, err)

	// Decode
	decodedJob, err := codec.Decode(&buf)
	require.NoError(t, err)
	require.NotNil(t, decodedJob)

	// Verify all fields match
	assert.Equal(t, originalJob.ID, decodedJob.ID)
	assert.Equal(t, originalJob.Token, decodedJob.Token)
	assert.Equal(t, originalJob.GitInfo.RepoURL, decodedJob.GitInfo.RepoURL)
	assert.Equal(t, originalJob.GitInfo.Ref, decodedJob.GitInfo.Ref)
	assert.Equal(t, originalJob.GitInfo.Sha, decodedJob.GitInfo.Sha)
	assert.Equal(t, originalJob.GitInfo.BeforeSha, decodedJob.GitInfo.BeforeSha)

	// JobInfo fields
	assert.Equal(t, originalJob.JobInfo.Name, decodedJob.JobInfo.Name)
	assert.Equal(t, originalJob.JobInfo.Stage, decodedJob.JobInfo.Stage)
	assert.Equal(t, originalJob.JobInfo.ProjectID, decodedJob.JobInfo.ProjectID)
	assert.Equal(t, originalJob.JobInfo.ProjectName, decodedJob.JobInfo.ProjectName)

	// Variables
	assert.Len(t, decodedJob.Variables, len(originalJob.Variables))
	for i, variable := range originalJob.Variables {
		assert.Equal(t, variable.Key, decodedJob.Variables[i].Key)
		assert.Equal(t, variable.Value, decodedJob.Variables[i].Value)
	}
}

func TestJSONJobCodec_Encode(t *testing.T) {
	codec := JSONJobCodec{}

	tests := []struct {
		name        string
		job         *common.Job
		expectError bool
		errorMsg    string
	}{
		{
			name:        "nil job",
			job:         nil,
			expectError: true,
			errorMsg:    "cannot encode nil job",
		},
		{
			name: "valid job",
			job: common.NewJob(&common.JobResponse{
				ID:    1,
				Token: "json-token",
				JobInfo: common.JobInfo{
					Name:  "json-job",
					Stage: "build",
				},
				GitInfo: common.GitInfo{
					RepoURL:   "https://example.com/json-repo.git",
					Ref:       "refs/heads/main",
					Sha:       "json123",
					BeforeSha: "jsonbefore",
				},
				Variables: common.JobVariables{
					{Key: "FORMAT", Value: "json"},
				},
			}),
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := codec.Encode(&buf, tt.job)

			if tt.expectError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
				return
			}

			require.NoError(t, err)
			assert.Greater(t, buf.Len(), 0, "encoded JSON should not be empty")

			// Verify it's valid JSON
			encoded := buf.String()
			assert.True(t, strings.HasPrefix(encoded, "{"), "should start with JSON object")
			assert.True(t, strings.HasSuffix(strings.TrimSpace(encoded), "}"), "should end with JSON object")
		})
	}
}

func TestJSONJobCodec_Decode(t *testing.T) {
	codec := JSONJobCodec{}

	// Test that decode is not implemented
	reader := strings.NewReader("{}")
	job, err := codec.Decode(reader)

	require.Error(t, err)
	assert.Nil(t, job)
	assert.Contains(t, err.Error(), "not implemented")
}

func TestJobCodecInterfaces(t *testing.T) {
	// Verify that codecs implement the expected interfaces
	var gobCodec jobCodec = gobJobCodec{}
	var jsonCodec jobEncoder = JSONJobCodec{}

	assert.NotNil(t, gobCodec)
	assert.NotNil(t, jsonCodec)

	// Test interface methods exist
	job := common.NewJob(&common.JobResponse{
		ID:    1,
		Token: "interface-test",
		GitInfo: common.GitInfo{
			RepoURL: "https://example.com/interface.git",
			Ref:     "refs/heads/main",
		},
	})

	var buf bytes.Buffer

	// Test encoder interface
	err := gobCodec.Encode(&buf, job)
	assert.NoError(t, err)

	// Test decoder interface
	decodedJob, err := gobCodec.Decode(&buf)
	assert.NoError(t, err)
	assert.NotNil(t, decodedJob)

	// Test JSON encoder interface
	buf.Reset()
	err = jsonCodec.Encode(&buf, job)
	assert.NoError(t, err)
}
