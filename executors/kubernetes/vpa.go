package kubernetes

import (
	"context"
	"fmt"

	api "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/vpa"
)

// VPA defaults. Surfaced as constants so they're discoverable and so tests can
// pin to them.
const (
	vpaDefaultMinCPU    = "50m"
	vpaDefaultMinMemory = "64Mi"
	vpaDefaultMaxCPU    = "8"
	vpaDefaultMaxMemory = "16Gi"
)

// newVPAManager builds the per-build vpa.Manager from the runner's
// [runners.kubernetes.vpa] config. Returns (nil, nil) when VPA is disabled
// (the empty/nil block); returns (nil, err) only on hard configuration errors.
//
// The returned manager uses s.kubeClient and a dynamic client built from
// s.kubeConfig (so all VPA traffic goes to the same cluster as build pods).
// For a future cross-cluster setup, this is the single point to swap in a
// different rest config.
func (s *executor) newVPAManager() (*vpa.Manager, error) {
	cfg := s.Config.Kubernetes.VPA
	if cfg == nil || !cfg.Enabled {
		return nil, nil
	}

	ns := cfg.Namespace
	if ns == "" {
		ns = s.configurationOverwrites.namespace
	}
	if ns == "" {
		return nil, fmt.Errorf("VPA enabled but no namespace resolvable")
	}

	parse := func(field, val, def string) (resource.Quantity, error) {
		if val == "" {
			val = def
		}
		q, err := resource.ParseQuantity(val)
		if err != nil {
			return resource.Quantity{}, fmt.Errorf("vpa.%s=%q: %w", field, val, err)
		}
		return q, nil
	}
	minCPU, err := parse("min_cpu", cfg.MinCPU, vpaDefaultMinCPU)
	if err != nil {
		return nil, err
	}
	minMem, err := parse("min_memory", cfg.MinMemory, vpaDefaultMinMemory)
	if err != nil {
		return nil, err
	}
	maxCPU, err := parse("max_cpu", cfg.MaxCPU, vpaDefaultMaxCPU)
	if err != nil {
		return nil, err
	}
	maxMem, err := parse("max_memory", cfg.MaxMemory, vpaDefaultMaxMemory)
	if err != nil {
		return nil, err
	}

	dyn, err := dynamic.NewForConfig(s.kubeConfig)
	if err != nil {
		return nil, fmt.Errorf("build dynamic client: %w", err)
	}

	agg := vpa.PodAggregationSum
	switch cfg.PodAggregation {
	case "", "sum":
		agg = vpa.PodAggregationSum
	case "max":
		agg = vpa.PodAggregationMax
	default:
		return nil, fmt.Errorf("vpa.pod_aggregation=%q: must be 'sum' or 'max'", cfg.PodAggregation)
	}

	mgrCfg := vpa.Config{
		Enabled:           true,
		Namespace:         ns,
		MinCPU:            minCPU,
		MinMemory:         minMem,
		MaxCPU:            maxCPU,
		MaxMemory:         maxMem,
		AppliedContainers: cfg.AppliedContainers,
		PodAggregation:    agg,
	}
	logf := func(format string, args ...any) {
		s.BuildLogger.Debugln(fmt.Sprintf(format, args...))
	}
	return vpa.NewManager(mgrCfg, s.kubeClient, dyn, logf), nil
}

// ensureVPATarget resolves the JobGroup-Deployment for this build's
// (project_id, job_name), creating it (and its VPA) if needed, and stashes the
// result on s.vpaTarget for later phases. It also applies the recommendation,
// if one exists, to the in-memory configurationOverwrites resource lists.
//
// This is called once per build, just before the pod is built. Errors are
// logged but never returned: VPA must not be a build-failure mode.
func (s *executor) ensureVPATarget(ctx context.Context) {
	if s.vpaManager == nil {
		return
	}

	target, err := s.vpaManager.EnsureTarget(
		ctx,
		s.Build.JobInfo.ProjectID,
		s.Build.JobInfo.Name,
		s.Build.JobInfo.ProjectFullPath,
	)
	if err != nil {
		s.BuildLogger.Warningln(fmt.Sprintf("VPA ensure target: %v (continuing without VPA)", err))
		return
	}
	if target.IsZero() {
		// Manager disabled; nothing to do.
		return
	}
	s.vpaTarget = target

	if !s.shouldApplyVPARecommendation() {
		s.BuildLogger.Println(fmt.Sprintf(
			"VPA: linked pod to JobGroup %s/%s; recommendation collection only (apply_recommendation=false)",
			target.Namespace, target.Name,
		))
		return
	}
	if len(target.Recommendation) == 0 {
		s.BuildLogger.Println(fmt.Sprintf(
			"VPA: linked pod to JobGroup %s/%s; no recommendation yet",
			target.Namespace, target.Name,
		))
		return
	}

	s.applyVPARecommendation(target.Recommendation)
}

func (s *executor) shouldApplyVPARecommendation() bool {
	cfg := s.Config.Kubernetes.VPA
	if cfg == nil {
		return false
	}
	if cfg.ApplyRecommendation == nil {
		return true // default
	}
	return *cfg.ApplyRecommendation
}

// applyVPARecommendation overwrites the in-memory resource requests that
// buildContainer + helperContainer will consume, using the recommendation's
// `target` as the request value.
//
// We do NOT change container limits — the user's configured limit is policy
// (the cap), while the recommendation is about typical use. But the apiserver
// rejects a pod where `requests > limits`, so when the recommendation exceeds
// the configured limit for a resource we cap the request at the limit.
//
// When the runner is configured for pod-level resources (i.e. any of
// pod_cpu_request / pod_memory_request / pod_cpu_limit / pod_memory_limit is
// set), we also sum the per-container recommendations and write them to
// pod-level requests. VPA itself only outputs per-container recommendations;
// projecting them to pod-level is the runner's job. Pod-level limits stay
// fixed at whatever the user configured.
//
// If a container name has no recommendation, its existing requests/limits
// are left alone.
func (s *executor) applyVPARecommendation(rec map[string]api.ResourceList) {
	appliedPerContainer := make(map[string]api.ResourceList, len(rec))

	apply := func(reqTarget *api.ResourceList, limTarget api.ResourceList, source api.ResourceList, what string) {
		if len(source) == 0 {
			return
		}
		if *reqTarget == nil {
			*reqTarget = api.ResourceList{}
		}
		capped := api.ResourceList{}
		for name, qty := range source {
			effective := qty
			if lim, hasLim := limTarget[name]; hasLim && qty.Cmp(lim) > 0 {
				// Recommendation exceeds the policy cap; clamp to the cap.
				effective = lim.DeepCopy()
				s.BuildLogger.Println(fmt.Sprintf(
					"VPA: %s %s recommendation %s exceeds configured limit %s, clamping",
					what, name, qty.String(), lim.String(),
				))
			}
			(*reqTarget)[name] = effective
			capped[name] = effective
		}
		appliedPerContainer[what] = capped
		s.BuildLogger.Println(fmt.Sprintf("VPA: %s requests <- %s", what, fmtResourceList(capped)))
	}

	if r, ok := rec[buildContainerName]; ok {
		apply(&s.configurationOverwrites.buildRequests, s.configurationOverwrites.buildLimits, r, buildContainerName)
	}
	if r, ok := rec[helperContainerName]; ok {
		apply(&s.configurationOverwrites.helperRequests, s.configurationOverwrites.helperLimits, r, helperContainerName)
	}
	// Service containers are not touched by default; AppliedContainers in
	// the config can include them, in which case the runner code that builds
	// service containers (preparePodServices) reads the per-service map.
	// Wiring that requires more invasive changes; leave as a follow-up.

	s.applyVPAPodLevelRecommendation(appliedPerContainer)
}

// applyVPAPodLevelRecommendation projects per-container recommendations onto
// pod-level resources. VPA only outputs per-container `target`s; aggregating
// them into a single pod-level number is necessarily a heuristic.
//
// Strategies (configurable via [runners.kubernetes.vpa].pod_aggregation):
//
//   - sum (default, safe): pod_request[r] = Σ container_request[r].
//     Over-allocates when containers run near-sequentially (the build vs.
//     helper container in CI) since each container's target reflects its
//     own busy window, not the concurrent peak. Always satisfies the
//     apiserver invariant that sum(container_requests) ≤ pod_request.
//
//   - max (aggressive): pod_request[r] = maxᶜ container_request[r].
//     Correct for workloads where containers never peak concurrently;
//     undersized when they do. To preserve the apiserver invariant we
//     floor the result at the sum of container requests, so this is only
//     meaningful when applied_containers limits the set so that
//     max == sum (e.g. applied_containers=["build"]).
//
// The two upstream-documented incompatibilities of VPA with pod-level
// resources both stem from admission-controller-driven mutation of either
// container limits or container requests after the apiserver validated the
// pod against pod-level. We avoid both because we apply ourselves at
// pod-build time, never modify limits, and never let pod-level requests
// drop below the container request sum. See DESIGN.md § "Pod-level
// resources" for the full story.
func (s *executor) applyVPAPodLevelRecommendation(perContainer map[string]api.ResourceList) {
	if !s.podLevelResourcesConfigured() {
		return
	}
	if len(perContainer) == 0 {
		return
	}

	agg := vpa.PodAggregationSum
	if s.Config.Kubernetes.VPA != nil && s.Config.Kubernetes.VPA.PodAggregation == "max" {
		agg = vpa.PodAggregationMax
	}

	sum := api.ResourceList{}
	max := api.ResourceList{}
	for _, rl := range perContainer {
		for name, qty := range rl {
			cur := sum[name]
			cur.Add(qty)
			sum[name] = cur

			if curMax, ok := max[name]; !ok || qty.Cmp(curMax) > 0 {
				max[name] = qty.DeepCopy()
			}
		}
	}

	// Pick the unclamped projection.
	projected := sum
	if agg == vpa.PodAggregationMax {
		projected = api.ResourceList{}
		for name, mx := range max {
			// Floor at sum to preserve apiserver invariant. When max < sum
			// the user is using max with multiple containers — fall back to
			// sum and log it once.
			sv := sum[name]
			if mx.Cmp(sv) < 0 {
				s.BuildLogger.Println(fmt.Sprintf(
					"VPA: pod_aggregation=max, but max(%s)=%s < sum=%s; using sum to satisfy apiserver invariant",
					name, mx.String(), sv.String(),
				))
				projected[name] = sv
			} else {
				projected[name] = mx
			}
		}
	}

	// Cap at pod-level limits if the user set them.
	capped := api.ResourceList{}
	for name, qty := range projected {
		effective := qty
		if lim, hasLim := s.configurationOverwrites.podLimits[name]; hasLim && qty.Cmp(lim) > 0 {
			effective = lim.DeepCopy()
			s.BuildLogger.Println(fmt.Sprintf(
				"VPA: pod %s projection %s exceeds configured pod limit %s, clamping",
				name, qty.String(), lim.String(),
			))
		}
		capped[name] = effective
	}

	if s.configurationOverwrites.podRequests == nil {
		s.configurationOverwrites.podRequests = api.ResourceList{}
	}
	for name, qty := range capped {
		s.configurationOverwrites.podRequests[name] = qty
	}
	s.BuildLogger.Println(fmt.Sprintf(
		"VPA: pod-level requests <- %s [aggregation=%s]", fmtResourceList(capped), agg,
	))
}

// podLevelResourcesConfigured reports whether the user opted into pod-level
// sizing. We treat ANY pod_cpu_*/pod_memory_* config as opt-in.
func (s *executor) podLevelResourcesConfigured() bool {
	k := s.Config.Kubernetes
	return k.PodCPURequest != "" || k.PodMemoryRequest != "" ||
		k.PodCPULimit != "" || k.PodMemoryLimit != ""
}

func fmtResourceList(rl api.ResourceList) string {
	if len(rl) == 0 {
		return "(none)"
	}
	out := ""
	first := true
	for name, qty := range rl {
		if !first {
			out += ", "
		}
		first = false
		out += fmt.Sprintf("%s=%s", name, qty.String())
	}
	return out
}

// applyVPAPodMetadata adds the VPA label and (if vpaTarget is set) appends the
// controller=true ownerRef to the pod's metadata. Called from setupBuildPod
// after the pod object is constructed but before it's submitted to the API.
//
// The ownerRef is *required* when VPA is active: without it the idle ReplicaSet
// under the JobGroup-Deployment will adopt the pod and delete it (replicas=0).
// See FEASIBILITY.md.
func (s *executor) applyVPAPodMetadata(pod *api.Pod) {
	if s.vpaTarget.IsZero() {
		return
	}
	if pod.Labels == nil {
		pod.Labels = map[string]string{}
	}
	k, v := s.vpaTarget.PodLabel()
	pod.Labels[k] = v

	if ref := s.vpaTarget.PodOwnerRef(); ref != nil {
		pod.OwnerReferences = append(pod.OwnerReferences, *ref)
	}
}

// kubeVPAConfigGet is a tiny accessor used only by tests that need to peek at
// the resolved config without re-doing parsing.
func kubeVPAConfigGet(c *common.KubernetesConfig) *common.KubernetesVPAConfig {
	return c.VPA
}

// _ keeps metav1 imported for future status-update helpers (e.g. patching the
// JobGroup-Deployment annotations with last-observed-job).
var _ = metav1.OwnerReference{}
