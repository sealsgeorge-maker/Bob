package autoscaler

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
	"gitlab.com/gitlab-org/fleeting/taskscaler"
	"k8s.io/client-go/kubernetes"
	restclient "k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/internal/autoscaler/logger"
)

var (
	_ prometheus.Collector           = &Provider{}
	_ common.ManagedExecutorProvider = &Provider{}
)

// Provider wraps an ExecutorProvider to add pause pod management via taskscaler.
type Provider struct {
	common.ExecutorProvider

	mu      sync.Mutex
	scalers map[string]*runnerScaler

	// For testing
	newKubeClient func(*restclient.Config) (kubernetes.Interface, error)
	getKubeConfig func(*common.KubernetesConfig) (*restclient.Config, error)
	taskscalerNew func(context.Context, provider.InstanceGroup, ...taskscaler.Option) (taskscaler.Taskscaler, error)
}

type runnerScaler struct {
	ts             taskscaler.Taskscaler
	ig             *instanceGroup
	cancel         context.CancelFunc
	configLoadedAt time.Time
}

// NewProvider creates a new provider that wraps the given executor provider
// and adds pause pod management via taskscaler.
func NewProvider(ep common.ExecutorProvider) *Provider {
	return &Provider{
		ExecutorProvider: ep,
		scalers:          make(map[string]*runnerScaler),
		newKubeClient: func(c *restclient.Config) (kubernetes.Interface, error) {
			return kubernetes.NewForConfig(c)
		},
		getKubeConfig: getKubeConfig,
		taskscalerNew: taskscaler.New,
	}
}

// Describe implements prometheus.Collector.
func (p *Provider) Describe(ch chan<- *prometheus.Desc) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, s := range p.scalers {
		if mc, ok := s.ts.MetricsCollector().(prometheus.Collector); ok {
			mc.Describe(ch)
		}
	}
}

// Collect implements prometheus.Collector.
func (p *Provider) Collect(ch chan<- prometheus.Metric) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, s := range p.scalers {
		if mc, ok := s.ts.MetricsCollector().(prometheus.Collector); ok {
			mc.Collect(ch)
		}
	}
}

// Init implements ManagedExecutorProvider.
func (p *Provider) Init() {}

// Shutdown implements ManagedExecutorProvider.
func (p *Provider) Shutdown(ctx context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var wg sync.WaitGroup
	for token, s := range p.scalers {
		wg.Add(1)
		go func(s *runnerScaler) {
			defer wg.Done()
			s.ts.Shutdown(ctx)
			s.cancel()
		}(s)
		delete(p.scalers, token)
	}
	wg.Wait()
}

// Acquire acquires resources and ensures the taskscaler is running.
func (p *Provider) Acquire(config *common.RunnerConfig) (common.ExecutorData, error) {
	if err := p.ensureScaler(config); err != nil {
		logrus.WithError(err).Warn("Failed to start pause pod scaler")
	}

	return p.ExecutorProvider.Acquire(config)
}

// Release releases resources.
func (p *Provider) Release(config *common.RunnerConfig, data common.ExecutorData) {
	p.ExecutorProvider.Release(config, data)
}

func (p *Provider) ensureScaler(config *common.RunnerConfig) error {
	if config.Kubernetes == nil || config.Kubernetes.Autoscaler == nil {
		return nil
	}

	if len(config.Kubernetes.Autoscaler.Policy) == 0 {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	token := config.GetToken()
	existing, exists := p.scalers[token]

	if exists && existing.configLoadedAt.Equal(config.ConfigLoadedAt) {
		return nil
	}

	// Stop existing scaler if config changed
	if exists {
		existing.ts.Shutdown(context.Background())
		existing.cancel()
		delete(p.scalers, token)
	}

	s, err := p.createScaler(config)
	if err != nil {
		return err
	}

	p.scalers[token] = s
	return nil
}

func (p *Provider) createScaler(config *common.RunnerConfig) (*runnerScaler, error) {
	k8sConfig := config.Kubernetes
	autoscalerConfig := k8sConfig.Autoscaler

	kubeConfig, err := p.getKubeConfig(k8sConfig)
	if err != nil {
		return nil, fmt.Errorf("getting kube config: %w", err)
	}

	client, err := p.newKubeClient(kubeConfig)
	if err != nil {
		return nil, fmt.Errorf("creating kube client: %w", err)
	}

	log := logrus.WithFields(logrus.Fields{
		"runner":    config.ShortDescription(),
		"namespace": k8sConfig.Namespace,
	})

	priorityClassName := autoscalerConfig.PausePodPriorityClassName
	if priorityClassName == "" {
		priorityClassName = DefaultPriorityClassName
	}

	ig := NewInstanceGroup(client, InstanceGroupConfig{
		Namespace:          k8sConfig.Namespace,
		RunnerID:           config.ShortDescription(),
		SystemID:           config.GetSystemID(),
		MaxPausePods:       autoscalerConfig.MaxPausePods,
		Image:              autoscalerConfig.PausePodImage,
		PriorityClassName:  priorityClassName,
		ResourceRequests:   BuildResourceRequests(k8sConfig.CPURequest, k8sConfig.MemoryRequest),
		NodeSelector:       k8sConfig.NodeSelector,
		Tolerations:        k8sConfig.GetNodeTolerations(),
		ServiceAccountName: k8sConfig.ServiceAccount,
		RuntimeClassName:   k8sConfig.RuntimeClassName,
	}, log)

	maxInstances := autoscalerConfig.MaxPausePods
	if maxInstances == 0 {
		maxInstances = 1000
	}

	// Build schedules from policy config
	var schedules []taskscaler.Schedule
	for _, pc := range autoscalerConfig.Policy {
		schedules = append(schedules, taskscaler.Schedule{
			Periods:          pc.Periods,
			Timezone:         pc.Timezone,
			IdleCount:        pc.IdleCount,
			IdleTime:         pc.IdleTime,
			ScaleFactor:      pc.ScaleFactor,
			ScaleFactorLimit: pc.ScaleFactorLimit,
		})
	}

	ctx, cancel := context.WithCancel(context.Background())

	initCtx, initCancel := context.WithTimeout(ctx, 1*time.Minute)
	defer initCancel()

	ts, err := p.taskscalerNew(initCtx, ig,
		taskscaler.WithMaxInstances(maxInstances),
		taskscaler.WithCapacityPerInstance(1),
		taskscaler.WithLogger(logger.New(log).Named("taskscaler")),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("creating taskscaler: %w", err)
	}

	if err := ts.ConfigureSchedule(schedules...); err != nil {
		ts.Shutdown(context.Background())
		cancel()
		return nil, fmt.Errorf("configuring schedules: %w", err)
	}

	return &runnerScaler{
		ts:             ts,
		ig:             ig,
		cancel:         cancel,
		configLoadedAt: config.ConfigLoadedAt,
	}, nil
}

func getKubeConfig(k8sConfig *common.KubernetesConfig) (*restclient.Config, error) {
	if k8sConfig.Host != "" {
		return &restclient.Config{
			Host:        k8sConfig.Host,
			BearerToken: k8sConfig.BearerToken,
			TLSClientConfig: restclient.TLSClientConfig{
				CAFile:   k8sConfig.CAFile,
				CertFile: k8sConfig.CertFile,
				KeyFile:  k8sConfig.KeyFile,
			},
		}, nil
	}

	config, err := restclient.InClusterConfig()
	if err != nil {
		return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
			clientcmd.NewDefaultClientConfigLoadingRules(),
			&clientcmd.ConfigOverrides{CurrentContext: k8sConfig.Context},
		).ClientConfig()
	}
	return config, nil
}
