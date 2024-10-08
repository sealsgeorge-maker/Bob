//go:build integration && kubernetes

// Note:
// This should be a unit test. Sadly the fake kubernetes client does not handle WithTweakListOptions / LabelSelectors
// correctly. Thus this is an integration test, and deploys real pods on a real k8s cluster.

package informers_test

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/informers"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

func TestBuildInformerFactory(t *testing.T) {
	factoryNamespace := "default"
	factoryLabels := map[string]string{
		"some": "label",
		"run":  pseudoRandomString(),
	}

	kubeClient := getKubeClient(t)

	factory := informers.NewBuildInformerFactory(kubeClient, factoryNamespace, factoryLabels)

	observedPods := []*v1.Pod{}
	informer := factory.Core().V1().Pods().Informer()
	_, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			pod, ok := obj.(*v1.Pod)
			require.True(t, ok, "not a pod")
			observedPods = append(observedPods, pod)
		},
	})
	assert.NoError(t, err, "registering handler")

	err = factory.EnsureSynced()
	assert.NoError(t, err, "ensure cache sync")

	podsToAdd := []*v1.Pod{
		newPod("kube-public", "wrong-namespace", factoryLabels),
		newPod(factoryNamespace, "this-is-the-one", factoryLabels),
		newPod(factoryNamespace, "wrong-labels", map[string]string{"some": "otherLabel"}),
	}

	podsToDelete := []*v1.Pod{}
	t.Cleanup(func() {
		for _, pod := range podsToDelete {
			err := kubeClient.CoreV1().Pods(pod.Namespace).Delete(context.TODO(), pod.Name, metav1.DeleteOptions{})
			if errors.IsNotFound(err) {
				continue
			}
			assert.NoError(t, err, "deleting pod %s/%s", pod.Namespace, pod.Name)
		}
	})

	for _, pod := range podsToAdd {
		newPod, err := kubeClient.CoreV1().Pods(pod.Namespace).Create(context.TODO(), pod, metav1.CreateOptions{})
		require.NoError(t, err, "creating pod %s/%s", pod.Namespace, pod.Name)
		podsToDelete = append(podsToDelete, newPod)
	}

	factory.Stop()
	assert.True(t, informer.IsStopped(), "informer not stopped")

	if assert.Len(t, observedPods, 1) {
		assert.Contains(t, observedPods[0].Name, "this-is-the-one", "wrong pod name")
	}
}

func getKubeClient(t *testing.T) kubernetes.Interface {
	home, err := os.UserHomeDir()
	require.NoError(t, err, "getting user's homedir")

	kubeconfig := path.Join(home, ".kube", "config")
	if fromEnv, ok := os.LookupEnv("KUBECONFIG"); ok {
		kubeconfig = fromEnv
	}

	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	require.NoError(t, err, "getting kube config")

	clientset, err := kubernetes.NewForConfig(config)
	require.NoError(t, err, "creating kube client")

	return clientset
}

func newPod(namespace, name string, labels map[string]string) *v1.Pod {
	pod := &v1.Pod{}

	pod.GenerateName = name + "-"
	pod.Namespace = namespace
	pod.Labels = labels

	pod.Spec.Containers = []v1.Container{
		{
			Name:    "main",
			Image:   "debian",
			Command: []string{"sleep", "Infinity"},
		},
	}

	return pod
}

func pseudoRandomString() string {
	return fmt.Sprintf("%d", rand.Int63())
}
