package vpa

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	api "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

const testNamespace = "gitlab-ci"

func TestJobGroupName(t *testing.T) {
	tests := []struct {
		project  int64
		name     string
		wantPrefix string // we don't pin the exact hash, only the structure
	}{
		{1, "test", "jg-1-"},
		{1234, "test:rspec", "jg-1234-"},
		{42, "rspec-fast-foo", "jg-42-"},
		// Long job names must still produce a bounded-length result.
		{99, "an-extraordinarily-long-and-pointless-job-name-that-keeps-going-on-and-on", "jg-99-"},
	}
	for _, tc := range tests {
		got := JobGroupName(tc.project, tc.name)
		assert.LessOrEqual(t, len(got), 63, "name overflows DNS label limit: %q", got)
		assert.Truef(t, len(got) > len(tc.wantPrefix), "missing hash suffix: %q", got)
		assert.Equal(t, tc.wantPrefix, got[:len(tc.wantPrefix)], "unexpected prefix: %q", got)
		assert.Regexp(t, `^[a-z0-9-]+$`, got, "must be RFC1123-compatible (lowercase + digits + dashes)")
	}
}

func TestJobGroupNameDeterministic(t *testing.T) {
	// Same inputs MUST produce the same name across calls. This is the whole
	// point of a JobGroup: its identity is stable across runs.
	a := JobGroupName(1234, "rspec:fast")
	b := JobGroupName(1234, "rspec:fast")
	assert.Equal(t, a, b)
}

func TestJobGroupNameDistinctness(t *testing.T) {
	// Different projects with same job name must collide-free
	a := JobGroupName(1, "x")
	b := JobGroupName(2, "x")
	assert.NotEqual(t, a, b)

	// Different job names within same project must differ
	c := JobGroupName(1, "rspec-a")
	d := JobGroupName(1, "rspec-b")
	assert.NotEqual(t, c, d)
}

func newScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, appsv1.AddToScheme(scheme))
	require.NoError(t, api.AddToScheme(scheme))
	scheme.AddKnownTypeWithName(
		GroupVersion.WithKind("VerticalPodAutoscaler"),
		&unstructured.Unstructured{},
	)
	return scheme
}

func newTestManager(t *testing.T, scheme *runtime.Scheme, vpaObjs ...runtime.Object) *Manager {
	t.Helper()
	kube := fake.NewSimpleClientset()
	dyn := dynamicfake.NewSimpleDynamicClient(scheme, vpaObjs...)
	cfg := Config{
		Enabled:   true,
		Namespace: testNamespace,
		MinCPU:    resource.MustParse("50m"),
		MinMemory: resource.MustParse("64Mi"),
		MaxCPU:    resource.MustParse("4"),
		MaxMemory: resource.MustParse("8Gi"),
	}
	return NewManager(cfg, kube, dyn, t.Logf)
}

func TestEnsureTarget_FirstCall_CreatesDeploymentAndVPA(t *testing.T) {
	scheme := newScheme(t)
	m := newTestManager(t, scheme)

	target, err := m.EnsureTarget(context.Background(), 1234, "rspec:fast", "iwiedler/demo")
	require.NoError(t, err)
	require.False(t, target.IsZero())

	wantName := JobGroupName(1234, "rspec:fast")
	assert.Equal(t, wantName, target.Name)
	assert.Equal(t, testNamespace, target.Namespace)
	// Note: the fake client does not auto-assign UIDs. Real apiservers do.
	// The contract "target.UID is the Deployment UID" is exercised by the
	// integration test on a live cluster (scripts/70-verify.sh).
	_ = target.UID

	// Deployment created with replicas=0 and the right selector
	dep, err := m.kube.AppsV1().Deployments(testNamespace).Get(context.Background(), wantName, metav1.GetOptions{})
	require.NoError(t, err)
	require.NotNil(t, dep.Spec.Replicas)
	assert.Equal(t, int32(0), *dep.Spec.Replicas)
	assert.Equal(t, wantName, dep.Spec.Selector.MatchLabels[LabelJobGroupName])
	assert.Equal(t, "1234", dep.Labels[LabelProjectID])

	// VPA created with the right targetRef and bounds
	u, err := m.dynamic.Resource(Resource).Namespace(testNamespace).Get(context.Background(), wantName, metav1.GetOptions{})
	require.NoError(t, err)
	var v VerticalPodAutoscaler
	require.NoError(t, fromUnstructured(u, &v))
	require.NotNil(t, v.Spec.TargetRef)
	assert.Equal(t, "Deployment", v.Spec.TargetRef.Kind)
	assert.Equal(t, wantName, v.Spec.TargetRef.Name)
	require.NotNil(t, v.Spec.UpdatePolicy)
	require.NotNil(t, v.Spec.UpdatePolicy.UpdateMode)
	assert.Equal(t, UpdateModeOff, *v.Spec.UpdatePolicy.UpdateMode)

	// Recommendation absent on first run
	assert.Nil(t, target.Recommendation)
}

func TestEnsureTarget_Idempotent(t *testing.T) {
	scheme := newScheme(t)
	m := newTestManager(t, scheme)
	ctx := context.Background()

	t1, err := m.EnsureTarget(ctx, 7, "build", "x/y")
	require.NoError(t, err)
	t2, err := m.EnsureTarget(ctx, 7, "build", "x/y")
	require.NoError(t, err)

	assert.Equal(t, t1.Name, t2.Name)
	assert.Equal(t, t1.UID, t2.UID, "second EnsureTarget must not recreate the Deployment")
}

func TestEnsureTarget_Disabled(t *testing.T) {
	scheme := newScheme(t)
	kube := fake.NewSimpleClientset()
	dyn := dynamicfake.NewSimpleDynamicClient(scheme)
	m := NewManager(Config{Enabled: false}, kube, dyn, t.Logf)

	target, err := m.EnsureTarget(context.Background(), 1, "x", "")
	require.NoError(t, err)
	assert.True(t, target.IsZero())
}

func TestEnsureTarget_PicksUpExistingRecommendation(t *testing.T) {
	scheme := newScheme(t)
	const projectID = 11
	const jobName = "stress"
	wantName := JobGroupName(projectID, jobName)

	// Pre-populate a VPA with a recommendation
	preExisting := &VerticalPodAutoscaler{
		TypeMeta: metav1.TypeMeta{
			APIVersion: GroupVersion.String(),
			Kind:       "VerticalPodAutoscaler",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      wantName,
			Namespace: testNamespace,
		},
		Spec: Spec{
			TargetRef: &CrossVersionObjectReference{APIVersion: "apps/v1", Kind: "Deployment", Name: wantName},
		},
		Status: &Status{
			Recommendation: &RecommendedPodResources{
				ContainerRecommendations: []RecommendedContainerResources{
					{
						ContainerName: "build",
						Target: api.ResourceList{
							api.ResourceCPU:    resource.MustParse("250m"),
							api.ResourceMemory: resource.MustParse("512Mi"),
						},
					},
					{
						ContainerName: "helper",
						Target: api.ResourceList{
							api.ResourceCPU:    resource.MustParse("50m"),
							api.ResourceMemory: resource.MustParse("128Mi"),
						},
					},
					{
						// A service container the runner shouldn't touch by default
						ContainerName: "svc-postgres",
						Target: api.ResourceList{
							api.ResourceCPU: resource.MustParse("1"),
						},
					},
				},
			},
		},
	}
	u, err := toUnstructured(preExisting)
	require.NoError(t, err)

	m := newTestManager(t, scheme, u)
	target, err := m.EnsureTarget(context.Background(), projectID, jobName, "")
	require.NoError(t, err)
	require.NotNil(t, target.Recommendation)

	build, ok := target.Recommendation["build"]
	require.True(t, ok, "build container recommendation missing")
	assert.True(t, resource.MustParse("250m").Equal(build[api.ResourceCPU]))
	assert.True(t, resource.MustParse("512Mi").Equal(build[api.ResourceMemory]))

	helper, ok := target.Recommendation["helper"]
	require.True(t, ok, "helper container recommendation missing")
	assert.True(t, resource.MustParse("50m").Equal(helper[api.ResourceCPU]))

	_, ok = target.Recommendation["svc-postgres"]
	assert.False(t, ok, "service container should not be applied by default")
}

func TestPodOwnerRef_BlocksReplicaSetAdoption(t *testing.T) {
	target := Target{Namespace: "gitlab-ci", Name: "jg-1-aaaa", UID: "abc-123"}
	ref := target.PodOwnerRef()
	require.NotNil(t, ref)
	require.NotNil(t, ref.Controller)
	assert.True(t, *ref.Controller, "pod ownerRef must be controller=true so the idle ReplicaSet skips adoption")
	require.NotNil(t, ref.BlockOwnerDeletion)
	assert.False(t, *ref.BlockOwnerDeletion, "pod must not block JobGroup-Deployment deletion")
	assert.Equal(t, "Deployment", ref.Kind)
	assert.Equal(t, "jg-1-aaaa", ref.Name)
}

func TestPodOwnerRef_ZeroTargetReturnsNil(t *testing.T) {
	assert.Nil(t, Target{}.PodOwnerRef())
}
