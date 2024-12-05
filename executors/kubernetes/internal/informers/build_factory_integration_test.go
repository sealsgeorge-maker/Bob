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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/informers"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

var (
	factoryNamespace = "default"
	factoryLabels    = map[string]string{
		"some": "label",
		"run":  pseudoRandomString(),
	}
)

func TestBuildInformerFactory(t *testing.T) {
	kubeClient := getKubeClient(t)
	ctx, cancel := context.WithCancel(context.TODO())
	defer cancel()

	factory := informers.NewBuildInformerFactory(ctx, kubeClient, informers.BuildInformerFactoryConfig{
		Namespace: factoryNamespace,
		Labels:    factoryLabels,
	})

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

	assert.Equal(t, factoryNamespace, factory.Namespace(), "should return the namespace it was configured with")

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

// Ensure we can use multiple clients and informers thereof in parallel from within the same process, scoped to
// different namespaces or labels, without them trampling on each others' feet
func TestBuildInformerFactory_multi(t *testing.T) {
	tests := map[string]struct {
		parallel       int
		waitSecs       int
		namespaceNamer func(string, int) string
		labeler        func(string, int) map[string]string
	}{
		"different namespace, different labels": {
			parallel:       3,
			waitSecs:       3,
			namespaceNamer: func(r string, i int) string { return fmt.Sprintf("the-namespace-%s-%d", r, i) },
			labeler:        func(r string, i int) map[string]string { return map[string]string{"foo": fmt.Sprintf("%s-%d", r, i)} },
		},
		"same namespace, different labels": {
			parallel:       3,
			waitSecs:       3,
			namespaceNamer: func(r string, _ int) string { return fmt.Sprintf("the-namespace-%s", r) },
			labeler:        func(r string, i int) map[string]string { return map[string]string{"foo": fmt.Sprintf("%s-%d", r, i)} },
		},
		"different namespace, no labels": {
			parallel:       3,
			waitSecs:       3,
			namespaceNamer: func(r string, i int) string { return fmt.Sprintf("the-namespace-%s-%d", r, i) },
			labeler:        func(_ string, _ int) map[string]string { return map[string]string{} },
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.TODO())
			defer cancel()

			kubeClient := getKubeClient(t)

			wg := &sync.WaitGroup{}
			rand := pseudoRandomString()

			for i := range test.parallel {
				nsName := test.namespaceNamer(rand, i)
				labels := test.labeler(rand, i)

				ns := &v1.Namespace{}
				ns.SetName(nsName)

				_, err := kubeClient.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{})
				if errors.IsAlreadyExists(err) {
					t.Logf("namespace %q already exists, continuing ...", nsName)
				} else {
					require.NoError(t, err, "creating namespace %q", nsName)
				}
				t.Cleanup(func() {
					err := kubeClient.CoreV1().Namespaces().Delete(context.TODO(), nsName, metav1.DeleteOptions{})
					if !errors.IsNotFound(err) {
						assert.NoError(t, err, "deleting namespace %q", nsName)
					}
				})

				wg.Add(1)
				go func(namespace string, labels map[string]string, waitSecs int) {
					testSingleClientInformer(t, ctx, namespace, labels, waitSecs)
					wg.Done()
				}(nsName, labels, test.waitSecs)
			}

			wg.Wait()
		})
	}
}

func testSingleClientInformer(t *testing.T, ctx context.Context, namespace string, labels map[string]string, waitSecs int) {
	kubeClient := getKubeClient(t)

	factory := informers.NewBuildInformerFactory(ctx, kubeClient, informers.BuildInformerFactoryConfig{
		Namespace: namespace,
		Labels:    labels,
	})

	observedAdds := &atomic.Uint32{}

	informer := factory.Core().V1().ConfigMaps().Informer()
	_, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			cm, ok := obj.(*v1.ConfigMap)
			require.True(t, ok, "expected object to be a configmap: %v", obj)
			// k8s drops a "kube-root-ca.crt" into each new namespace, in this test we don't care about that one
			if cm.GetName() == "kube-root-ca.crt" {
				return
			}
			observedAdds.Add(1)
		},
		DeleteFunc: func(obj any) { t.Errorf("got unexpected delete event: %v", obj) },
		UpdateFunc: func(n, o any) { t.Errorf("got unexpected update event: new: %v, old: %v", n, o) },
	})
	assert.NoError(t, err, "registering handler")

	err = factory.EnsureSynced()
	assert.NoError(t, err, "ensure cache sync")

	cmName := pseudoRandomString()
	cm := &v1.ConfigMap{}
	cm.SetNamespace(namespace)
	cm.SetName(cmName)
	cm.SetLabels(labels)

	_, err = kubeClient.CoreV1().ConfigMaps(namespace).Create(ctx, cm, metav1.CreateOptions{})
	assert.NoError(t, err, "creating configmap %q in namespace %q", namespace, cmName)
	t.Cleanup(func() {
		err := kubeClient.CoreV1().ConfigMaps(namespace).Delete(context.TODO(), cmName, metav1.DeleteOptions{})
		if !errors.IsNotFound(err) {
			assert.NoError(t, err, "deleting configmap %q", cm.GetNamespace()+"/"+cm.GetName())
		}
	})

	// wait a bit, in case there are other events coming in
	time.Sleep(time.Duration(waitSecs) * time.Second)

	assert.Equal(t, 1, int(observedAdds.Load()), "expected exactly one add event in namespace %q with labels %q", namespace, labels)
}

func TestBuildInformerFactory_Resync(t *testing.T) {
	const (
		handlerAdd = iota
		handlerDelete
		handlerUpdate

		runDuration = time.Second * 3
	)

	tests := map[string]struct {
		handlerResync   time.Duration
		factoryResync   time.Duration
		expectedUpdates int
	}{
		"no factory resync": {
			factoryResync:   0,
			handlerResync:   time.Second, // ignored
			expectedUpdates: 0,
		},
		"with factory resync, but no handler resync": {
			factoryResync:   time.Hour,
			handlerResync:   0,
			expectedUpdates: 0,
		},
		"with factory resync, and handler resync": {
			factoryResync:   time.Hour,
			handlerResync:   time.Second,
			expectedUpdates: int(runDuration / time.Second),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			kubeClient := getKubeClient(t)
			ctx, cancel := context.WithCancel(context.TODO())
			t.Cleanup(cancel)

			factory := informers.NewBuildInformerFactory(ctx, kubeClient, informers.BuildInformerFactoryConfig{
				Namespace:    factoryNamespace,
				Labels:       factoryLabels,
				ResyncPeriod: test.factoryResync,
			})

			callCounts := &callCounter{}

			informer := factory.Core().V1().ConfigMaps().Informer()
			_, err := informer.AddEventHandlerWithResyncPeriod(cache.ResourceEventHandlerFuncs{
				AddFunc:    func(_ any) { callCounts.Inc(handlerAdd) },
				DeleteFunc: func(_ any) { callCounts.Inc(handlerDelete) },
				UpdateFunc: func(_, _ any) { callCounts.Inc(handlerUpdate) },
			}, test.handlerResync)
			assert.NoError(t, err, "registering handler")

			err = factory.EnsureSynced()
			assert.NoError(t, err, "ensure cache sync")

			cm := &v1.ConfigMap{}
			cm.SetName(pseudoRandomString())
			cm.SetNamespace(factoryNamespace)
			cm.SetLabels(factoryLabels)
			cm.Data = map[string]string{"test": t.Name()}

			cm, err = kubeClient.CoreV1().ConfigMaps(factoryNamespace).Create(ctx, cm, metav1.CreateOptions{})
			assert.NoError(t, err, "creating configMap %s/%s", cm.Namespace, cm.Name)
			t.Cleanup(func() {
				err := kubeClient.CoreV1().ConfigMaps(factoryNamespace).Delete(context.TODO(), cm.GetName(), metav1.DeleteOptions{})
				if !errors.IsNotFound(err) {
					assert.NoError(t, err)
				}
			})

			time.Sleep(runDuration)

			// canceling the context triggers a shutdown of all informer go-routines and a shutdown of the shared informer
			// factory
			cancel()
			assert.Eventually(t, informer.IsStopped, time.Second*3, time.Millisecond, "informer should shut down")

			assert.Equal(t, 1, callCounts.Get(handlerAdd), "add call count")
			assert.Equal(t, 0, callCounts.Get(handlerDelete), "delete call count")
			assert.Equal(t, test.expectedUpdates, callCounts.Get(handlerUpdate), "update call count")
		})
	}
}

func getKubeClient(t *testing.T, url ...string) kubernetes.Interface {
	var config *rest.Config
	var err error

	if len(url) == 0 {
		home, err := os.UserHomeDir()
		require.NoError(t, err, "getting user's homedir")

		kubeconfig := path.Join(home, ".kube", "config")
		if fromEnv, ok := os.LookupEnv("KUBECONFIG"); ok {
			kubeconfig = fromEnv
		}

		config, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		require.NoError(t, err, "getting kube config")
	} else {
		config, err = clientcmd.BuildConfigFromFlags(url[0], "")
		require.NoError(t, err, "getting kube config for API URL")
	}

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

type callCounter struct {
	sync.Mutex
	calls map[int]int
}

func (c *callCounter) Inc(key int) {
	c.Lock()
	defer c.Unlock()

	if c.calls == nil {
		c.calls = map[int]int{}
	}

	c.calls[key] += 1
}

func (c *callCounter) Get(key int) int {
	c.Lock()
	defer c.Unlock()
	return c.calls[key]
}
