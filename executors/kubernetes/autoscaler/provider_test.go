//go:build !integration

package autoscaler

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	restclient "k8s.io/client-go/rest"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type mockExecutorProvider struct {
	mock.Mock
}

func (m *mockExecutorProvider) CanCreate() bool {
	return true
}

func (m *mockExecutorProvider) Create() common.Executor {
	return nil
}

func (m *mockExecutorProvider) Acquire(config *common.RunnerConfig) (common.ExecutorData, error) {
	args := m.Called(config)
	return args.Get(0), args.Error(1)
}

func (m *mockExecutorProvider) Release(config *common.RunnerConfig, data common.ExecutorData) {
	m.Called(config, data)
}

func (m *mockExecutorProvider) GetFeatures(features *common.FeaturesInfo) error {
	return nil
}

func (m *mockExecutorProvider) GetConfigInfo(input *common.RunnerConfig, output *common.ConfigInfo) {}

func (m *mockExecutorProvider) GetDefaultShell() string {
	return "bash"
}

func TestProvider_Acquire_NoAutoscalerConfig(t *testing.T) {
	mockProvider := &mockExecutorProvider{}
	mockProvider.On("Acquire", mock.Anything).Return(nil, nil)

	provider := NewProvider(mockProvider)

	config := &common.RunnerConfig{
		RunnerCredentials: common.RunnerCredentials{
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{
				Namespace: "default",
			},
		},
	}

	_, err := provider.Acquire(config)
	require.NoError(t, err)

	// No scaler should be created
	provider.mu.Lock()
	assert.Empty(t, provider.scalers)
	provider.mu.Unlock()

	mockProvider.AssertExpectations(t)
}

func TestProvider_Acquire_NoPolicy(t *testing.T) {
	mockProvider := &mockExecutorProvider{}
	mockProvider.On("Acquire", mock.Anything).Return(nil, nil)

	provider := NewProvider(mockProvider)

	config := &common.RunnerConfig{
		RunnerCredentials: common.RunnerCredentials{
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{
				Namespace: "default",
				Autoscaler: &common.KubernetesAutoscalerConfig{
					Policy: nil, // no policies
				},
			},
		},
	}

	_, err := provider.Acquire(config)
	require.NoError(t, err)

	provider.mu.Lock()
	assert.Empty(t, provider.scalers)
	provider.mu.Unlock()

	mockProvider.AssertExpectations(t)
}

func TestProvider_Acquire_WithPolicy(t *testing.T) {
	mockProvider := &mockExecutorProvider{}
	mockProvider.On("Acquire", mock.Anything).Return(nil, nil)

	p := NewProvider(mockProvider)
	p.newKubeClient = func(*restclient.Config) (kubernetes.Interface, error) {
		return fake.NewClientset(), nil
	}
	p.getKubeConfig = func(*common.KubernetesConfig) (*restclient.Config, error) {
		return &restclient.Config{}, nil
	}

	config := &common.RunnerConfig{
		RunnerCredentials: common.RunnerCredentials{
			Token: "test-token",
		},
		RunnerSettings: common.RunnerSettings{
			Kubernetes: &common.KubernetesConfig{
				Namespace: "default",
				Autoscaler: &common.KubernetesAutoscalerConfig{
					Policy: []common.AutoscalerPolicyConfig{
						{
							IdleCount: 2,
							Periods:   []string{"* * * * *"},
						},
					},
				},
			},
		},
		ConfigLoadedAt: time.Now(),
	}

	_, err := p.Acquire(config)
	require.NoError(t, err)

	// Scaler should be created
	p.mu.Lock()
	assert.Len(t, p.scalers, 1)
	p.mu.Unlock()

	mockProvider.AssertExpectations(t)
}
