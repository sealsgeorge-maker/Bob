package vpa

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	api "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	// LabelJobGroupName is the label whose value matches the JobGroup-Deployment
	// selector; VPA uses this to match pods to the target.
	LabelJobGroupName = "ci.gitlab.com/jobgroup-name"

	// LabelProjectID lives on the JobGroup-Deployment + VPA, for human queries.
	LabelProjectID = "ci.gitlab.com/project-id"

	// LabelManagedBy marks resources created by the runner (vs. e.g. an admin
	// pre-creating one). Useful if we ever GC stale JobGroup-Deployments.
	LabelManagedBy = "ci.gitlab.com/managed-by"

	// AnnotationJobName preserves the human-readable job name on the deployment.
	AnnotationJobName = "ci.gitlab.com/job-name"

	// AnnotationProjectFullPath preserves the human-readable project path.
	AnnotationProjectFullPath = "ci.gitlab.com/project-full-path"

	managedByValue = "gitlab-runner"

	// placeholderImage is what the never-running pod template references.
	// pause:3.10 is small, signed, and present in registry.k8s.io.
	placeholderImage = "registry.k8s.io/pause:3.10"
)

// Config is the runtime configuration for the vpa.Manager. It is built from
// the runner's [runners.kubernetes.vpa] config block in common.KubernetesConfig.
type Config struct {
	// Enabled is the master switch. When false, the Manager methods are no-ops
	// and EnsureTarget returns a zero Target so callers can short-circuit.
	Enabled bool

	// Namespace is where JobGroup-Deployments and VPAs are created. Typically
	// the same as the namespace where build pods run.
	Namespace string

	// Min{CPU,Memory}, Max{CPU,Memory} bound the VPA's recommendations
	// (containerPolicies.minAllowed / maxAllowed).
	MinCPU    resource.Quantity
	MinMemory resource.Quantity
	MaxCPU    resource.Quantity
	MaxMemory resource.Quantity

	// AppliedContainers limits which container names the runner will apply
	// recommendations to. Empty = apply to all known build containers (build,
	// helper). Service containers are intentionally excluded by default since
	// their resource use is dominated by the user's image, not the job.
	AppliedContainers []string

	// PodAggregation is the strategy for projecting per-container
	// recommendations onto pod-level resources. See the doc on
	// common.KubernetesVPAConfig.PodAggregation for the trade-offs.
	PodAggregation PodAggregation
}

// PodAggregation selects the heuristic used for pod-level projection. VPA's
// API only exposes per-container recommendations, so this is necessarily a
// heuristic; see the type-level docs for the trade-offs.
type PodAggregation string

const (
	PodAggregationSum PodAggregation = "sum"
	PodAggregationMax PodAggregation = "max"
)

// Target identifies one JobGroup-Deployment that pods can be linked to. It is
// what `EnsureTarget` returns to the executor. Zero value means "VPA disabled
// or unavailable; do not link pods".
type Target struct {
	// Namespace + Name + UID together let the executor build a controller
	// ownerRef on the pod without re-fetching the Deployment.
	Namespace string
	Name      string
	UID       string

	// Recommendation, if non-nil, is the most recent VPA recommendation for
	// this target. Keys are container names; values are the recommended
	// resources (always set as both requests and the lower-bound for limits).
	Recommendation map[string]api.ResourceList
}

// IsZero reports whether the Manager produced no usable target.
func (t Target) IsZero() bool { return t.Name == "" }

// Manager is the runner-side wrapper around VPA + JobGroup-Deployment ops.
//
// It is safe for concurrent use within a single executor run; it is not
// designed to be shared across runs (each executor instance constructs its
// own).
type Manager struct {
	cfg     Config
	kube    kubernetes.Interface
	dynamic dynamic.Interface

	logf func(format string, args ...any) // optional, may be nil
}

// NewManager builds a Manager. kube is used for Deployment ops; dyn is used
// for VPA ops (so we can evolve VPA without depending on its Go module).
func NewManager(cfg Config, kube kubernetes.Interface, dyn dynamic.Interface, logf func(string, ...any)) *Manager {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Manager{cfg: cfg, kube: kube, dynamic: dyn, logf: logf}
}

// JobGroupName returns the deterministic name for the JobGroup-Deployment
// that backs (projectID, jobName). The hash uses the full job name so that
// e.g. "test:linux:gcc" and "test:linux:clang" map to distinct names even if
// they share a prefix that gets truncated.
//
// Format: jg-<projectID>-<sha256(jobName)[:10]>
// Result is always RFC1123-compatible (lowercase hex + digits + dashes) and
// well under the 63-char DNS label limit (e.g. "jg-1234567-abcdef0123" = 22).
func JobGroupName(projectID int64, jobName string) string {
	sum := sha256.Sum256([]byte(jobName))
	return fmt.Sprintf("jg-%d-%s", projectID, hex.EncodeToString(sum[:5]))
}

// EnsureTarget makes sure the JobGroup-Deployment and the VPA both exist for
// (projectID, jobName) and returns a Target the caller can plumb into the pod
// it's about to create. It is idempotent and best-effort: any error is
// returned but should be logged-and-swallowed by the caller, NOT made into a
// build failure. Build failure due to autoscaling infrastructure is a
// regression we explicitly avoid.
//
// TODO(retention): JobGroup-Deployments and their VPAs are created lazily on
// first use and never garbage collected. A long-lived runner against a churny
// project will accumulate dead JobGroups for renamed/removed CI jobs. The
// intended cleanup path is an out-of-band controller (or a periodic sweep on
// the runner manager) that removes JobGroup-Deployments matching
// `LabelManagedBy=gitlab-runner` whose VPA has produced no recommendation in
// N days AND has no pods bearing its `LabelJobGroupName` in the cluster.
// Implementing it requires either:
//   - a `lastUsedAt` annotation we update on each EnsureTarget hit (cheap, but
//     we'd have to PATCH the Deployment on every job, which is a write
//     amplification we want to avoid), or
//   - a sweeper that lists pods + Deployments and reasons about timestamps
//     itself (no per-job write, but needs cluster-wide list permissions).
func (m *Manager) EnsureTarget(ctx context.Context, projectID int64, jobName, projectFullPath string) (Target, error) {
	if !m.cfg.Enabled {
		return Target{}, nil
	}
	if m.cfg.Namespace == "" {
		return Target{}, fmt.Errorf("vpa: namespace not set in config")
	}

	name := JobGroupName(projectID, jobName)

	dep, err := m.ensureDeployment(ctx, name, projectID, jobName, projectFullPath)
	if err != nil {
		return Target{}, fmt.Errorf("ensure deployment %s/%s: %w", m.cfg.Namespace, name, err)
	}

	if err := m.ensureVPA(ctx, dep, projectID, jobName); err != nil {
		// Deployment exists; we can still link pods to it. Don't fail.
		m.logf("vpa: ensure VPA for %s/%s: %v (continuing)", m.cfg.Namespace, name, err)
	}

	rec, err := m.fetchRecommendation(ctx, name)
	if err != nil {
		m.logf("vpa: fetch recommendation for %s/%s: %v (continuing)", m.cfg.Namespace, name, err)
	}

	return Target{
		Namespace:      dep.Namespace,
		Name:           dep.Name,
		UID:            string(dep.UID),
		Recommendation: rec,
	}, nil
}

func (m *Manager) ensureDeployment(ctx context.Context, name string, projectID int64, jobName, projectFullPath string) (*appsv1.Deployment, error) {
	deps := m.kube.AppsV1().Deployments(m.cfg.Namespace)

	// Fast path: it already exists. (This is the common case after the first run.)
	existing, err := deps.Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return existing, nil
	}
	if !apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("get: %w", err)
	}

	dep := jobGroupDeployment(m.cfg.Namespace, name, projectID, jobName, projectFullPath)
	created, err := deps.Create(ctx, dep, metav1.CreateOptions{})
	if err == nil {
		return created, nil
	}
	if apierrors.IsAlreadyExists(err) {
		// Race with another runner; re-GET.
		existing, getErr := deps.Get(ctx, name, metav1.GetOptions{})
		if getErr != nil {
			return nil, fmt.Errorf("get-after-conflict: %w", getErr)
		}
		return existing, nil
	}
	return nil, fmt.Errorf("create: %w", err)
}

// jobGroupDeployment builds the never-running Deployment that VPA targets.
//
//nolint:gomnd // small object literal, magic numbers are well-named via field names
func jobGroupDeployment(namespace, name string, projectID int64, jobName, projectFullPath string) *appsv1.Deployment {
	zero := int32(0)
	selector := map[string]string{LabelJobGroupName: name}
	labels := map[string]string{
		LabelJobGroupName: name,
		LabelProjectID:    strconv.FormatInt(projectID, 10),
		LabelManagedBy:    managedByValue,
	}
	annotations := map[string]string{
		AnnotationJobName:         jobName,
		AnnotationProjectFullPath: projectFullPath,
	}

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   namespace,
			Labels:      labels,
			Annotations: annotations,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &zero,
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Strategy: appsv1.DeploymentStrategy{
				// Recreate (not RollingUpdate) so the never-running ReplicaSet
				// doesn't even attempt rolling logic. With replicas=0 it does
				// nothing in either case, but Recreate is honest about intent.
				Type: appsv1.RecreateDeploymentStrategyType,
			},
			Template: api.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: selector,
				},
				Spec: api.PodSpec{
					// This pod template is never instantiated (replicas: 0).
					// We populate it with a valid placeholder so the apiserver
					// accepts the Deployment.
					Containers: []api.Container{{
						Name:  "placeholder",
						Image: placeholderImage,
					}},
				},
			},
		},
	}
}

func (m *Manager) ensureVPA(ctx context.Context, dep *appsv1.Deployment, projectID int64, jobName string) error {
	resClient := m.dynamic.Resource(Resource).Namespace(m.cfg.Namespace)

	// Fast path: already exists.
	if _, err := resClient.Get(ctx, dep.Name, metav1.GetOptions{}); err == nil {
		return nil
	} else if !apierrors.IsNotFound(err) {
		return fmt.Errorf("get: %w", err)
	}

	mode := UpdateModeOff
	auto := ContainerScalingModeAuto
	containerPolicies := []ContainerResourcePolicy{{
		ContainerName: "*",
		Mode:          &auto,
		MinAllowed: api.ResourceList{
			api.ResourceCPU:    m.cfg.MinCPU,
			api.ResourceMemory: m.cfg.MinMemory,
		},
		MaxAllowed: api.ResourceList{
			api.ResourceCPU:    m.cfg.MaxCPU,
			api.ResourceMemory: m.cfg.MaxMemory,
		},
		ControlledResources: []api.ResourceName{api.ResourceCPU, api.ResourceMemory},
	}}

	vpa := &VerticalPodAutoscaler{
		TypeMeta: metav1.TypeMeta{
			APIVersion: GroupVersion.String(),
			Kind:       "VerticalPodAutoscaler",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      dep.Name,
			Namespace: m.cfg.Namespace,
			Labels: map[string]string{
				LabelJobGroupName: dep.Name,
				LabelProjectID:    strconv.FormatInt(projectID, 10),
				LabelManagedBy:    managedByValue,
			},
			Annotations: map[string]string{
				AnnotationJobName: jobName,
			},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "apps/v1",
				Kind:       "Deployment",
				Name:       dep.Name,
				UID:        dep.UID,
				// Cascade delete: if a human removes the JobGroup-Deployment,
				// its VPA goes too.
				Controller:         ptrBool(true),
				BlockOwnerDeletion: ptrBool(false),
			}},
		},
		Spec: Spec{
			TargetRef: &CrossVersionObjectReference{
				APIVersion: "apps/v1",
				Kind:       "Deployment",
				Name:       dep.Name,
			},
			UpdatePolicy:   &UpdatePolicy{UpdateMode: &mode},
			ResourcePolicy: &ResourcePolicy{ContainerPolicies: containerPolicies},
		},
	}

	u, err := toUnstructured(vpa)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	if _, err := resClient.Create(ctx, u, metav1.CreateOptions{}); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return nil
		}
		return fmt.Errorf("create: %w", err)
	}
	return nil
}

func (m *Manager) fetchRecommendation(ctx context.Context, name string) (map[string]api.ResourceList, error) {
	resClient := m.dynamic.Resource(Resource).Namespace(m.cfg.Namespace)
	u, err := resClient.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get: %w", err)
	}

	var vpa VerticalPodAutoscaler
	if err := fromUnstructured(u, &vpa); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if vpa.Status == nil || vpa.Status.Recommendation == nil {
		return nil, nil
	}

	out := make(map[string]api.ResourceList, len(vpa.Status.Recommendation.ContainerRecommendations))
	allow := containerAllowSet(m.cfg.AppliedContainers)
	for _, cr := range vpa.Status.Recommendation.ContainerRecommendations {
		if !allow(cr.ContainerName) {
			continue
		}
		if len(cr.Target) == 0 {
			continue
		}
		out[cr.ContainerName] = cr.Target.DeepCopy()
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// containerAllowSet returns a predicate; empty list means allow all build
// containers (build, helper) and reject service-* containers.
func containerAllowSet(allowed []string) func(string) bool {
	if len(allowed) == 0 {
		defaults := map[string]struct{}{"build": {}, "helper": {}}
		return func(name string) bool { _, ok := defaults[name]; return ok }
	}
	set := make(map[string]struct{}, len(allowed))
	for _, n := range allowed {
		set[n] = struct{}{}
	}
	return func(name string) bool { _, ok := set[name]; return ok }
}

// PodOwnerRef returns the controller-true OwnerReference the executor must
// attach to every job pod, so the idle ReplicaSet under the JobGroup-Deployment
// does not adopt or delete it. Returns the zero value if t is zero.
func (t Target) PodOwnerRef() *metav1.OwnerReference {
	if t.IsZero() {
		return nil
	}
	return &metav1.OwnerReference{
		APIVersion:         "apps/v1",
		Kind:               "Deployment",
		Name:               t.Name,
		UID:                types.UID(t.UID),
		Controller:         ptrBool(true),
		BlockOwnerDeletion: ptrBool(false),
	}
}

// PodLabel returns (key, value) the executor should add to every job pod.
func (t Target) PodLabel() (string, string) {
	return LabelJobGroupName, t.Name
}

// helpers (small, internal) ---------------------------------------------------

func ptrBool(b bool) *bool { return &b }

func toUnstructured(obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}

func fromUnstructured(u *unstructured.Unstructured, obj any) error {
	return runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, obj)
}
