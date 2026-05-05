// Package vpa provides a thin client for the Vertical Pod Autoscaler API.
//
// We deliberately do not import k8s.io/autoscaler/vertical-pod-autoscaler:
// the runner only reads recommendations and creates a minimal VPA spec, and
// pulling that module would pin our build to one VPA fork-version. We define
// the few fields we touch and round-trip through dynamic.Interface +
// unstructured.Unstructured.
package vpa

import (
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// GroupVersion is the API group/version we read and write.
var GroupVersion = schema.GroupVersion{
	Group:   "autoscaling.k8s.io",
	Version: "v1",
}

// Resource is the lower-case plural for the dynamic client.
var Resource = GroupVersion.WithResource("verticalpodautoscalers")

// CrossVersionObjectReference mirrors autoscaling/v1's CrossVersionObjectReference.
type CrossVersionObjectReference struct {
	APIVersion string `json:"apiVersion,omitempty"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
}

// UpdateMode is one of "Off" / "Initial" / "Recreate" / "Auto" / "InPlaceOrRecreate".
// We only use "Off" in the prototype: the runner reads the recommendation
// itself and applies it to the pod spec at create time.
type UpdateMode string

const (
	UpdateModeOff = UpdateMode("Off")
)

// UpdatePolicy is the subset of VPA's UpdatePolicy we set.
type UpdatePolicy struct {
	UpdateMode *UpdateMode `json:"updateMode,omitempty"`
}

// ContainerScalingMode is "Auto" or "Off"; we use "Auto" for build/helper.
type ContainerScalingMode string

const (
	ContainerScalingModeAuto = ContainerScalingMode("Auto")
)

// ContainerResourcePolicy is one entry in spec.resourcePolicy.containerPolicies.
type ContainerResourcePolicy struct {
	ContainerName       string                `json:"containerName,omitempty"`
	Mode                *ContainerScalingMode `json:"mode,omitempty"`
	MinAllowed          api.ResourceList      `json:"minAllowed,omitempty"`
	MaxAllowed          api.ResourceList      `json:"maxAllowed,omitempty"`
	ControlledResources []api.ResourceName    `json:"controlledResources,omitempty"`
}

// ResourcePolicy is the subset we set.
type ResourcePolicy struct {
	ContainerPolicies []ContainerResourcePolicy `json:"containerPolicies,omitempty"`
}

// Spec is the subset of VPA spec we set.
type Spec struct {
	TargetRef      *CrossVersionObjectReference `json:"targetRef,omitempty"`
	UpdatePolicy   *UpdatePolicy                `json:"updatePolicy,omitempty"`
	ResourcePolicy *ResourcePolicy              `json:"resourcePolicy,omitempty"`
}

// RecommendedContainerResources is one entry in status.recommendation.containerRecommendations.
type RecommendedContainerResources struct {
	ContainerName  string           `json:"containerName"`
	Target         api.ResourceList `json:"target,omitempty"`
	LowerBound     api.ResourceList `json:"lowerBound,omitempty"`
	UpperBound     api.ResourceList `json:"upperBound,omitempty"`
	UncappedTarget api.ResourceList `json:"uncappedTarget,omitempty"`
}

// RecommendedPodResources is status.recommendation.
type RecommendedPodResources struct {
	ContainerRecommendations []RecommendedContainerResources `json:"containerRecommendations,omitempty"`
}

// Condition is one entry in status.conditions.
type Condition struct {
	Type    string                 `json:"type"`
	Status  api.ConditionStatus    `json:"status"`
	Reason  string                 `json:"reason,omitempty"`
	Message string                 `json:"message,omitempty"`
	LastTransitionTime metav1.Time `json:"lastTransitionTime,omitempty"`
}

// Status is the subset of VPA status we read.
type Status struct {
	Recommendation *RecommendedPodResources `json:"recommendation,omitempty"`
	Conditions     []Condition              `json:"conditions,omitempty"`
}

// VerticalPodAutoscaler is the subset we marshal in / out of unstructured.
type VerticalPodAutoscaler struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              Spec    `json:"spec,omitempty"`
	Status            *Status `json:"status,omitempty"`
}

// FindContainerRecommendation returns the target ResourceList for the named
// container, or nil if no recommendation has been produced yet for it.
func (v *VerticalPodAutoscaler) FindContainerRecommendation(name string) api.ResourceList {
	if v == nil || v.Status == nil || v.Status.Recommendation == nil {
		return nil
	}
	for _, cr := range v.Status.Recommendation.ContainerRecommendations {
		if cr.ContainerName == name {
			return cr.Target
		}
	}
	return nil
}
