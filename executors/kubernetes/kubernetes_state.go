package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/retry"
	"golang.org/x/sync/errgroup"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var (
	// Simple metrics for Kubernetes fault tolerance operations
	kubernetesOpsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gitlab_runner_kubernetes_fault_tolerance_operations_total",
			Help: "Total Kubernetes fault tolerance operations by type and result",
		},
		[]string{"operation", "result"},
	)
)

// recordKubernetesOperation records a Kubernetes fault tolerance operation
func recordKubernetesOperation(logger logrus.FieldLogger, operation, result string) {
	counter, err := kubernetesOpsTotal.GetMetricWith(prometheus.Labels{
		"operation": operation,
		"result":    result,
	})
	if err != nil {
		logger.WithError(err).Warning("Failed to record Kubernetes fault tolerance metric")
		return
	}
	counter.Inc()
}

// executorStateMetadata is a struct that holds the metadata of the executor state.
// the struct is transformed through the common.JobStateToEncoded and common.JobStateFromEncoded interfaces
// in order to store less data in the underlying store.
// The struct must be synchronized in a specific manner.
// The only concurrent access happens from the common.StatefulJobManager struct that updates
// the store in the background. For this reason MarshalInto must be synchronized as it can be called
// while the executor is initializing and the state is being updated.
// On the other hand any write access to the field must be synchronized as it can happen
// during the executor's initialization.
// All other read access to the fields in the executor do not need to be synchronized as they happen
// after the executorStateMetadata has already been initialized.
type executorStateMetadata struct {
	sync.Mutex

	pod         *api.Pod
	credentials *api.Secret
	services    []api.Service
	offset      int64
}

func (e *executorStateMetadata) setPod(pod *api.Pod) {
	e.Lock()
	defer e.Unlock()

	if pod != nil {
		logrus.WithFields(logrus.Fields{
			"pod_name":        pod.Name,
			"namespace":       pod.Namespace,
			"fault_tolerance": true,
			"component":       "kubernetes_executor",
			"operation":       "set_pod",
		}).Debug("Setting pod in executor state for fault tolerance")
	} else {
		logrus.WithFields(logrus.Fields{
			"fault_tolerance": true,
			"component":       "kubernetes_executor",
			"operation":       "clear_pod",
		}).Debug("Clearing pod from executor state")
	}

	e.pod = pod
}

func (e *executorStateMetadata) setCredentials(credentials *api.Secret) {
	e.Lock()
	defer e.Unlock()

	if credentials != nil {
		logrus.WithFields(logrus.Fields{
			"secret_name": credentials.Name,
			"namespace":   credentials.Namespace,
		}).Debug("Setting credentials secret in executor state")
	} else {
		logrus.Debug("Clearing credentials from executor state")
	}

	e.credentials = credentials
}

func (e *executorStateMetadata) setServices(services []api.Service) {
	e.Lock()
	defer e.Unlock()

	serviceNames := make([]string, len(services))
	for i, svc := range services {
		serviceNames[i] = svc.Name
	}

	logrus.WithFields(logrus.Fields{
		"service_count": len(services),
		"service_names": serviceNames,
	}).Debug("Setting services in executor state")

	e.services = services
}

func (e *executorStateMetadata) setOffset(offset int64) {
	e.Lock()
	defer e.Unlock()

	previousOffset := e.offset
	offsetDiff := offset - previousOffset

	logrus.WithFields(logrus.Fields{
		"previous_offset": previousOffset,
		"new_offset":      offset,
		"offset_diff":     offsetDiff,
		"fault_tolerance": true,
		"component":       "kubernetes_executor",
		"operation":       "set_log_offset",
	}).Debug("Setting log offset in executor state")

	// Log large offset jumps that might indicate missing data
	if previousOffset > 0 && offsetDiff > 2000 {
		logrus.WithFields(logrus.Fields{
			"previous_offset":   previousOffset,
			"new_offset":        offset,
			"offset_jump_size":  offsetDiff,
			"fault_tolerance":   true,
			"component":         "kubernetes_executor",
		}).Warning("Large offset jump detected in executor state - potential data gap")
	}

	e.offset = offset
}

var _ common.JobStateToEncoded[any] = (*executorStateMetadata)(nil)

type encodedExecutorStateMetadata struct {
	Pod         string
	Credentials string
	Services    []string
	Namespace   string
	Offset      int64
}

var _ common.JobStateFromEncoded[any] = (*encodedExecutorStateMetadata)(nil)

func init() {
	common.RegisterJobState(&encodedExecutorStateMetadata{})
}

func (e *executorStateMetadata) ToEncoded() (any, error) {
	if e == nil {
		return nil, nil
	}

	e.Lock()
	defer e.Unlock()

	if e.pod == nil {
		logrus.Debug("No pod to encode in executor state")
		return nil, nil
	}

	serviceNames := make([]string, len(e.services))
	for i, svc := range e.services {
		serviceNames[i] = svc.Name
	}

	var credentialsName string
	if e.credentials != nil {
		credentialsName = e.credentials.Name
	}

	logrus.WithFields(logrus.Fields{
		"pod_name":         e.pod.Name,
		"namespace":        e.pod.Namespace,
		"credentials_name": credentialsName,
		"service_names":    serviceNames,
		"service_count":    len(e.services),
		"log_offset":       e.offset,
	}).Debug("Encoding executor state for persistence - full state")

	return &encodedExecutorStateMetadata{
		Pod:         e.pod.Name,
		Credentials: credentialsName,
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

func (from *encodedExecutorStateMetadata) FromEncoded() (any, error) {
	if from == nil {
		return nil, nil
	}

	logrus.WithFields(logrus.Fields{
		"pod_name":         from.Pod,
		"namespace":        from.Namespace,
		"credentials_name": from.Credentials,
		"service_names":    from.Services,
		"service_count":    len(from.Services),
		"log_offset":       from.Offset,
	}).Debug("Decoding executor state from persistence - full state")

	into := &executorStateMetadata{}

	into.pod = &api.Pod{}
	into.pod.Name = from.Pod
	into.pod.Namespace = from.Namespace

	if from.Credentials != "" {
		into.credentials = &api.Secret{}
		into.credentials.Name = from.Credentials
		into.credentials.Namespace = from.Namespace
	}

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

func (s *executor) canRestore() bool {
	return !s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy)
}

func (s *executor) restore(ctx context.Context) error {
	startTime := time.Now()
	if !s.canRestore() {
		return errors.New("cannot restore state: legacy kubernetes execution strategy is enabled")
	}

	logger := s.Build.Log().WithFields(logrus.Fields{
		"job_id":          s.Build.JobResponse.ID,
		"pod_name":        s.state.pod.Name,
		"namespace":       s.state.pod.Namespace,
		"log_offset":      s.state.offset,
		"fault_tolerance": true,
		"component":       "kubernetes_executor",
		"operation":       "restore_state",
	})

	logger.Info("Starting restoration of Kubernetes executor state from previous run")
	s.Build.Log().Println("Restoring state from a previous run...")

	var pod *api.Pod
	var credentials *api.Secret
	var services []api.Service

	eg, ctx := errgroup.WithContext(ctx)
	eg.Go(func() error {
		var err error
		logger.WithField("pod_name", s.state.pod.Name).Debug("Attempting to restore pod")
		pod, err = retry.WithValueFn(s, func() (*api.Pod, error) {
			// kubeAPI: pods, get
			return s.kubeClient.CoreV1().
				Pods(s.state.pod.Namespace).
				Get(ctx, s.state.pod.Name, metav1.GetOptions{})
		}).Run()
		if err != nil {
			return fmt.Errorf("failed to restore pod: %w", err)
		}

		logger.WithFields(logrus.Fields{
			"pod_name":  pod.Name,
			"pod_phase": pod.Status.Phase,
		}).Debug("Successfully restored pod")
		return nil
	})

	eg.Go(func() error {
		if s.state.credentials == nil {
			logger.Debug("No credentials to restore")
			return nil
		}

		var err error
		logger.WithField("secret_name", s.state.credentials.Name).Debug("Attempting to restore credentials")
		credentials, err = retry.WithValueFn(s, func() (*api.Secret, error) {
			// kubeAPI: secrets, get
			return s.kubeClient.CoreV1().
				Secrets(s.state.credentials.Namespace).
				Get(ctx, s.state.credentials.Name, metav1.GetOptions{})
		}).Run()
		if err != nil {
			return fmt.Errorf("failed to restore credentials: %w", err)
		}

		logger.WithField("secret_name", credentials.Name).Debug("Successfully restored credentials")
		return nil
	})

	eg.Go(func() error {
		services = make([]api.Service, len(s.state.services))
		logger.WithField("service_count", len(s.state.services)).Debug("Attempting to restore services")

		for i, service := range s.state.services {
			logger.WithField("service_name", service.Name).Debug("Restoring service")
			srv, err := retry.WithValueFn(s, func() (*api.Service, error) {
				// kubeAPI: services, get
				return s.kubeClient.CoreV1().
					Services(service.Namespace).
					Get(ctx, service.Name, metav1.GetOptions{})
			}).Run()
			if err != nil {
				return fmt.Errorf("failed to restore service %s: %w", service.Name, err)
			}

			services[i] = *srv
			logger.WithField("service_name", srv.Name).Debug("Successfully restored service")
		}

		return nil
	})

	if err := eg.Wait(); err != nil {
		logger.WithError(err).WithField("duration_ms", time.Since(startTime).Milliseconds()).Error("Failed to restore Kubernetes executor state")

		// Record failure metric
		recordKubernetesOperation(logger, "restore", "failure")

		return err
	}

	s.state.setPod(pod)
	s.state.setCredentials(credentials)
	s.state.setServices(services)

	restoreDuration := time.Since(startTime)
	logger.WithFields(logrus.Fields{
		"pod_status":      pod.Status.Phase,
		"has_credentials": credentials != nil,
		"services_count":  len(services),
		"duration_ms":     restoreDuration.Milliseconds(),
	}).Info("Successfully restored all Kubernetes resources")

	// Record success metric
	recordKubernetesOperation(logger, "restore", "success")

	logger.WithFields(logrus.Fields{
		"resource_type": "pod",
		"resource_name": pod.Name,
	}).Debug("Restored pod successfully")

	if credentials != nil {
		logger.WithFields(logrus.Fields{
			"resource_type": "credentials",
			"resource_name": credentials.Name,
		}).Debug("Restored credentials successfully")
	}

	for _, service := range services {
		logger.WithFields(logrus.Fields{
			"resource_type": "service",
			"resource_name": service.Name,
		}).Debug("Restored service successfully")
	}

	return nil
}

func (s *executor) Resume(ctx context.Context) error {
	logger := s.Build.Log().WithFields(logrus.Fields{
		"job_id":          s.Build.JobResponse.ID,
		"executor":        "kubernetes",
		"fault_tolerance": true,
		"component":       "kubernetes_executor",
		"operation":       "resume",
	})

	logger.Info("Starting Kubernetes executor resume operation")

	if err := s.restore(ctx); err != nil {
		logger.WithError(err).Error("Failed to restore Kubernetes executor state")
		return err
	}

	logger.WithField("log_offset", s.state.offset).Info("Initializing log processing from saved offset")
	s.initializeLogsProcessing(ctx)

	logger.Info("Starting pod status monitoring for resumed job")
	podStatusCh := s.watchPodStatus(ctx, &podContainerStatusChecker{})

	select {
	case err := <-s.listenForCommandExit():
		logger.WithError(err).Info("Command exited during resume")
		return err
	case err := <-podStatusCh:
		logger.WithError(err).Info("Pod status changed during resume")
		return s.handlePodStatusError(err)
	case <-ctx.Done():
		logger.WithError(ctx.Err()).Info("Context cancelled during resume")
		return fmt.Errorf("build aborted: %w", ctx.Err())
	}
}
