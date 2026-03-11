//go:build !integration

package labels

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/helpers"
)

const (
	testRunnerName         = "test-runner-name"
	testRunnerToken        = "test-a1b2c3d4e5f6g7h8"
	testRunnerSystemID     = "test-system-id"
	testJobID              = 123
	testJobName            = "test-job-name"
	testProjectID          = 456
	testProjectName        = "test-project-name"
	testNamespaceID        = 789
	testNamespaceName      = "test-namespace-name"
	testRootNamespaceID    = 987
	testRootNamespaceName  = "test-root-namespace-name"
	testOrganizationID     = 654
	testGitLabInstanceUUID = "test-gitlab-instance-uuid"
	testRepoURL            = "https://gitlab.example.com/project/path"
	testSHA                = "1234abcd"
	testBeforeSHA          = "5678efgh"
	testRef                = "test-git-ref"
	testJobTimeoutSeconds  = 1234
	testJobVariable        = "TEST_JOB_VARIABLE"
	testJobVariableValue   = "test-job-variable-value"
)

var (
	testRunnerConfig = &common.RunnerConfig{
		Name: testRunnerName,
		RunnerCredentials: common.RunnerCredentials{
			Token: testRunnerToken,
		},
		SystemID: testRunnerSystemID,
	}

	testBuild = &common.Build{
		Runner: testRunnerConfig,
		Job: spec.Job{
			ID: testJobID,
			JobInfo: spec.JobInfo{
				Name:            testJobName,
				ProjectID:       testProjectID,
				ProjectName:     testProjectName,
				NamespaceID:     testNamespaceID,
				RootNamespaceID: testRootNamespaceID,
				OrganizationID:  testOrganizationID,
				InstanceUUID:    testGitLabInstanceUUID,
			},
			GitInfo: spec.GitInfo{
				RepoURL:   testRepoURL,
				Ref:       testRef,
				Sha:       testSHA,
				BeforeSha: testBeforeSHA,
			},
			RunnerInfo: spec.RunnerInfo{
				Timeout: testJobTimeoutSeconds,
			},
			Variables: spec.Variables{
				{
					Key:   "CI_PROJECT_NAMESPACE",
					Value: testNamespaceName,
				},
				{
					Key:   "CI_PROJECT_ROOT_NAMESPACE",
					Value: testRootNamespaceName,
				},
				{
					Key:   testJobVariable,
					Value: testJobVariableValue,
				},
			},
		},
	}
)

func TestLabels(t *testing.T) {
	assertProjectUniqueName := func(t *testing.T, value string) {
		assert.Contains(t, value, helpers.ShortenToken(testRunnerToken))
		assert.Contains(t, value, fmt.Sprintf("project-%d", testProjectID))
	}

	tests := map[string]struct {
		build  *common.Build
		config *common.RunnerConfig

		assertError func(t *testing.T, err error)
	}{
		"build not provided": {
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, ErrMissingConfiguration)
				assert.Contains(t, err.Error(), "build")
			},
		},
		"runnerConfig not provided": {
			build: testBuild,
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, ErrMissingConfiguration)
				assert.Contains(t, err.Error(), "runnerConfig")
			},
		},
		"valid": {
			build:  testBuild,
			config: testRunnerConfig,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			f, err := NewFactory(tt.build, tt.config)

			if tt.assertError != nil {
				tt.assertError(t, err)
				return
			}

			assert.NoError(t, err)

			l := f.Labels().Map()

			require.Contains(t, l, "pod")
			assertProjectUniqueName(t, l["pod"])

			require.Contains(t, l, "job.runner.gitlab.com/pod")
			assertProjectUniqueName(t, l["job.runner.gitlab.com/pod"])

			require.Contains(t, l, "project.runner.gitlab.com/id")
			assert.Equal(t, strconv.Itoa(testProjectID), l["project.runner.gitlab.com/id"])

			require.Contains(t, l, "project.runner.gitlab.com/name")
			assert.Equal(t, testProjectName, l["project.runner.gitlab.com/name"])

			require.Contains(t, l, "project.runner.gitlab.com/namespace-id")
			assert.Equal(t, strconv.Itoa(testNamespaceID), l["project.runner.gitlab.com/namespace-id"])

			require.Contains(t, l, "project.runner.gitlab.com/namespace")
			assert.Equal(t, testNamespaceName, l["project.runner.gitlab.com/namespace"])

			require.Contains(t, l, "project.runner.gitlab.com/root-namespace-id")
			assert.Equal(t, strconv.Itoa(testRootNamespaceID), l["project.runner.gitlab.com/root-namespace-id"])

			require.Contains(t, l, "project.runner.gitlab.com/root-namespace")
			assert.Equal(t, testRootNamespaceName, l["project.runner.gitlab.com/root-namespace"])

			require.Contains(t, l, "project.runner.gitlab.com/organization-id")
			assert.Equal(t, strconv.Itoa(testOrganizationID), l["project.runner.gitlab.com/organization-id"])

			require.Contains(t, l, "project.runner.gitlab.com/gitlab-instance-uuid")
			assert.Equal(t, testGitLabInstanceUUID, l["project.runner.gitlab.com/gitlab-instance-uuid"])

			require.Contains(t, l, "manager.runner.gitlab.com/name")
			assert.Equal(t, testRunnerName, l["manager.runner.gitlab.com/name"])

			require.Contains(t, l, "manager.runner.gitlab.com/id-short")
			assert.Equal(t, helpers.ShortenToken(testRunnerToken), l["manager.runner.gitlab.com/id-short"])

			require.Contains(t, l, "manager.runner.gitlab.com/system-id")
			assert.Equal(t, testRunnerSystemID, l["manager.runner.gitlab.com/system-id"])
		})
	}
}

func TestAnnotations(t *testing.T) {
	tests := map[string]struct {
		build  *common.Build
		config *common.RunnerConfig

		assertError func(t *testing.T, err error)
	}{
		"build not provided": {
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, ErrMissingConfiguration)
				assert.Contains(t, err.Error(), "build")
			},
		},
		"runnerConfig not provided": {
			build: testBuild,
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, ErrMissingConfiguration)
				assert.Contains(t, err.Error(), "runnerConfig")
			},
		},
		"valid": {
			build:  testBuild,
			config: testRunnerConfig,
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			f, err := NewFactory(tt.build, tt.config)

			if tt.assertError != nil {
				tt.assertError(t, err)
				return
			}

			assert.NoError(t, err)

			a := f.Annotations().Map()

			require.Contains(t, a, "job.runner.gitlab.com/id")
			assert.Equal(t, strconv.Itoa(testJobID), a["job.runner.gitlab.com/id"])

			require.Contains(t, a, "job.runner.gitlab.com/name")
			assert.Equal(t, testJobName, a["job.runner.gitlab.com/name"])

			require.Contains(t, a, "job.runner.gitlab.com/url")
			assert.Equal(t, fmt.Sprintf("%s/-/jobs/%d", testRepoURL, testJobID), a["job.runner.gitlab.com/url"])

			require.Contains(t, a, "job.runner.gitlab.com/sha")
			assert.Equal(t, testSHA, a["job.runner.gitlab.com/sha"])

			require.Contains(t, a, "job.runner.gitlab.com/before_sha")
			assert.Equal(t, testBeforeSHA, a["job.runner.gitlab.com/before_sha"])

			require.Contains(t, a, "job.runner.gitlab.com/ref")
			assert.Equal(t, testRef, a["job.runner.gitlab.com/ref"])

			require.Contains(t, a, "job.runner.gitlab.com/timeout")
			assert.Equal(t, "20m34s", a["job.runner.gitlab.com/timeout"])

			require.Contains(t, a, "project.runner.gitlab.com/id")
			assert.Equal(t, strconv.Itoa(testProjectID), a["project.runner.gitlab.com/id"])
		})
	}
}

func BenchmarkLabels(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()

	f, err := NewFactory(testBuild, testRunnerConfig)
	require.NoError(b, err)

	for range b.N {
		f.Labels()
	}
}

func BenchmarkAnnotations(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()

	f, err := NewFactory(testBuild, testRunnerConfig)
	require.NoError(b, err)

	for range b.N {
		f.Labels()
	}
}
