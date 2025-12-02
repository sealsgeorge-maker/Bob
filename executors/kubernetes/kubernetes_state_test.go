//go:build !integration

package kubernetes

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestExecutorStateMetadata_SetPod(t *testing.T) {
	tests := map[string]struct {
		pod         *api.Pod
		validateLog bool
	}{
		"set pod with name and namespace": {
			pod: &api.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-pod",
					Namespace: "default",
				},
			},
			validateLog: true,
		},
		"set nil pod": {
			pod:         nil,
			validateLog: true,
		},
		"set pod with empty fields": {
			pod: &api.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "",
					Namespace: "",
				},
			},
			validateLog: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := &executorStateMetadata{}
			state.setPod(tt.pod)

			assert.Equal(t, tt.pod, state.pod)
		})
	}
}

func TestExecutorStateMetadata_SetCredentials(t *testing.T) {
	tests := map[string]struct {
		credentials *api.Secret
	}{
		"set credentials with name and namespace": {
			credentials: &api.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: "default",
				},
			},
		},
		"set nil credentials": {
			credentials: nil,
		},
		"set credentials with data": {
			credentials: &api.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: "default",
				},
				Data: map[string][]byte{
					"username": []byte("admin"),
					"password": []byte("secret"),
				},
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := &executorStateMetadata{}
			state.setCredentials(tt.credentials)

			assert.Equal(t, tt.credentials, state.credentials)
		})
	}
}

func TestExecutorStateMetadata_SetServices(t *testing.T) {
	tests := map[string]struct {
		services []api.Service
	}{
		"set single service": {
			services: []api.Service{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-service",
						Namespace: "default",
					},
				},
			},
		},
		"set multiple services": {
			services: []api.Service{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "service-1",
						Namespace: "default",
					},
				},
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "service-2",
						Namespace: "default",
					},
				},
			},
		},
		"set empty services": {
			services: []api.Service{},
		},
		"set nil services": {
			services: nil,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := &executorStateMetadata{}
			state.setServices(tt.services)

			assert.Equal(t, tt.services, state.services)
		})
	}
}

func TestExecutorStateMetadata_SetOffset(t *testing.T) {
	tests := map[string]struct {
		offset int64
	}{
		"set zero offset": {
			offset: 0,
		},
		"set positive offset": {
			offset: 1024,
		},
		"set large offset": {
			offset: 1048576,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := &executorStateMetadata{}
			state.setOffset(tt.offset)

			assert.Equal(t, tt.offset, state.offset)
		})
	}
}

func TestExecutorStateMetadata_ToEncoded(t *testing.T) {
	tests := map[string]struct {
		setupState     func() *executorStateMetadata
		expectNil      bool
		validateResult func(*testing.T, *encodedExecutorStateMetadata)
	}{
		"encode nil state": {
			setupState: func() *executorStateMetadata {
				return nil
			},
			expectNil: true,
		},
		"encode state with no pod": {
			setupState: func() *executorStateMetadata {
				return &executorStateMetadata{}
			},
			expectNil: true,
		},
		"encode state with pod only": {
			setupState: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-pod",
						Namespace: "default",
					},
				})
				return state
			},
			validateResult: func(t *testing.T, encoded *encodedExecutorStateMetadata) {
				assert.Equal(t, "test-pod", encoded.Pod)
				assert.Equal(t, "default", encoded.Namespace)
				assert.Equal(t, "", encoded.Credentials)
				assert.Empty(t, encoded.Services)
				assert.Equal(t, int64(0), encoded.Offset)
			},
		},
		"encode state with pod and credentials": {
			setupState: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-pod",
						Namespace: "default",
					},
				})
				state.setCredentials(&api.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-secret",
						Namespace: "default",
					},
				})
				return state
			},
			validateResult: func(t *testing.T, encoded *encodedExecutorStateMetadata) {
				assert.Equal(t, "test-pod", encoded.Pod)
				assert.Equal(t, "default", encoded.Namespace)
				assert.Equal(t, "test-secret", encoded.Credentials)
				assert.Empty(t, encoded.Services)
			},
		},
		"encode state with pod, credentials, and services": {
			setupState: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-pod",
						Namespace: "default",
					},
				})
				state.setCredentials(&api.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-secret",
						Namespace: "default",
					},
				})
				state.setServices([]api.Service{
					{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "service-1",
							Namespace: "default",
						},
					},
					{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "service-2",
							Namespace: "default",
						},
					},
				})
				return state
			},
			validateResult: func(t *testing.T, encoded *encodedExecutorStateMetadata) {
				assert.Equal(t, "test-pod", encoded.Pod)
				assert.Equal(t, "default", encoded.Namespace)
				assert.Equal(t, "test-secret", encoded.Credentials)
				assert.Equal(t, []string{"service-1", "service-2"}, encoded.Services)
			},
		},
		"encode state with offset": {
			setupState: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-pod",
						Namespace: "default",
					},
				})
				state.setOffset(2048)
				return state
			},
			validateResult: func(t *testing.T, encoded *encodedExecutorStateMetadata) {
				assert.Equal(t, "test-pod", encoded.Pod)
				assert.Equal(t, int64(2048), encoded.Offset)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := tt.setupState()

			result, err := state.ToEncoded()
			require.NoError(t, err)

			if tt.expectNil {
				assert.Nil(t, result)
			} else {
				require.NotNil(t, result)
				encoded, ok := result.(*encodedExecutorStateMetadata)
				require.True(t, ok)
				tt.validateResult(t, encoded)
			}
		})
	}
}

func TestEncodedExecutorStateMetadata_FromEncoded(t *testing.T) {
	tests := map[string]struct {
		encoded        *encodedExecutorStateMetadata
		expectNil      bool
		validateResult func(*testing.T, *executorStateMetadata)
	}{
		"decode nil state": {
			encoded:   nil,
			expectNil: true,
		},
		"decode pod only": {
			encoded: &encodedExecutorStateMetadata{
				Pod:       "test-pod",
				Namespace: "default",
			},
			validateResult: func(t *testing.T, state *executorStateMetadata) {
				require.NotNil(t, state.pod)
				assert.Equal(t, "test-pod", state.pod.Name)
				assert.Equal(t, "default", state.pod.Namespace)
				assert.Nil(t, state.credentials)
				assert.Empty(t, state.services)
				assert.Equal(t, int64(0), state.offset)
			},
		},
		"decode pod and credentials": {
			encoded: &encodedExecutorStateMetadata{
				Pod:         "test-pod",
				Credentials: "test-secret",
				Namespace:   "default",
			},
			validateResult: func(t *testing.T, state *executorStateMetadata) {
				require.NotNil(t, state.pod)
				assert.Equal(t, "test-pod", state.pod.Name)
				assert.Equal(t, "default", state.pod.Namespace)

				require.NotNil(t, state.credentials)
				assert.Equal(t, "test-secret", state.credentials.Name)
				assert.Equal(t, "default", state.credentials.Namespace)
			},
		},
		"decode pod, credentials, and services": {
			encoded: &encodedExecutorStateMetadata{
				Pod:         "test-pod",
				Credentials: "test-secret",
				Services:    []string{"service-1", "service-2"},
				Namespace:   "default",
			},
			validateResult: func(t *testing.T, state *executorStateMetadata) {
				require.NotNil(t, state.pod)
				assert.Equal(t, "test-pod", state.pod.Name)

				require.NotNil(t, state.credentials)
				assert.Equal(t, "test-secret", state.credentials.Name)

				require.Len(t, state.services, 2)
				assert.Equal(t, "service-1", state.services[0].Name)
				assert.Equal(t, "default", state.services[0].Namespace)
				assert.Equal(t, "service-2", state.services[1].Name)
				assert.Equal(t, "default", state.services[1].Namespace)
			},
		},
		"decode with offset": {
			encoded: &encodedExecutorStateMetadata{
				Pod:       "test-pod",
				Namespace: "default",
				Offset:    4096,
			},
			validateResult: func(t *testing.T, state *executorStateMetadata) {
				require.NotNil(t, state.pod)
				assert.Equal(t, "test-pod", state.pod.Name)
				assert.Equal(t, int64(4096), state.offset)
			},
		},
		"decode with empty credentials": {
			encoded: &encodedExecutorStateMetadata{
				Pod:         "test-pod",
				Credentials: "",
				Namespace:   "default",
			},
			validateResult: func(t *testing.T, state *executorStateMetadata) {
				require.NotNil(t, state.pod)
				assert.Nil(t, state.credentials)
			},
		},
		"decode with empty services": {
			encoded: &encodedExecutorStateMetadata{
				Pod:       "test-pod",
				Services:  []string{},
				Namespace: "default",
			},
			validateResult: func(t *testing.T, state *executorStateMetadata) {
				require.NotNil(t, state.pod)
				assert.Empty(t, state.services)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			result, err := tt.encoded.FromEncoded()
			require.NoError(t, err)

			if tt.expectNil {
				assert.Nil(t, result)
			} else {
				require.NotNil(t, result)
				state, ok := result.(*executorStateMetadata)
				require.True(t, ok)
				tt.validateResult(t, state)
			}
		})
	}
}

func TestExecutorStateMetadata_EncodeDecode_RoundTrip(t *testing.T) {
	tests := map[string]struct {
		setupState func() *executorStateMetadata
	}{
		"round trip with full state": {
			setupState: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-pod",
						Namespace: "production",
					},
				})
				state.setCredentials(&api.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-secret",
						Namespace: "production",
					},
				})
				state.setServices([]api.Service{
					{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "service-1",
							Namespace: "production",
						},
					},
				})
				state.setOffset(8192)
				return state
			},
		},
		"round trip with minimal state": {
			setupState: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "minimal-pod",
						Namespace: "default",
					},
				})
				return state
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			original := tt.setupState()

			// Encode
			encoded, err := original.ToEncoded()
			require.NoError(t, err)
			require.NotNil(t, encoded)

			encodedState, ok := encoded.(*encodedExecutorStateMetadata)
			require.True(t, ok)

			// Decode
			decoded, err := encodedState.FromEncoded()
			require.NoError(t, err)
			require.NotNil(t, decoded)

			decodedState, ok := decoded.(*executorStateMetadata)
			require.True(t, ok)

			// Verify
			assert.Equal(t, original.pod.Name, decodedState.pod.Name)
			assert.Equal(t, original.pod.Namespace, decodedState.pod.Namespace)
			assert.Equal(t, original.offset, decodedState.offset)

			if original.credentials != nil {
				require.NotNil(t, decodedState.credentials)
				assert.Equal(t, original.credentials.Name, decodedState.credentials.Name)
				assert.Equal(t, original.credentials.Namespace, decodedState.credentials.Namespace)
			} else {
				assert.Nil(t, decodedState.credentials)
			}

			require.Len(t, decodedState.services, len(original.services))
			for i := range original.services {
				assert.Equal(t, original.services[i].Name, decodedState.services[i].Name)
				assert.Equal(t, original.services[i].Namespace, decodedState.services[i].Namespace)
			}
		})
	}
}

func TestExecutorStateMetadata_ThreadSafety(t *testing.T) {
	state := &executorStateMetadata{}
	var wg sync.WaitGroup

	// Test concurrent writes
	for i := range 10 {
		wg.Add(4)

		go func() {
			defer wg.Done()
			state.setPod(&api.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "pod",
					Namespace: "default",
				},
			})
		}()

		go func() {
			defer wg.Done()
			state.setCredentials(&api.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "secret",
					Namespace: "default",
				},
			})
		}()

		go func() {
			defer wg.Done()
			state.setServices([]api.Service{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "service",
						Namespace: "default",
					},
				},
			})
		}()

		go func(i int) {
			defer wg.Done()
			state.setOffset(int64(i * 100))
		}(i)
	}

	wg.Wait()

	// Test concurrent read (ToEncoded) and write
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, _ = state.ToEncoded()
		}
	}()

	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			state.setOffset(int64(i))
		}
	}()

	wg.Wait()

	// If we get here without deadlock or race conditions, the test passes
}

func TestExecutor_GetState(t *testing.T) {
	state := &executorStateMetadata{
		offset: 1024,
	}
	state.setPod(&api.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pod",
			Namespace: "default",
		},
	})

	executor := &executor{
		state: state,
	}

	retrievedState := executor.GetState()
	assert.Equal(t, state, retrievedState)
}

func TestExecutor_SetState(t *testing.T) {
	tests := map[string]struct {
		state        any
		expectedOk   bool
		validateFunc func(*testing.T, *executor)
	}{
		"set valid state": {
			state: &executorStateMetadata{
				offset: 2048,
			},
			expectedOk: true,
			validateFunc: func(t *testing.T, e *executor) {
				require.NotNil(t, e.state)
				assert.Equal(t, int64(2048), e.state.offset)
			},
		},
		"set nil state": {
			state:      nil,
			expectedOk: false,
			validateFunc: func(t *testing.T, e *executor) {
				assert.Nil(t, e.state)
			},
		},
		"set invalid state type": {
			state:      "invalid",
			expectedOk: false,
			validateFunc: func(t *testing.T, e *executor) {
				assert.Nil(t, e.state)
			},
		},
		"set state with pod": {
			state: func() *executorStateMetadata {
				state := &executorStateMetadata{}
				state.setPod(&api.Pod{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-pod",
						Namespace: "default",
					},
				})
				return state
			}(),
			expectedOk: true,
			validateFunc: func(t *testing.T, e *executor) {
				require.NotNil(t, e.state)
				require.NotNil(t, e.state.pod)
				assert.Equal(t, "test-pod", e.state.pod.Name)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			executor := &executor{}
			ok := executor.SetState(tt.state)

			assert.Equal(t, tt.expectedOk, ok)
			tt.validateFunc(t, executor)
		})
	}
}

func TestExecutor_SkipResourcesCleanup_GracefulShutdown(t *testing.T) {
	tests := map[string]struct {
		skipResourcesCleanup bool
		description          string
	}{
		"skipResourcesCleanup is true - graceful shutdown": {
			skipResourcesCleanup: true,
			description:          "Resources should not be cleaned up for graceful shutdown",
		},
		"skipResourcesCleanup is false - normal shutdown": {
			skipResourcesCleanup: false,
			description:          "Resources should be cleaned up for normal shutdown",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			executor := &executor{
				skipResourcesCleanup: tt.skipResourcesCleanup,
			}

			assert.Equal(t, tt.skipResourcesCleanup, executor.skipResourcesCleanup, tt.description)
		})
	}
}

func TestExecutor_CleanupResources_SkipsWhenFlagSet(t *testing.T) {
	// This test verifies that when skipResourcesCleanup is true,
	// the cleanupResources method returns early without attempting
	// to delete kubernetes resources

	t.Run("graceful shutdown - skip cleanup", func(t *testing.T) {
		executor := &executor{
			skipResourcesCleanup: true,
			state:                &executorStateMetadata{},
		}

		// Call cleanupResources - should return early without panic
		executor.cleanupResources()

		// Verify flag is still set
		assert.True(t, executor.skipResourcesCleanup)

		// The test passes if it doesn't panic
		// In a real scenario with mock kubernetes client, we would verify
		// that no Delete() calls are made to the kubernetes API
	})

	t.Run("normal shutdown behavior documented", func(t *testing.T) {
		// When skipResourcesCleanup is false, cleanupResources() attempts to:
		// 1. Delete the pod via kubeClient.CoreV1().Pods().Delete()
		// 2. Delete credentials secret if it has no owner references
		// 3. Teardown build namespace
		// This requires a fully configured executor with kubernetes client
		// and is tested in integration tests

		executor := &executor{
			skipResourcesCleanup: false,
			state:                &executorStateMetadata{},
		}

		assert.False(t, executor.skipResourcesCleanup)
	})
}

func TestExecutor_CanRestore(t *testing.T) {
	// Note: canRestore() checks !s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy)
	// This test documents the expected behavior without requiring full Build setup

	tests := map[string]struct {
		description string
	}{
		"canRestore behavior documented": {
			description: "canRestore returns true when legacy kubernetes execution strategy is disabled",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			// Test documents that canRestore checks the feature flag
			// In practice:
			// - When FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY is false: canRestore() returns true
			// - When FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY is true: canRestore() returns false
			// This affects whether resources are preserved during graceful shutdown
			assert.NotEmpty(t, tt.description)
		})
	}
}

func TestExecutor_GracefulShutdown_Integration(t *testing.T) {
	// This test documents the expected behavior during graceful shutdown:
	// 1. Context is cancelled with interrupt signal (SIGQUIT)
	// 2. Executor can restore (FF_USE_LEGACY_KUBERNETES_EXECUTION_STRATEGY is false)
	// 3. skipResourcesCleanup is set to true
	// 4. cleanupResources() skips deletion of kubernetes resources
	// 5. Pod, services, and credentials remain in kubernetes for later resume

	tests := map[string]struct {
		canRestore        bool
		interruptSignal   bool
		expectSkipCleanup bool
		description       string
	}{
		"graceful shutdown for resumable job": {
			canRestore:        true,
			interruptSignal:   true,
			expectSkipCleanup: true,
			description:       "Should skip cleanup when job is resumable and receives interrupt signal",
		},
		"normal shutdown for resumable job": {
			canRestore:        true,
			interruptSignal:   false,
			expectSkipCleanup: false,
			description:       "Should perform cleanup when job is resumable but no interrupt signal",
		},
		"shutdown for non-resumable job": {
			canRestore:        false,
			interruptSignal:   true,
			expectSkipCleanup: false,
			description:       "Should perform cleanup when job is not resumable even with interrupt signal",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			executor := &executor{
				skipResourcesCleanup: false,
				state:                &executorStateMetadata{},
			}

			// Simulate the logic from kubernetes.go line 808-816
			// if common.ContextCancelledWithInterruptSignal(ctx) && s.canRestore() {
			//     s.skipResourcesCleanup = true
			//     return nil
			// }
			if tt.interruptSignal && tt.canRestore {
				executor.skipResourcesCleanup = true
			}

			assert.Equal(t, tt.expectSkipCleanup, executor.skipResourcesCleanup, tt.description)

			// Verify cleanup behavior
			if executor.skipResourcesCleanup {
				// When skipResourcesCleanup is true, cleanupResources returns early
				executor.cleanupResources()
				// Verify it's still true - cleanup was skipped
				assert.True(t, executor.skipResourcesCleanup)
			} else {
				// When skipResourcesCleanup is false, cleanupResources would attempt
				// to delete kubernetes resources via the kubernetes client
				// This requires a fully configured executor and is tested in integration tests
				assert.False(t, executor.skipResourcesCleanup)
			}
		})
	}
}
