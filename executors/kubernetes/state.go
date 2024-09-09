package kubernetes

import (
	"bytes"
	"context"
	"encoding/gob"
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
	Pod         *api.Pod      `json:"pod"`
	Credentials *api.Secret   `json:"credentials"`
	Services    []api.Service `json:"services"`
	Offset      int64         `json:"offset"`
}

type encodedExecutorStateMetadata struct {
	Pod         string
	Credentials string
	Services    []string
	Namespace   string
	Offset      int64
}

// GobEncode will strip any extra fields from the api objects. We shouldn't store the entire object
// but instead fetch a fresh one on Resume
func (e *executorStateMetadata) GobEncode() ([]byte, error) {
	if e.Pod == nil {
		return nil, nil
	}

	obj := encodedExecutorStateMetadata{
		Pod:         e.Pod.Name,
		Credentials: e.Credentials.Name,
		Services: func() []string {
			services := make([]string, len(e.Services))
			for i, service := range e.Services {
				services[i] = service.Name
			}

			return services
		}(),
		Offset:    e.Offset,
		Namespace: e.Pod.Namespace,
	}

	var buf bytes.Buffer
	err := gob.NewEncoder(&buf).Encode(&obj)
	return buf.Bytes(), err
}

func (e *executorStateMetadata) GobDecode(data []byte) error {
	var obj encodedExecutorStateMetadata
	err := gob.NewDecoder(bytes.NewReader(data)).Decode(&obj)
	if err != nil {
		return err
	}

	e.Pod = &api.Pod{}
	e.Pod.Name = obj.Pod
	e.Pod.Namespace = obj.Namespace

	e.Credentials = &api.Secret{}
	e.Credentials.Name = obj.Credentials
	e.Credentials.Namespace = obj.Namespace

	e.Services = make([]api.Service, len(obj.Services))
	for i, service := range obj.Services {
		e.Services[i] = api.Service{}
		e.Services[i].Name = service
		e.Services[i].Namespace = obj.Namespace
	}

	e.Offset = obj.Offset

	return nil
}

func (s *executor) GetState() any {
	return s.state
}

func (s *executor) SetState(state any) bool {
	m, ok := state.(*executorStateMetadata)
	if ok {
		s.state = m
	}

	return ok
}

func (s *executor) canRestore() error {
	if s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy) {
		return errors.New("cannot restore state with legacy kubernetes execution strategy")
	}

	return nil
}

func (s *executor) restore(ctx context.Context) error {
	if err := s.canRestore(); err != nil {
		return err
	}

	s.Build.Log().Println("Restoring state from a previous run...")

	var err error
	s.state.Pod, err = retry.WithValueFn(s, func() (*api.Pod, error) {
		// kubeAPI: pods, get
		return s.kubeClient.CoreV1().
			Pods(s.state.Pod.Namespace).
			Get(ctx, s.state.Pod.Name, metav1.GetOptions{})
	}).Run()
	if err != nil {
		return fmt.Errorf("failed to restore pod: %w", err)
	}

	s.state.Credentials, err = retry.WithValueFn(s, func() (*api.Secret, error) {
		// kubeAPI: secrets, get
		return s.kubeClient.CoreV1().
			Secrets(s.state.Credentials.Namespace).
			Get(ctx, s.state.Credentials.Name, metav1.GetOptions{})
	}).Run()
	if err != nil {
		return fmt.Errorf("failed to restore credentials: %w", err)
	}

	for i, service := range s.state.Services {
		srv, err := retry.WithValueFn(s, func() (*api.Service, error) {
			// kubeAPI: services, get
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

	if err := s.restore(ctx); err != nil {
		return err
	}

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
