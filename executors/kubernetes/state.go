package kubernetes

import (
	"encoding/json"
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	api "k8s.io/api/core/v1"
)

type executorStateMetadata struct {
	credentials *api.Secret
	pod         *api.Pod
	services    []api.Service
	Offset      int64
}

func (s *executor) state() *executorStateMetadata {
	return s.Build.Job.ExecutorMetadata.(*executorStateMetadata)
}

func (s *executor) PrepareRestore() error {
	// When loaded from the store this is a map[string]any, we need to convert it
	b, _ := json.Marshal(s.state())
	var meta *executorStateMetadata
	_ = json.Unmarshal(b, &meta)
	s.Build.Job.ExecutorMetadata = meta

	return nil
}

func (s *executor) RunRestore(cmd common.ExecutorCommand) (bool, error) {
	// Job state is only supported for attach strategy
	if s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy) {
		return true, nil
	}

	if s.state.pod != nil {
		return true, nil
	}

	ctx := cmd.Context

	podStatusCh := s.watchPodStatus(ctx, checkExtendedPodStatusNoOp)
	select {
	case err := <-s.listenForCommandExit():
		return false, err
	case err := <-podStatusCh:
		return false, s.handlePodStatusError(err)
	case <-ctx.Done():
		return false, fmt.Errorf("build aborted")
	}

	return true, nil
}
