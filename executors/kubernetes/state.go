package kubernetes

import (
	"bytes"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/retry"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func init() {
	gob.Register(&executorStateMetadata{})
}

type executorStateMetadata struct {
	Credentials *api.Secret   `json:"credentials"`
	Pod         *api.Pod      `json:"pod"`
	Services    []api.Service `json:"services"`
	Offset      int64         `json:"offset"`
}

// GobEncode implements the gob.GobEncoder interface for executorStateMetadata
// We need only the Name and Namespace of the resources as all else will be restored
func (e *executorStateMetadata) GobEncode() ([]byte, error) {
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

	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(&obj)
	return buf.Bytes(), err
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

func (s *executor) canRestore() error {
	if s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy) {
		return errors.New("cannot restore state with legacy kubernetes execution strategy")
	}

	return nil
}

func (s *executor) Restore(ctx context.Context) error {
	if err := s.canRestore(); err != nil {
		return err
	}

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

func (s *executor) Resume(cmd common.ExecutorCommand) error {
	ctx := cmd.Context

	s.initializeLogsProcessing(ctx)

	podStatusCh := s.watchPodStatus(ctx, checkExtendedPodStatusNoOp)
	select {
	case err := <-s.listenForCommandExit():
		return err
	case err := <-podStatusCh:
		return s.handlePodStatusError(err)
	case <-ctx.Done():
		return fmt.Errorf("build aborted")
	}
}
