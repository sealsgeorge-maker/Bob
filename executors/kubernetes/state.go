package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/retry"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type executorStateMetadata struct {
	mu sync.Mutex

	pod         *api.Pod
	credentials *api.Secret
	services    []api.Service
	offset      int64
}

var _ common.JobMarshalInto[any] = &executorStateMetadata{}

type encodedExecutorStateMetadata struct {
	Pod         string
	Credentials string
	Services    []string
	Namespace   string
	Offset      int64
}

var _ common.JobUnmarshalInto[any] = &encodedExecutorStateMetadata{}

func (e *executorStateMetadata) MarshalInto() (any, error) {
	if e == nil {
		return nil, nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.pod == nil {
		return nil, nil
	}

	return &encodedExecutorStateMetadata{
		Pod:         e.pod.Name,
		Credentials: e.credentials.Name,
		Services: func() []string {
			services := make([]string, len(e.services))
			for i, service := range e.services {
				services[i] = service.Name
			}

			return services
		}(),
		Offset:    e.offset,
		Namespace: e.pod.Namespace,
	}, nil
}

func (from *encodedExecutorStateMetadata) UnmarshalInto() (any, error) {
	if from == nil {
		return nil, nil
	}

	into := &executorStateMetadata{}

	into.pod = &api.Pod{}
	into.pod.Name = from.Pod
	into.pod.Namespace = from.Namespace

	into.credentials = &api.Secret{}
	into.credentials.Name = from.Credentials
	into.credentials.Namespace = from.Namespace

	into.services = make([]api.Service, len(from.Services))
	for i, service := range from.Services {
		into.services[i] = api.Service{}
		into.services[i].Name = service
		into.services[i].Namespace = from.Namespace
	}

	into.offset = from.Offset
	return into, nil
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
	s.state.pod, err = retry.WithValueFn(s, func() (*api.Pod, error) {
		// kubeAPI: pods, get
		return s.kubeClient.CoreV1().
			Pods(s.state.pod.Namespace).
			Get(ctx, s.state.pod.Name, metav1.GetOptions{})
	}).Run()
	if err != nil {
		return fmt.Errorf("failed to restore pod: %w", err)
	}

	s.state.credentials, err = retry.WithValueFn(s, func() (*api.Secret, error) {
		// kubeAPI: secrets, get
		return s.kubeClient.CoreV1().
			Secrets(s.state.credentials.Namespace).
			Get(ctx, s.state.credentials.Name, metav1.GetOptions{})
	}).Run()
	if err != nil {
		return fmt.Errorf("failed to restore credentials: %w", err)
	}

	for i, service := range s.state.services {
		srv, err := retry.WithValueFn(s, func() (*api.Service, error) {
			// kubeAPI: services, get
			return s.kubeClient.CoreV1().
				Services(service.Namespace).
				Get(ctx, service.Name, metav1.GetOptions{})
		}).Run()
		if err != nil {
			return fmt.Errorf("failed to restore service: %w", err)
		}

		s.state.services[i] = *srv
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
