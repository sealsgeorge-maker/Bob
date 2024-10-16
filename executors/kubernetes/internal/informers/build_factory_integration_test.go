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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/informers"

	v1 "k8s.io/api/core/v1"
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
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()

	factory := informers.NewBuildInformerFactory(ctx, kubeClient, factoryNamespace, factoryLabels)

	podsToAdd := []*v1.Pod{
		newPod("kube-public", "wrong-namespace", factoryLabels),
		newPod(factoryNamespace, "this-is-the-one", factoryLabels),
		newPod(factoryNamespace, "wrong-labels", map[string]string{"some": "otherLabel"}),
	}

	podChecker := func(obj any) {
		pod, ok := obj.(*v1.Pod)
		assert.True(t, ok, "not a pod")
		assert.Equal(t, factoryNamespace, pod.GetNamespace(), "got pod in unexpected namespace")
		assert.Contains(t, pod.GetName(), "this-is-the-one", "got pod with unexpected name")
		assert.Equal(t, factoryLabels, pod.GetLabels(), "got pod with unexpected labels")
	}

	addedPodCount := 0
	informer := factory.Core().V1().Pods().Informer()
	_, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			addedPodCount++
			podChecker(obj)
		},
		DeleteFunc: podChecker,
		UpdateFunc: func(oldObj, newObj any) {
			podChecker(oldObj)
			podChecker(newObj)
		},
	})
	assert.NoError(t, err, "registering handler")

	err = factory.EnsureSynced()
	assert.NoError(t, err, "ensure cache sync")

	podsToDelete := []*v1.Pod{}

	for _, pod := range podsToAdd {
		newPod, err := kubeClient.CoreV1().Pods(pod.Namespace).Create(ctx, pod, metav1.CreateOptions{})
		assert.NoError(t, err, "creating pod %s/%s", pod.Namespace, pod.Name)
		podsToDelete = append(podsToDelete, newPod)
	}

	for _, pod := range podsToDelete {
		err := kubeClient.CoreV1().Pods(pod.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{})
		assert.NoError(t, err, "deleting pod %s/%s", pod.Namespace, pod.Name)
	}

	// canceling the context triggers a shutdown of all informer go-routines and a shutdown of the shared informer
	// factory
	cancel()
	assert.Eventually(t, informer.IsStopped, time.Second*3, time.Millisecond, "informer should shut down")

	assert.EqualValues(t, 1, addedPodCount, "expected exactly one pod to be created")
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
