package autoscaler

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/sirupsen/logrus"
	appsv1 "k8s.io/api/apps/v1"
	api "k8s.io/api/core/v1"
	schedulingv1 "k8s.io/api/scheduling/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"gitlab.com/gitlab-org/fleeting/fleeting/provider"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/dns"
)

const (
	// DefaultPausePodImage is the standard Kubernetes pause container image.
	DefaultPausePodImage = "registry.k8s.io/pause:3.10"

	// DefaultPriorityClassName is the default PriorityClass for pause pods.
	DefaultPriorityClassName = "gitlab-runner-idle-capacity"
	// DefaultPriorityClassValue is the priority value for the default PriorityClass.
	// Set to -1 so pause pods are preempted by any normal pods (priority 0).
	DefaultPriorityClassValue = -1

	// PausePodLabel is the label used to identify pause pods managed by this controller.
	PausePodLabel = "runner.gitlab.com/pause-pod"
	// PausePodLabelValue is the value for the pause pod label.
	PausePodLabelValue = "true"
	// RunnerIDLabel identifies which runner token owns the pause pod.
	RunnerIDLabel = "runner.gitlab.com/id-short"
	// SystemIDLabel identifies the runner instance (for multiple processes sharing a token).
	SystemIDLabel = "runner.gitlab.com/system-id"

	// HeartbeatAnnotation stores the last heartbeat timestamp for orphan detection.
	HeartbeatAnnotation = "gitlab.com/heartbeat"

	// HeartbeatInterval is how often we update the heartbeat annotation.
	HeartbeatInterval = 1 * time.Minute

	// OrphanThreshold is how long a deployment can go without a heartbeat before
	// it's considered orphaned and eligible for cleanup.
	OrphanThreshold = 1 * time.Hour
)

// InstanceGroupConfig holds configuration for the pause pod instance group.
type InstanceGroupConfig struct {
	// Namespace where pause pods are created.
	Namespace string
	// RunnerID is the short runner token identifier.
	RunnerID string
	// SystemID uniquely identifies this runner instance.
	SystemID string
	// MaxPausePods limits the number of pause pods. 0 means unlimited.
	MaxPausePods int
	// Image for pause pods. Defaults to DefaultPausePodImage.
	Image string
	// PriorityClassName for pause pods (should be lower than job pods).
	PriorityClassName string
	// ResourceRequests for pause pods (should match job pod requests).
	ResourceRequests api.ResourceList
	// NodeSelector for pause pods.
	NodeSelector map[string]string
	// Tolerations for pause pods.
	Tolerations []api.Toleration
	// ServiceAccountName for pause pods.
	ServiceAccountName string
	// RuntimeClassName for pause pods.
	RuntimeClassName *string
}

// instanceGroup implements provider.InstanceGroup by managing a Kubernetes
// Deployment of pause pods. It translates fleeting's Increase/Decrease calls
// into Deployment replica count changes.
//
// This is an in-process implementation — no subprocess or plugin protocol is
// involved. Pause pods are resource placeholders, so ConnectInfo and Heartbeat
// are no-ops.
type instanceGroup struct {
	config InstanceGroupConfig
	client kubernetes.Interface
	log    logrus.FieldLogger

	mu       sync.Mutex
	replicas int32 // current desired replica count
	// instance IDs are synthetic: "pause-0", "pause-1", etc.
	// we track them to satisfy the fleeting Update/Decrease contract
	instances map[string]provider.State

	lastHeartbeat time.Time
}

// NewInstanceGroup creates a new pause pod instance group.
func NewInstanceGroup(client kubernetes.Interface, config InstanceGroupConfig, log logrus.FieldLogger) *instanceGroup {
	return &instanceGroup{
		config:    config,
		client:    client,
		log:       log.WithField("component", "pause-pod-instance-group"),
		instances: make(map[string]provider.State),
	}
}

func (g *instanceGroup) deploymentName() string {
	return fmt.Sprintf("runner-pause-%s",
		dns.MakeRFC1123Compatible(g.config.RunnerID+"-"+g.config.SystemID))
}

// Init implements provider.InstanceGroup. It ensures the PriorityClass exists
// and cleans up any orphaned deployments from previous runner instances.
func (g *instanceGroup) Init(ctx context.Context, _ hclog.Logger, _ provider.Settings) (provider.ProviderInfo, error) {
	if err := g.ensurePriorityClass(ctx); err != nil {
		g.log.WithError(err).Warn("Failed to ensure PriorityClass exists")
	}

	if err := CleanupOrphanedDeployments(ctx, g.client, g.config.Namespace, g.log); err != nil {
		g.log.WithError(err).Warn("Failed to cleanup orphaned deployments")
	}

	maxSize := g.config.MaxPausePods
	if maxSize == 0 {
		maxSize = 1000 // reasonable upper bound
	}

	return provider.ProviderInfo{
		ID:      fmt.Sprintf("kubernetes-pause/%s/%s", g.config.Namespace, g.config.RunnerID),
		MaxSize: maxSize,
	}, nil
}

// Update implements provider.InstanceGroup. It syncs the actual Deployment
// state back to fleeting by reporting instance IDs and their states.
func (g *instanceGroup) Update(ctx context.Context, fn func(instance string, state provider.State)) error {
	deployment, err := g.getDeployment(ctx)
	if errors.IsNotFound(err) {
		// No deployment — report all tracked instances as deleted
		g.mu.Lock()
		for id := range g.instances {
			fn(id, provider.StateDeleted)
			delete(g.instances, id)
		}
		g.mu.Unlock()
		return nil
	}
	if err != nil {
		return fmt.Errorf("getting deployment: %w", err)
	}

	// Heartbeat
	if time.Since(g.lastHeartbeat) >= HeartbeatInterval {
		if err := g.updateHeartbeat(ctx, deployment); err != nil {
			g.log.WithError(err).Warn("Failed to update heartbeat")
		}
	}

	readyReplicas := deployment.Status.ReadyReplicas
	desiredReplicas := int32(0)
	if deployment.Spec.Replicas != nil {
		desiredReplicas = *deployment.Spec.Replicas
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	// Reconcile synthetic instance IDs with actual state.
	// We maintain exactly desiredReplicas worth of instances.
	// readyReplicas are Running, the rest are Creating.

	// Remove excess instances (scaled down)
	for id := range g.instances {
		idx := instanceIndex(id)
		if idx >= int(desiredReplicas) {
			g.instances[id] = provider.StateDeleted
			fn(id, provider.StateDeleted)
			delete(g.instances, id)
		}
	}

	// Report all instances up to desiredReplicas. We must call fn for every
	// instance on every Update call — fleeting prunes instances that are not
	// reported and treats them as removed.
	for i := int32(0); i < desiredReplicas; i++ {
		id := instanceID(int(i))
		state := provider.StateCreating
		if i < readyReplicas {
			state = provider.StateRunning
		}

		g.instances[id] = state
		fn(id, state)
	}

	return nil
}

// Increase implements provider.InstanceGroup. It increases the Deployment
// replica count by delta.
func (g *instanceGroup) Increase(ctx context.Context, delta int) (int, error) {
	g.mu.Lock()
	newReplicas := g.replicas + int32(delta)
	g.replicas = newReplicas
	g.mu.Unlock()

	if err := g.ensureDeployment(ctx, newReplicas); err != nil {
		return 0, fmt.Errorf("scaling up deployment: %w", err)
	}

	g.log.WithFields(logrus.Fields{
		"delta":    delta,
		"replicas": newReplicas,
	}).Info("Increased pause pod deployment")

	return delta, nil
}

// Decrease implements provider.InstanceGroup. It decreases the Deployment
// replica count by the number of instances requested for removal.
func (g *instanceGroup) Decrease(ctx context.Context, instances []string) ([]string, error) {
	g.mu.Lock()
	newReplicas := g.replicas - int32(len(instances))
	if newReplicas < 0 {
		newReplicas = 0
	}
	g.replicas = newReplicas
	g.mu.Unlock()

	if err := g.ensureDeployment(ctx, newReplicas); err != nil {
		return nil, fmt.Errorf("scaling down deployment: %w", err)
	}

	g.log.WithFields(logrus.Fields{
		"removed":  len(instances),
		"replicas": newReplicas,
	}).Info("Decreased pause pod deployment")

	return instances, nil
}

// ConnectInfo implements provider.InstanceGroup. It's a no-op for pause pods
// since they are resource placeholders with no task assignment.
func (g *instanceGroup) ConnectInfo(_ context.Context, id string) (provider.ConnectInfo, error) {
	return provider.ConnectInfo{ID: id}, nil
}

// Heartbeat implements provider.InstanceGroup. It's a no-op for pause pods.
func (g *instanceGroup) Heartbeat(_ context.Context, _ string) error {
	return nil
}

// Shutdown implements provider.InstanceGroup. It deletes the Deployment.
func (g *instanceGroup) Shutdown(ctx context.Context) error {
	g.log.Info("Shutting down pause pod instance group")

	// kubeAPI: apps/deployments, delete, kubernetes.autoscaler
	err := g.client.AppsV1().Deployments(g.config.Namespace).Delete(
		ctx, g.deploymentName(), metav1.DeleteOptions{})
	if errors.IsNotFound(err) {
		return nil
	}
	return err
}

func (g *instanceGroup) ensureDeployment(ctx context.Context, replicas int32) error {
	deployment, err := g.getDeployment(ctx)
	if errors.IsNotFound(err) {
		if replicas == 0 {
			return nil
		}
		return g.createDeployment(ctx, replicas)
	}
	if err != nil {
		return err
	}

	if deployment.Spec.Replicas != nil && *deployment.Spec.Replicas == replicas {
		return nil
	}

	deployment.Spec.Replicas = &replicas
	// kubeAPI: apps/deployments, update, kubernetes.autoscaler
	_, err = g.client.AppsV1().Deployments(g.config.Namespace).Update(
		ctx, deployment, metav1.UpdateOptions{})
	return err
}

func (g *instanceGroup) getDeployment(ctx context.Context) (*appsv1.Deployment, error) {
	// kubeAPI: apps/deployments, get, kubernetes.autoscaler
	return g.client.AppsV1().Deployments(g.config.Namespace).Get(
		ctx, g.deploymentName(), metav1.GetOptions{})
}

func (g *instanceGroup) createDeployment(ctx context.Context, replicas int32) error {
	deployment := g.buildDeployment(replicas)
	// kubeAPI: apps/deployments, create, kubernetes.autoscaler
	_, err := g.client.AppsV1().Deployments(g.config.Namespace).Create(
		ctx, deployment, metav1.CreateOptions{})
	g.lastHeartbeat = time.Now()
	return err
}

func (g *instanceGroup) updateHeartbeat(ctx context.Context, deployment *appsv1.Deployment) error {
	if deployment.Annotations == nil {
		deployment.Annotations = make(map[string]string)
	}
	deployment.Annotations[HeartbeatAnnotation] = time.Now().UTC().Format(time.RFC3339)

	// kubeAPI: apps/deployments, update, kubernetes.autoscaler
	_, err := g.client.AppsV1().Deployments(g.config.Namespace).Update(
		ctx, deployment, metav1.UpdateOptions{})
	if err == nil {
		g.lastHeartbeat = time.Now()
	}
	return err
}

func (g *instanceGroup) ensurePriorityClass(ctx context.Context) error {
	if g.config.PriorityClassName != "" && g.config.PriorityClassName != DefaultPriorityClassName {
		return nil
	}

	// kubeAPI: scheduling.k8s.io/priorityclasses, get, kubernetes.autoscaler
	_, err := g.client.SchedulingV1().PriorityClasses().Get(
		ctx, DefaultPriorityClassName, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !errors.IsNotFound(err) {
		return err
	}

	pc := &schedulingv1.PriorityClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: DefaultPriorityClassName,
		},
		Value:         DefaultPriorityClassValue,
		GlobalDefault: false,
		Description:   "Low priority class for GitLab Runner pause pods. These pods reserve capacity and are preempted when job pods need resources.",
	}

	// kubeAPI: scheduling.k8s.io/priorityclasses, create, kubernetes.autoscaler
	_, err = g.client.SchedulingV1().PriorityClasses().Create(ctx, pc, metav1.CreateOptions{})
	if errors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

func (g *instanceGroup) buildDeployment(replicas int32) *appsv1.Deployment {
	image := g.config.Image
	if image == "" {
		image = DefaultPausePodImage
	}

	labels := map[string]string{
		PausePodLabel: PausePodLabelValue,
		RunnerIDLabel: g.config.RunnerID,
		SystemIDLabel: g.config.SystemID,
	}

	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      g.deploymentName(),
			Namespace: g.config.Namespace,
			Labels:    labels,
			Annotations: map[string]string{
				HeartbeatAnnotation: time.Now().UTC().Format(time.RFC3339),
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: labels,
			},
			Template: api.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: api.PodSpec{
					Containers: []api.Container{
						{
							Name:  "pause",
							Image: image,
							Resources: api.ResourceRequirements{
								Requests: g.config.ResourceRequests,
							},
						},
					},
					TerminationGracePeriodSeconds: int64Ptr(0),
					NodeSelector:                  g.config.NodeSelector,
					Tolerations:                   g.config.Tolerations,
					ServiceAccountName:            g.config.ServiceAccountName,
					RuntimeClassName:              g.config.RuntimeClassName,
				},
			},
		},
	}

	if g.config.PriorityClassName != "" {
		deployment.Spec.Template.Spec.PriorityClassName = g.config.PriorityClassName
	}

	return deployment
}

// BuildResourceRequests creates resource requests matching typical job pod requirements.
func BuildResourceRequests(cpuRequest, memoryRequest string) api.ResourceList {
	resources := api.ResourceList{}

	if cpuRequest != "" {
		if q, err := resource.ParseQuantity(cpuRequest); err == nil {
			resources[api.ResourceCPU] = q
		}
	}

	if memoryRequest != "" {
		if q, err := resource.ParseQuantity(memoryRequest); err == nil {
			resources[api.ResourceMemory] = q
		}
	}

	return resources
}

func instanceID(index int) string {
	return "pause-" + strconv.Itoa(index)
}

func instanceIndex(id string) int {
	// "pause-N" -> N
	if len(id) > 6 {
		if n, err := strconv.Atoi(id[6:]); err == nil {
			return n
		}
	}
	return -1
}

func int64Ptr(i int64) *int64 {
	return &i
}

// CleanupOrphanedDeployments removes pause pod deployments that haven't received
// a heartbeat within the OrphanThreshold. This handles the case where a runner
// process dies without cleaning up its deployment.
func CleanupOrphanedDeployments(ctx context.Context, client kubernetes.Interface, namespace string, log logrus.FieldLogger) error {
	// kubeAPI: apps/deployments, list, kubernetes.autoscaler
	deployments, err := client.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: PausePodLabel + "=" + PausePodLabelValue,
	})
	if err != nil {
		return err
	}

	for _, deployment := range deployments.Items {
		heartbeat, ok := deployment.Annotations[HeartbeatAnnotation]
		if !ok {
			continue
		}

		heartbeatTime, err := time.Parse(time.RFC3339, heartbeat)
		if err != nil {
			log.WithError(err).WithField("deployment", deployment.Name).Warn("Failed to parse heartbeat annotation")
			continue
		}

		if time.Since(heartbeatTime) > OrphanThreshold {
			log.WithFields(logrus.Fields{
				"deployment":     deployment.Name,
				"last_heartbeat": heartbeat,
			}).Info("Cleaning up orphaned pause pod deployment")

			// kubeAPI: apps/deployments, delete, kubernetes.autoscaler
			if err := client.AppsV1().Deployments(namespace).Delete(ctx, deployment.Name, metav1.DeleteOptions{}); err != nil && !errors.IsNotFound(err) {
				log.WithError(err).WithField("deployment", deployment.Name).Warn("Failed to delete orphaned deployment")
			}
		}
	}

	return nil
}
