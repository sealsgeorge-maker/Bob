package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/retry"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type executorStateMetadata struct {
	Credentials *api.Secret   `json:"credentials"`
	Pod         *api.Pod      `json:"pod"`
	Services    []api.Service `json:"services"`
	Offset      int64         `json:"offset"`
}

// MarshalJSON implements the json.Marshaler interface for executorStateMetadata
// We need only the Name and Namespace of the resources as all else will be restored
func (e *executorStateMetadata) MarshalJSON() ([]byte, error) {
	if e.Pod == nil {
		return nil, nil
	}

	obj := executorStateMetadata{}

	obj.Pod = &api.Pod{}
	obj.Pod.Name = e.Pod.Name
	obj.Pod.Namespace = e.Pod.Namespace

	obj.Credentials = &api.Secret{}
	obj.Credentials.Name = e.Credentials.Name
	obj.Credentials.Namespace = e.Credentials.Namespace

	obj.Services = make([]api.Service, len(e.Services))
	for i, service := range e.Services {
		obj.Services[i] = api.Service{}
		obj.Services[i].Name = service.Name
		obj.Services[i].Namespace = service.Namespace
	}

	obj.Offset = e.Offset

	return json.Marshal(obj)
}

func (s *executor) StateMetadata() any {
	return s.state
}

func (s *executor) SetStateMetadata(metadata any) {
	// When loaded from the store this is a map[string]any, we need to convert it
	state, ok := metadata.(*executorStateMetadata)
	if ok {
		s.state = state
		return
	}

	// TODO: Load store metadata better?
	// TODO: this is probably 100% of the cases
	b, _ := json.Marshal(metadata)
	_ = json.Unmarshal(b, &state)
	s.state = state
}

func (s *executor) Restore(ctx context.Context) error {
	s.BuildLogger.Println("Restoring state from a previous run...")

	var err error
	s.state.Pod, err = retry.WithValueFn(s, func() (*api.Pod, error) {
		return s.kubeClient.CoreV1().
			Pods(s.state.Pod.Namespace).
			Get(ctx, s.state.Pod.Name, metav1.GetOptions{})
	}).Run()
	if err != nil {
		return fmt.Errorf("failed to restore pod: %w", err)
	}

	s.state.Credentials, err = retry.WithValueFn(s, func() (*api.Secret, error) {
		return s.kubeClient.CoreV1().
			Secrets(s.state.Credentials.Namespace).
			Get(ctx, s.state.Credentials.Name, metav1.GetOptions{})
	}).Run()
	if err != nil {
		return fmt.Errorf("failed to restore credentials: %w", err)
	}

	for i, service := range s.state.Services {
		srv, err := retry.WithValueFn(s, func() (*api.Service, error) {
			return s.kubeClient.CoreV1().
				Services(service.Namespace).
				Get(ctx, service.Name, metav1.GetOptions{})
		}).Run()
		if err != nil {
			return fmt.Errorf("failed to restore service: %w", err)
		}

		s.state.Services[i] = *srv
	}

	return nil
}

func (s *executor) RunRestore(cmd common.ExecutorCommand) (bool, error) {
	// Job state is only supported for attach strategy
	// TODO: ????
	// The case of executor not supporting state resumal is weird.
	// It should be decided before a job is found to be restored.
	// Maybe the executor provider should be able to decide if it supports state resumal or not?
	// Maybe the configuration should be statically know whether resumal is supported. E.g.
	// If store is configured the provider should check the FF of the k8s executor and do not actions.
	// Usually only implementing the interface would be enough but the k8s executor is weird because of the two
	// execution strategies.!!!!!
	// maybe the solution should be two fold, the state interface can tell whether resumal is supported or not
	// if it's not a job can either be returned to the store or the store can be a noop store in the begining
	// or this isn't a valid case at all. WE can say that changing strategies in between jobs is not supported.
	// This way only the interface can know whether job resumal is supported or not.Or can it?
	if s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy) {
		return true, nil
	}

	ctx := cmd.Context

	s.initializeLogsProcessing(ctx)

	podStatusCh := s.watchPodStatus(ctx, checkExtendedPodStatusNoOp)
	select {
	case err := <-s.listenForCommandExit():
		return false, err
	case err := <-podStatusCh:
		return false, s.handlePodStatusError(err)
	case <-ctx.Done():
		return false, fmt.Errorf("build aborted")
	}
}
