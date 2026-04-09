package di

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContainer_GitFetcher_Singleton(t *testing.T) {
	container := NewContainer()

	// Get GitFetcher instance twice
	fetcher1, err1 := container.GitFetcher()
	require.NoError(t, err1)
	require.NotNil(t, fetcher1)

	fetcher2, err2 := container.GitFetcher()
	require.NoError(t, err2)
	require.NotNil(t, fetcher2)

	// Should be the same instance (singleton pattern)
	assert.Same(t, fetcher1, fetcher2, "GitFetcher should return the same instance (singleton)")
}

func TestContainer_StepRunnerService_SharedGitFetcher(t *testing.T) {
	container := NewContainer()

	// Get GitFetcher directly
	directFetcher, err := container.GitFetcher()
	require.NoError(t, err)

	// Get StepResourceParser (which uses GitFetcher internally)
	stepResourceParser, err := container.StepResourceParser()
	require.NoError(t, err)
	require.NotNil(t, stepResourceParser)

	// Get StepRunnerService (which also uses GitFetcher internally)
	stepRunnerService, err := container.StepRunnerService()
	require.NoError(t, err)
	require.NotNil(t, stepRunnerService)

	// Verify that both services use the same GitFetcher instance
	// This tests that the singleton pattern prevents dual instances
	// Since we can't directly access the internal GitFetcher instances,
	// we verify that getting GitFetcher after creating services still returns the same instance
	laterFetcher, err := container.GitFetcher()
	require.NoError(t, err)
	assert.Same(t, directFetcher, laterFetcher,
		"GitFetcher should remain the same instance across all service creations")
}
