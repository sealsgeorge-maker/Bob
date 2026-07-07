//go:build !integration

package networks

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	mobyclient "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/spec"
	"gitlab.com/gitlab-org/gitlab-runner/executors/docker/internal/labels"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
)

func TestNewDefaultManager(t *testing.T) {
	logger := newMockDebugLogger(t)

	m := NewManager(logger, nil, nil, nil, false)
	assert.IsType(t, &manager{}, m)
}

func newDefaultManager(t *testing.T) *manager {
	b := &common.Build{
		ProjectRunnerID: 0,
		Runner: &common.RunnerConfig{
			RunnerCredentials: common.RunnerCredentials{Token: "test-token"},
		},
		Job: spec.Job{
			JobInfo: spec.JobInfo{
				ProjectID: 0,
			},
		},
	}

	loggerMock := newMockDebugLogger(t)
	loggerMock.On("Debugln", mock.Anything, mock.Anything).Maybe()

	m := &manager{
		logger:  loggerMock,
		build:   b,
		labeler: labels.NewLabeler(b),
	}
	return m
}

func addClient(t *testing.T, manager *manager) *docker.MockClient {
	client := docker.NewMockClient(t)
	manager.client = client

	return client
}

func TestCreateNetwork(t *testing.T) {
	testCases := map[string]struct {
		networkMode         string
		networkPerBuild     string
		buildNetwork        network.Inspect
		enableIPv6          bool
		expectedNetworkMode container.NetworkMode
		expectedErr         error
		clientAssertions    func(*docker.MockClient)
		verifyManager       func(*testing.T, *manager)
	}{
		"network specified": {
			networkMode:         "default",
			expectedNetworkMode: container.NetworkMode("default"),
		},
		"network create per build with network mode": {
			networkMode:         "default",
			networkPerBuild:     "true",
			expectedNetworkMode: container.NetworkMode("default"),
		},
		"network per-build flag off": {
			networkMode:         "",
			networkPerBuild:     "false",
			expectedNetworkMode: container.NetworkMode(""),
		},
		"network create per-build network": {
			networkMode:         "",
			networkPerBuild:     "true",
			expectedNetworkMode: container.NetworkMode("runner-test-toke-0-0-0"),
			clientAssertions: func(mc *docker.MockClient) {
				mc.On(
					"NetworkCreate",
					mock.Anything,
					mock.AnythingOfType("string"),
					mock.AnythingOfType("client.NetworkCreateOptions"),
				).
					Return(mobyclient.NetworkCreateResult{ID: "test-network"}, nil).
					Once()
				mc.On("NetworkInspect", mock.Anything, "test-network").
					Return(network.Inspect{Network: network.Network{
						ID:   "test-network",
						Name: "test-network",
					}}, nil).
					Once()
			},
		},
		"network create per-build network failure": {
			networkMode:         "",
			networkPerBuild:     "true",
			expectedNetworkMode: "",
			expectedErr:         errors.New("test-network failed"),
			clientAssertions: func(mc *docker.MockClient) {
				mc.On(
					"NetworkCreate",
					mock.Anything,
					mock.AnythingOfType("string"),
					mock.AnythingOfType("client.NetworkCreateOptions"),
				).
					Return(mobyclient.NetworkCreateResult{ID: "test-network"}, errors.New("test-network failed")).
					Once()
			},
		},
		"network create per-build inspect failure": {
			networkMode:         "",
			networkPerBuild:     "true",
			expectedNetworkMode: "",
			expectedErr:         errors.New("network-inspect-failed"),
			clientAssertions: func(mc *docker.MockClient) {
				mc.On(
					"NetworkCreate",
					mock.Anything,
					mock.AnythingOfType("string"),
					mock.AnythingOfType("client.NetworkCreateOptions"),
				).
					Return(mobyclient.NetworkCreateResult{ID: "test-network"}, nil).
					Once()
				mc.On(
					"NetworkInspect",
					mock.Anything,
					"test-network",
				).
					Return(network.Inspect{}, errors.New("network-inspect-failed")).
					Once()
			},
			verifyManager: func(t *testing.T, m *manager) {
				assert.True(t, m.perBuild, "perBuild should be true so Cleanup can remove the network")
				assert.Equal(t, "test-network", m.buildNetwork.ID, "buildNetwork.ID should be set for cleanup")
			},
		},
		"networkID already set": {
			networkMode:     "",
			networkPerBuild: "true",
			buildNetwork: network.Inspect{Network: network.Network{
				ID: "some-id",
			}},
			expectedNetworkMode: "",
			expectedErr:         errBuildNetworkExists,
		},
		"IPv6 network created": {
			networkMode:         "",
			networkPerBuild:     "true",
			expectedNetworkMode: container.NetworkMode("runner-test-toke-0-0-0"),
			enableIPv6:          true,
			clientAssertions: func(mc *docker.MockClient) {
				mc.On(
					"NetworkCreate",
					mock.Anything,
					mock.AnythingOfType("string"),
					mock.AnythingOfType("client.NetworkCreateOptions"),
				).
					Return(mobyclient.NetworkCreateResult{ID: "test-network"}, nil).
					Once()
				mc.On("NetworkInspect", mock.Anything, "test-network").
					Return(network.Inspect{Network: network.Network{
						ID:         "test-network",
						Name:       "test-network",
						EnableIPv6: true,
					}}, nil).
					Once()
			},
		},
	}

	for testName, testCase := range testCases {
		t.Run(testName, func(t *testing.T) {
			m := newDefaultManager(t)
			m.build.ID = 0
			m.buildNetwork = testCase.buildNetwork

			client := addClient(t, m)

			m.build.Variables = append(m.build.Variables, spec.Variable{
				Key:   featureflags.NetworkPerBuild,
				Value: testCase.networkPerBuild,
			})

			if testCase.clientAssertions != nil {
				testCase.clientAssertions(client)
			}

			networkMode, err := m.Create(t.Context(), testCase.networkMode, testCase.enableIPv6)

			assert.Equal(t, testCase.expectedNetworkMode, networkMode)
			assert.Equal(t, testCase.expectedErr, err)

			if testCase.verifyManager != nil {
				testCase.verifyManager(t, m)
			}
		})
	}
}

func TestCreateNetworkWithCustomMTU(t *testing.T) {
	testCases := map[string]struct {
		networkPerBuild bool
		mtu             int
		expectedMTU     int
	}{
		"feature-flag is enabled, with mtu": {
			networkPerBuild: true,
			mtu:             1402,
			expectedMTU:     1402,
		},
		"feature-flag is enabled, no mtu": {
			networkPerBuild: true,
		},
		"feature-flag disabled": {
			mtu: 1234,
		},
	}

	for testName, testCase := range testCases {
		t.Run(testName, func(t *testing.T) {
			m := newDefaultManager(t)
			m.build.ID = 0

			client := addClient(t, m)

			m.build.Runner.Docker = &common.DockerConfig{NetworkMTU: testCase.mtu}

			var receivedMTU int

			if testCase.networkPerBuild {
				m.build.Variables = append(m.build.Variables, spec.Variable{
					Key:   featureflags.NetworkPerBuild,
					Value: "true",
				})

				client.On("NetworkCreate", mock.Anything, mock.AnythingOfType("string"), mock.AnythingOfType("client.NetworkCreateOptions")).
					Run(func(args mock.Arguments) {
						arg, ok := args.Get(2).(mobyclient.NetworkCreateOptions)
						require.True(t, ok)

						if testCase.mtu != 0 {
							mtu, ok := arg.Options["com.docker.network.driver.mtu"]
							require.True(t, ok)
							var err error
							receivedMTU, err = strconv.Atoi(mtu)
							assert.NoError(t, err)
						} else {
							_, ok := arg.Options["com.docker.network.driver.mtu"]
							require.False(t, ok)
						}
					}).
					Return(mobyclient.NetworkCreateResult{ID: "test-network"}, nil).
					Once()

				client.On("NetworkInspect", mock.Anything, "test-network").
					Return(network.Inspect{Network: network.Network{
						ID:   "test-network",
						Name: "test-network",
					}}, nil).
					Once()
			}

			_, err := m.Create(t.Context(), "", false)

			assert.Equal(t, testCase.expectedMTU, receivedMTU)
			assert.NoError(t, err)
		})
	}
}

func TestInspectNetwork(t *testing.T) {
	networkName := "test-network"
	testError := errors.New("failure")

	testCases := map[string]struct {
		perBuild         bool
		clientAssertions func(client *docker.MockClient)
		expectedResponse network.Inspect
		expectedErr      error
	}{
		"network per build": {
			perBuild:         false,
			expectedResponse: network.Inspect{},
			expectedErr:      nil,
		},
		"no network per build": {
			perBuild: true,
			clientAssertions: func(m *docker.MockClient) {
				m.On("NetworkInspect", mock.Anything, mock.AnythingOfType("string")).
					Return(network.Inspect{Network: network.Network{
						ID:   networkName,
						Name: networkName,
					}}, nil).
					Once()
			},
			expectedResponse: network.Inspect{Network: network.Network{
				ID:   networkName,
				Name: networkName,
			}},
			expectedErr: nil,
		},
		"network inspect failed": {
			perBuild: true,
			clientAssertions: func(m *docker.MockClient) {
				m.On("NetworkInspect", mock.Anything, mock.AnythingOfType("string")).
					Return(network.Inspect{}, testError)
			},
			expectedErr: testError,
		},
	}

	for testName, testCase := range testCases {
		t.Run(testName, func(t *testing.T) {
			m := newDefaultManager(t)
			m.perBuild = testCase.perBuild
			client := addClient(t, m)

			if testCase.clientAssertions != nil {
				testCase.clientAssertions(client)
			}

			inspectResponse, err := m.Inspect(t.Context())

			assert.Equal(t, testCase.expectedResponse, inspectResponse)
			assert.ErrorIs(t, err, testCase.expectedErr)
		})
	}
}

func TestCleanupNetwork(t *testing.T) {
	testErr := errors.New("test-error")

	testCases := map[string]struct {
		networkMode      string
		networkPerBuild  string
		clientAssertions func(*docker.MockClient)
		expectErr        error
	}{
		"network per-build flag off": {
			networkPerBuild: "false",
		},
		"network per-build flag on with defined network": {
			networkPerBuild: "true",
			networkMode:     "default",
		},
		"cleanup per-build network": {
			networkPerBuild: "true",
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("NetworkRemove", mock.Anything, mock.AnythingOfType("string")).
					Return(nil).
					Once()
			},
		},
		"cleanup per-build error": {
			networkPerBuild: "true",
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("NetworkRemove", mock.Anything, mock.AnythingOfType("string")).
					Return(testErr).
					Once()
			},
			expectErr: testErr,
		},
	}

	for testName, testCase := range testCases {
		t.Run(testName, func(t *testing.T) {
			m := newDefaultManager(t)
			m.build.ID = 0

			client := addClient(t, m)

			m.build.Variables = append(m.build.Variables, spec.Variable{
				Key:   featureflags.NetworkPerBuild,
				Value: testCase.networkPerBuild,
			})

			if testCase.networkPerBuild == "true" {
				if testCase.networkMode == "" {
					m.perBuild = true
				}
			}

			if testCase.clientAssertions != nil {
				testCase.clientAssertions(client)
			}

			err := m.Cleanup(t.Context())
			assert.ErrorIs(t, err, testCase.expectErr)
		})
	}
}

func TestCleanupAfterCreateInspectFailure(t *testing.T) {
	// Simulate: NetworkCreate succeeds, NetworkInspect fails during Create.
	// Cleanup should still remove the network.
	m := newDefaultManager(t)
	m.build.ID = 0

	client := addClient(t, m)

	m.build.Variables = append(m.build.Variables, spec.Variable{
		Key:   featureflags.NetworkPerBuild,
		Value: "true",
	})

	client.On("NetworkCreate", mock.Anything, mock.AnythingOfType("string"), mock.AnythingOfType("client.NetworkCreateOptions")).
		Return(mobyclient.NetworkCreateResult{ID: "leaked-network"}, nil).
		Once()
	client.On("NetworkInspect", mock.Anything, "leaked-network").
		Return(network.Inspect{}, errors.New("inspect failed")).
		Once()

	_, err := m.Create(t.Context(), "", false)
	require.Error(t, err)

	// perBuild and buildNetwork.ID should be set so Cleanup works
	assert.True(t, m.perBuild)
	assert.Equal(t, "leaked-network", m.buildNetwork.ID)

	client.On("NetworkRemove", mock.Anything, "leaked-network").
		Return(nil).
		Once()

	err = m.Cleanup(t.Context())
	assert.NoError(t, err)
}

func TestAdopt_nonPerBuildNetwork(t *testing.T) {
	m := newDefaultManager(t)
	c := addClient(t, m)

	require.NoError(t, m.Adopt(t.Context(), container.NetworkMode(network.NetworkDefault)))
	assert.Equal(t, container.NetworkMode(network.NetworkDefault), m.networkMode)
	assert.False(t, m.perBuild)
	c.AssertNotCalled(t, "NetworkInspect", mock.Anything, mock.Anything)
}

func TestAdopt_perBuildNetwork(t *testing.T) {
	const networkName = "runner-test-toke-0-0-0"
	const networkID = "net-abc"

	m := newDefaultManager(t)
	c := addClient(t, m)

	c.On("NetworkInspect", mock.Anything, networkName).
		Return(network.Inspect{Network: network.Network{ID: networkID, Name: networkName}}, nil).Once()

	require.NoError(t, m.Adopt(t.Context(), container.NetworkMode(networkName)))
	assert.Equal(t, container.NetworkMode(networkName), m.networkMode)
	assert.Equal(t, networkID, m.buildNetwork.ID)
	assert.True(t, m.perBuild)
}

func TestAdopt_networkMissing(t *testing.T) {
	const networkName = "runner-test-toke-0-0-0"

	m := newDefaultManager(t)
	c := addClient(t, m)

	c.On("NetworkInspect", mock.Anything, networkName).
		Return(network.Inspect{}, errdefs.ErrNotFound).Once()

	err := m.Adopt(t.Context(), container.NetworkMode(networkName))
	require.Error(t, err)
	require.EqualError(t, err, "build network runner-test-toke-0-0-0 not found: not found")
}

func TestAdopt_containerNamespaceMode(t *testing.T) {
	m := newDefaultManager(t)
	c := addClient(t, m)

	require.NoError(t, m.Adopt(t.Context(), "container:other-cid"))
	assert.Equal(t, container.NetworkMode("container:other-cid"), m.networkMode)
	assert.False(t, m.perBuild)
	c.AssertNotCalled(t, "NetworkInspect", mock.Anything, mock.Anything)
}

func TestCleanup_StopsGC(t *testing.T) {
	enableNetworkPerBuild := spec.Variable{Key: featureflags.NetworkPerBuild, Value: "true"}

	// The GC shares the build's docker connection, which is torn down right after
	// Cleanup, so it must always be stopped regardless of whether NetworkRemove
	// succeeds — otherwise it would keep hitting a dead connection.
	testCases := map[string]struct {
		removeErr error
		wantErr   bool
	}{
		"GC stopped after successful cleanup": {removeErr: nil, wantErr: false},
		"GC stopped even when cleanup fails":  {removeErr: errors.New("connection refused"), wantErr: true},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			m := newDefaultManager(t)
			m.build.Variables = append(m.build.Variables, enableNetworkPerBuild)
			m.perBuild = true
			gcCtx, gcCancel := context.WithCancel(t.Context())
			m.gc = &GC{cancel: gcCancel}

			c := addClient(t, m)
			c.On("NetworkRemove", mock.Anything, mock.Anything).Return(tc.removeErr).Once()

			err := m.Cleanup(t.Context())
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.ErrorIs(t, gcCtx.Err(), context.Canceled, "GC must be stopped after Cleanup")
		})
	}
}

func TestClose_IsIdempotent(t *testing.T) {
	m := newDefaultManager(t)
	gcCtx, gcCancel := context.WithCancel(t.Context())
	m.gc = &GC{cancel: gcCancel}

	// Multiple calls, including from Cleanup, must not panic.
	m.Close()
	m.Close()
	assert.ErrorIs(t, gcCtx.Err(), context.Canceled)
}

func TestClose_NilGCDoesNotPanic(t *testing.T) {
	m := newDefaultManager(t) // gc is nil (per-job GC disabled)
	assert.NotPanics(t, m.Close)
}

func TestRemoveStoppedContainers(t *testing.T) {
	// The moby client's connection-failed error type is unexported with no
	// exported constructor, so a sentinel error stands in and isErrConnectionFailed
	// is overridden to recognise it for the duration of this test.
	connErr := errors.New("connection failed")
	original := isErrConnectionFailed
	isErrConnectionFailed = func(err error) bool { return errors.Is(err, connErr) }
	t.Cleanup(func() { isErrConnectionFailed = original })

	stoppedState := &container.State{Running: false}
	runningState := &container.State{Running: true}

	testCases := map[string]struct {
		containers       map[string]network.EndpointResource
		clientAssertions func(*docker.MockClient)
		want             bool
	}{
		"all stopped — containers removed, returns true": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{State: stoppedState}, nil).Once()
				mc.On("ContainerRemove", mock.Anything, "c1", mobyclient.ContainerRemoveOptions{}).
					Return(nil).Once()
			},
			want: true,
		},
		"one running — returns false without removing": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{State: runningState}, nil).Once()
			},
			want: false,
		},
		"inspect connection error — returns false": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{}, connErr).Once()
			},
			want: false,
		},
		"container already gone on inspect — treated as cleared": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{}, errdefs.ErrNotFound).Once()
				// No ContainerRemove expected — already gone
			},
			want: true,
		},
		"nil ContainerJSONBase — treated as stopped": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{}, nil).Once() // ContainerJSONBase is nil
				mc.On("ContainerRemove", mock.Anything, "c1", mobyclient.ContainerRemoveOptions{}).
					Return(nil).Once()
			},
			want: true,
		},
		"remove fails — returns false": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{State: stoppedState}, nil).Once()
				mc.On("ContainerRemove", mock.Anything, "c1", mobyclient.ContainerRemoveOptions{}).
					Return(errors.New("remove failed")).Once()
			},
			want: false,
		},
		"remove connection error — returns false": {
			containers: map[string]network.EndpointResource{"c1": {}},
			clientAssertions: func(mc *docker.MockClient) {
				mc.On("ContainerInspect", mock.Anything, "c1").
					Return(container.InspectResponse{State: stoppedState}, nil).Once()
				mc.On("ContainerRemove", mock.Anything, "c1", mobyclient.ContainerRemoveOptions{}).
					Return(connErr).Once()
			},
			want: false,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			c := docker.NewMockClient(t)
			if tc.clientAssertions != nil {
				tc.clientAssertions(c)
			}
			g := newTestGC(c)

			netInspect := network.Inspect{
				Network:    network.Network{ID: "net-test"},
				Containers: tc.containers,
			}
			got := g.removeStoppedContainers(t.Context(), "net-test", netInspect)
			assert.Equal(t, tc.want, got)
		})
	}
}

// newTestGC returns a GC wired to the given client with the default timings.
func newTestGC(c docker.Client) *GC {
	return NewGC(c, defaultGCGracePeriod, defaultGCInterval)
}

func TestPruneOrphanedNetworks_StoppedContainers(t *testing.T) {
	const netID = "net-abc"
	const containerID = "ctr-abc"

	oldNetwork := network.Inspect{
		Network: network.Network{
			ID:      netID,
			Name:    "test-net",
			Created: time.Now().Add(-5 * time.Minute),
		},
		Containers: map[string]network.EndpointResource{
			containerID: {},
		},
	}

	t.Run("stopped containers removed and network pruned", func(t *testing.T) {
		c := docker.NewMockClient(t)

		c.On("NetworkList", mock.Anything, mock.Anything).
			Return([]network.Summary{{Network: network.Network{ID: netID}}}, nil).Once()
		c.On("NetworkInspect", mock.Anything, netID).
			Return(oldNetwork, nil).Once()
		c.On("ContainerInspect", mock.Anything, containerID).
			Return(container.InspectResponse{State: &container.State{Running: false}}, nil).Once()
		c.On("ContainerRemove", mock.Anything, containerID, mobyclient.ContainerRemoveOptions{}).
			Return(nil).Once()
		c.On("NetworkRemove", mock.Anything, netID).
			Return(nil).Once()

		newTestGC(c).pruneOrphanedNetworks(t.Context())
	})

	t.Run("network within grace period is skipped even with stopped containers", func(t *testing.T) {
		c := docker.NewMockClient(t)

		freshNetwork := network.Inspect{
			Network: network.Network{
				ID:      netID,
				Created: time.Now(), // within grace period
			},
			Containers: map[string]network.EndpointResource{
				containerID: {},
			},
		}

		c.On("NetworkList", mock.Anything, mock.Anything).
			Return([]network.Summary{{Network: network.Network{ID: netID}}}, nil).Once()
		c.On("NetworkInspect", mock.Anything, netID).
			Return(freshNetwork, nil).Once()

		newTestGC(c).pruneOrphanedNetworks(t.Context())
		c.AssertNotCalled(t, "ContainerInspect", mock.Anything, mock.Anything)
		c.AssertNotCalled(t, "NetworkRemove", mock.Anything, mock.Anything)
	})

	t.Run("running container prevents network removal", func(t *testing.T) {
		c := docker.NewMockClient(t)

		c.On("NetworkList", mock.Anything, mock.Anything).
			Return([]network.Summary{{Network: network.Network{ID: netID}}}, nil).Once()
		c.On("NetworkInspect", mock.Anything, netID).
			Return(oldNetwork, nil).Once()
		c.On("ContainerInspect", mock.Anything, containerID).
			Return(container.InspectResponse{State: &container.State{Running: true}}, nil).Once()

		newTestGC(c).pruneOrphanedNetworks(t.Context())
		c.AssertNotCalled(t, "NetworkRemove", mock.Anything, mock.Anything)
	})
}
