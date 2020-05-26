package networks

import (
	"context"
	"testing"

	"github.com/docker/docker/api/types/container"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

func TestCreateNetworkLabels(t *testing.T) {
	if helpers.SkipIntegrationTests(t, "docker", "info") {
		return
	}

	manager := newDefaultManager()
	manager.build.Variables = append(manager.build.Variables, common.JobVariable{
		Key:   featureflags.NetworkPerBuild,
		Value: "true",
	})

	client, err := docker.New(docker.Credentials{}, "")
	require.NoError(t, err, "should be able to connect to docker")

	manager.client = client

	ctx := context.Background()

	networkMode, err := manager.Create(ctx, "")
	assert.NoError(t, err)
	assert.Equal(t, container.NetworkMode("runner--project-0-concurrent-0-job-0-network"), networkMode)

	network, err := manager.Inspect(ctx)
	assert.NoError(t, err)
	assert.Equal(t, map[string]string{
		"com.gitlab.gitlab-runner.job.before_sha":  "",
		"com.gitlab.gitlab-runner.job.id":          "0",
		"com.gitlab.gitlab-runner.job.ref":         "",
		"com.gitlab.gitlab-runner.job.sha":         "",
		"com.gitlab.gitlab-runner.pipeline.id":     "",
		"com.gitlab.gitlab-runner.project.id":      "0",
		"com.gitlab.gitlab-runner.runner.id":       "",
		"com.gitlab.gitlab-runner.runner.local_id": "0",
	}, network.Labels)

	err = manager.Cleanup(ctx)
	assert.NoError(t, err)
}
