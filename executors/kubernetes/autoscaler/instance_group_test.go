//go:build !integration

package autoscaler

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	api "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
)

func newTestInstanceGroup(t *testing.T, client *fake.Clientset, config InstanceGroupConfig) *instanceGroup {
	t.Helper()
	log := logrus.NewEntry(logrus.New())
	return NewInstanceGroup(client, config, log)
}

func TestInstanceGroup_Init(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	info, err := ig.Init(t.Context(), nil, provider.Settings{})
	require.NoError(t, err)
	assert.Equal(t, "kubernetes-pause/default/test-runner", info.ID)
	assert.Equal(t, 1000, info.MaxSize) // default

	// PriorityClass should be created
	_, err = client.SchedulingV1().PriorityClasses().Get(t.Context(), DefaultPriorityClassName, metav1.GetOptions{})
	require.NoError(t, err)
}

func TestInstanceGroup_Init_MaxSize(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace:    "default",
		RunnerID:     "test-runner",
		SystemID:     "s_testsystem",
		MaxPausePods: 50,
	})

	info, err := ig.Init(t.Context(), nil, provider.Settings{})
	require.NoError(t, err)
	assert.Equal(t, 50, info.MaxSize)
}

func TestInstanceGroup_DeploymentName(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "Wg8IWvTxZ",
		SystemID:  "s_testsystem",
	})

	assert.Equal(t, "runner-pause-wg8iwvtxz-stestsystem", ig.deploymentName())
}

func TestInstanceGroup_BuildDeployment(t *testing.T) {
	client := fake.NewClientset()
	runtimeClass := "gvisor"
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace:          "test-ns",
		RunnerID:           "runner-123",
		SystemID:           "s_testsystem",
		PriorityClassName:  "low-priority",
		Image:              "custom-registry/pause:latest",
		RuntimeClassName:   &runtimeClass,
		ServiceAccountName: "runner-sa",
		NodeSelector:       map[string]string{"node-type": "runner"},
		Tolerations: []api.Toleration{
			{Key: "dedicated", Operator: api.TolerationOpEqual, Value: "runner"},
		},
		ResourceRequests: api.ResourceList{
			api.ResourceCPU:    resource.MustParse("100m"),
			api.ResourceMemory: resource.MustParse("128Mi"),
		},
	})

	deployment := ig.buildDeployment(3)

	assert.Equal(t, "test-ns", deployment.Namespace)
	assert.Equal(t, "runner-pause-runner-123-stestsystem", deployment.Name)
	assert.Equal(t, PausePodLabelValue, deployment.Labels[PausePodLabel])
	assert.Equal(t, "runner-123", deployment.Labels[RunnerIDLabel])
	assert.Equal(t, int32(3), *deployment.Spec.Replicas)

	podSpec := deployment.Spec.Template.Spec
	assert.Equal(t, "low-priority", podSpec.PriorityClassName)
	assert.Equal(t, &runtimeClass, podSpec.RuntimeClassName)
	assert.Equal(t, "runner-sa", podSpec.ServiceAccountName)
	assert.Equal(t, map[string]string{"node-type": "runner"}, podSpec.NodeSelector)
	assert.Len(t, podSpec.Tolerations, 1)
	assert.Equal(t, int64(0), *podSpec.TerminationGracePeriodSeconds)

	require.Len(t, podSpec.Containers, 1)
	container := podSpec.Containers[0]
	assert.Equal(t, "pause", container.Name)
	assert.Equal(t, "custom-registry/pause:latest", container.Image)
	assert.Equal(t, resource.MustParse("100m"), container.Resources.Requests[api.ResourceCPU])
	assert.Equal(t, resource.MustParse("128Mi"), container.Resources.Requests[api.ResourceMemory])
}

func TestInstanceGroup_BuildDeployment_DefaultImage(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "runner-123",
		SystemID:  "s_testsystem",
	})

	deployment := ig.buildDeployment(1)
	assert.Equal(t, DefaultPausePodImage, deployment.Spec.Template.Spec.Containers[0].Image)
}

func TestInstanceGroup_IncreaseDecrease(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	ctx := t.Context()

	// Increase by 3
	n, err := ig.Increase(ctx, 3)
	require.NoError(t, err)
	assert.Equal(t, 3, n)

	deployment, err := client.AppsV1().Deployments("default").Get(ctx, "runner-pause-test-runner-stestsystem", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, int32(3), *deployment.Spec.Replicas)

	// Increase by 2 more
	n, err = ig.Increase(ctx, 2)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	deployment, err = client.AppsV1().Deployments("default").Get(ctx, "runner-pause-test-runner-stestsystem", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, int32(5), *deployment.Spec.Replicas)

	// Decrease by 2
	removed, err := ig.Decrease(ctx, []string{"pause-3", "pause-4"})
	require.NoError(t, err)
	assert.Equal(t, []string{"pause-3", "pause-4"}, removed)

	deployment, err = client.AppsV1().Deployments("default").Get(ctx, "runner-pause-test-runner-stestsystem", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, int32(3), *deployment.Spec.Replicas)
}

func TestInstanceGroup_Update(t *testing.T) {
	replicas := int32(3)
	existingDeployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "runner-pause-test-runner-stestsystem",
			Namespace: "default",
			Labels: map[string]string{
				PausePodLabel: PausePodLabelValue,
				RunnerIDLabel: "test-runner",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{PausePodLabel: PausePodLabelValue}},
			Template: api.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{PausePodLabel: PausePodLabelValue}},
				Spec:       api.PodSpec{Containers: []api.Container{{Name: "pause", Image: DefaultPausePodImage}}},
			},
		},
		Status: appsv1.DeploymentStatus{
			ReadyReplicas: 2, // 2 of 3 are ready
		},
	}

	client := fake.NewClientset(existingDeployment)
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	states := make(map[string]provider.State)
	err := ig.Update(t.Context(), func(id string, state provider.State) {
		states[id] = state
	})
	require.NoError(t, err)

	assert.Equal(t, provider.StateRunning, states["pause-0"])
	assert.Equal(t, provider.StateRunning, states["pause-1"])
	assert.Equal(t, provider.StateCreating, states["pause-2"])
}

func TestInstanceGroup_Update_NoDeployment(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	// Seed some tracked instances
	ig.instances["pause-0"] = provider.StateRunning
	ig.instances["pause-1"] = provider.StateRunning

	deleted := make(map[string]bool)
	err := ig.Update(t.Context(), func(id string, state provider.State) {
		if state == provider.StateDeleted {
			deleted[id] = true
		}
	})
	require.NoError(t, err)

	assert.True(t, deleted["pause-0"])
	assert.True(t, deleted["pause-1"])
	assert.Empty(t, ig.instances)
}

func TestInstanceGroup_Shutdown(t *testing.T) {
	replicas := int32(2)
	existingDeployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "runner-pause-test-runner-stestsystem",
			Namespace: "default",
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
		},
	}

	client := fake.NewClientset(existingDeployment)
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	err := ig.Shutdown(t.Context())
	require.NoError(t, err)

	_, err = client.AppsV1().Deployments("default").Get(t.Context(), "runner-pause-test-runner-stestsystem", metav1.GetOptions{})
	assert.True(t, err != nil)
}

func TestInstanceGroup_Shutdown_NotFound(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	err := ig.Shutdown(t.Context())
	require.NoError(t, err)
}

func TestInstanceGroup_ConnectInfo_NoOp(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	info, err := ig.ConnectInfo(t.Context(), "pause-0")
	require.NoError(t, err)
	assert.Equal(t, "pause-0", info.ID)
}

func TestInstanceGroup_Heartbeat_NoOp(t *testing.T) {
	client := fake.NewClientset()
	ig := newTestInstanceGroup(t, client, InstanceGroupConfig{
		Namespace: "default",
		RunnerID:  "test-runner",
		SystemID:  "s_testsystem",
	})

	err := ig.Heartbeat(t.Context(), "pause-0")
	require.NoError(t, err)
}

func TestBuildResourceRequests(t *testing.T) {
	tests := []struct {
		name           string
		cpuRequest     string
		memoryRequest  string
		expectedCPU    string
		expectedMemory string
	}{
		{
			name:           "both set",
			cpuRequest:     "500m",
			memoryRequest:  "256Mi",
			expectedCPU:    "500m",
			expectedMemory: "256Mi",
		},
		{
			name:           "only cpu",
			cpuRequest:     "1",
			memoryRequest:  "",
			expectedCPU:    "1",
			expectedMemory: "",
		},
		{
			name:           "only memory",
			cpuRequest:     "",
			memoryRequest:  "1Gi",
			expectedCPU:    "",
			expectedMemory: "1Gi",
		},
		{
			name:           "neither set",
			cpuRequest:     "",
			memoryRequest:  "",
			expectedCPU:    "",
			expectedMemory: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resources := BuildResourceRequests(tt.cpuRequest, tt.memoryRequest)

			if tt.expectedCPU != "" {
				assert.Equal(t, resource.MustParse(tt.expectedCPU), resources[api.ResourceCPU])
			} else {
				_, exists := resources[api.ResourceCPU]
				assert.False(t, exists)
			}

			if tt.expectedMemory != "" {
				assert.Equal(t, resource.MustParse(tt.expectedMemory), resources[api.ResourceMemory])
			} else {
				_, exists := resources[api.ResourceMemory]
				assert.False(t, exists)
			}
		})
	}
}

func TestCleanupOrphanedDeployments(t *testing.T) {
	log := logrus.NewEntry(logrus.New())

	tests := []struct {
		name              string
		deployments       []*appsv1.Deployment
		expectedDeleted   []string
		expectedRemaining []string
	}{
		{
			name:        "no deployments",
			deployments: nil,
		},
		{
			name: "deployment without heartbeat annotation is skipped",
			deployments: []*appsv1.Deployment{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "runner-pause-no-heartbeat",
						Namespace: "default",
						Labels:    map[string]string{PausePodLabel: PausePodLabelValue},
					},
				},
			},
			expectedRemaining: []string{"runner-pause-no-heartbeat"},
		},
		{
			name: "deployment with recent heartbeat is kept",
			deployments: []*appsv1.Deployment{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:        "runner-pause-recent",
						Namespace:   "default",
						Labels:      map[string]string{PausePodLabel: PausePodLabelValue},
						Annotations: map[string]string{HeartbeatAnnotation: time.Now().UTC().Format(time.RFC3339)},
					},
				},
			},
			expectedRemaining: []string{"runner-pause-recent"},
		},
		{
			name: "deployment with stale heartbeat is deleted",
			deployments: []*appsv1.Deployment{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:        "runner-pause-stale",
						Namespace:   "default",
						Labels:      map[string]string{PausePodLabel: PausePodLabelValue},
						Annotations: map[string]string{HeartbeatAnnotation: time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)},
					},
				},
			},
			expectedDeleted: []string{"runner-pause-stale"},
		},
		{
			name: "mixed deployments - only stale ones deleted",
			deployments: []*appsv1.Deployment{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:        "runner-pause-recent",
						Namespace:   "default",
						Labels:      map[string]string{PausePodLabel: PausePodLabelValue},
						Annotations: map[string]string{HeartbeatAnnotation: time.Now().UTC().Format(time.RFC3339)},
					},
				},
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:        "runner-pause-stale",
						Namespace:   "default",
						Labels:      map[string]string{PausePodLabel: PausePodLabelValue},
						Annotations: map[string]string{HeartbeatAnnotation: time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)},
					},
				},
				{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "runner-pause-no-annotation",
						Namespace: "default",
						Labels:    map[string]string{PausePodLabel: PausePodLabelValue},
					},
				},
			},
			expectedDeleted:   []string{"runner-pause-stale"},
			expectedRemaining: []string{"runner-pause-recent", "runner-pause-no-annotation"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := fake.NewClientset()

			for _, d := range tt.deployments {
				_, err := client.AppsV1().Deployments("default").Create(t.Context(), d, metav1.CreateOptions{})
				require.NoError(t, err)
			}

			err := CleanupOrphanedDeployments(t.Context(), client, "default", log)
			require.NoError(t, err)

			for _, name := range tt.expectedDeleted {
				_, err := client.AppsV1().Deployments("default").Get(t.Context(), name, metav1.GetOptions{})
				assert.True(t, err != nil, "deployment %s should have been deleted", name)
			}

			for _, name := range tt.expectedRemaining {
				_, err := client.AppsV1().Deployments("default").Get(t.Context(), name, metav1.GetOptions{})
				assert.NoError(t, err, "deployment %s should still exist", name)
			}
		})
	}
}
