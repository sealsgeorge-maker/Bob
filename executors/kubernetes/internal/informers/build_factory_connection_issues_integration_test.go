//go:build integration && kubernetes

package informers_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes/internal/informers"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

var (
	factoryLabels = map[string]string{
		"test": pseudoRandomString(),
	}
	factoryNamespace = "default"
)

// TestBuildInformerFactoryConnectionIssues tests how the informer behaves, when there are connection issues.
//
// We use a layered set of proxies in front of the actual kube API here:
// - `kubectl proxy` is used in front of the kube API; this handles auth, TLS, ..., so that we can speak "plain http"
// - a test proxy is used in front of the kubectl proxy, which allows us to inject some error
//
// The chain then looks something like this:
//
//	kube-client -> test-proxy -> kubectl-proxy -> kubeAPI
func TestBuildInformerFactoryConnectionIssues(t *testing.T) {
	tests := map[string]struct {
		// how to disrupt connections
		disrupter func(<-chan time.Time, *httptest.Server, *httputil.ReverseProxy)
		// how long to disrupt connections for
		disruptFor time.Duration
		// how long to wait for events before we start disrupting connections
		waitBefore time.Duration
		// how long to wait for events after we stopped disrupting connections
		waitAfter time.Duration
	}{
		"kill all connections": {
			disrupter: func(timer <-chan time.Time, proxyServer *httptest.Server, proxy *httputil.ReverseProxy) {
				// a busy loop closing connections as fast as we can
				for {
					select {
					case <-timer:
						return
					default:
						proxyServer.CloseClientConnections()
					}
				}
			},
		},
		"inject err into response": {
			disrupter: func(timer <-chan time.Time, proxyServer *httptest.Server, proxy *httputil.ReverseProxy) {
				defer func() {
					proxy.ModifyResponse = nil
					proxyServer.CloseClientConnections()
				}()
				proxy.ModifyResponse = func(r *http.Response) error {
					return fmt.Errorf("some error")
				}
				proxyServer.CloseClientConnections()
				<-timer
			},
		},
		"inject err into response, long": {
			disruptFor: time.Minute * 4,
			waitAfter:  time.Minute,
			disrupter: func(timer <-chan time.Time, proxyServer *httptest.Server, proxy *httputil.ReverseProxy) {
				defer func() {
					proxy.ModifyResponse = nil
					proxyServer.CloseClientConnections()
				}()
				proxy.ModifyResponse = func(r *http.Response) error {
					return fmt.Errorf("some error")
				}
				proxyServer.CloseClientConnections()
				<-timer
			},
		},
		"hijack request, do not forward at all": {
			disrupter: func(timer <-chan time.Time, proxyServer *httptest.Server, proxy *httputil.ReverseProxy) {
				orgHandler := proxyServer.Config.Handler
				defer func() {
					proxyServer.Config.Handler = orgHandler
					proxyServer.CloseClientConnections()
				}()

				proxyServer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					r.Body.Close()
				})
				proxyServer.CloseClientConnections()
				<-timer
			},
		},
		"teapot": {
			disrupter: func(timer <-chan time.Time, proxyServer *httptest.Server, proxy *httputil.ReverseProxy) {
				defer func() {
					proxy.ModifyResponse = nil
					proxyServer.CloseClientConnections()
				}()
				proxy.ModifyResponse = func(r *http.Response) error {
					return fmt.Errorf("some error")
				}
				proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusTeapot)
					w.Write([]byte(`{"kind":"Status","status":"Failure","message":"I am not the tea pot you are looking for"}`))
				}
				proxyServer.CloseClientConnections()
				<-timer
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			disruptionDuration := duration(test.disruptFor, time.Second*10)
			waitBefore := duration(test.waitBefore, time.Second*10)
			waitAfter := duration(test.waitAfter, time.Second*30)

			deadline, timeoutSet := t.Deadline()
			if timeoutSet && time.Now().Add(disruptionDuration+waitBefore+waitAfter).After(deadline) {
				require.Fail(t, "not running test", "test might not be be able to succeed before the timeout set via -test.timeout")
			}

			ctx, cancel := context.WithCancel(context.TODO())
			defer cancel()

			kubectlProxyURL := kubectlProxy(t, ctx)
			t.Log("kubectl-proxy listening at:", kubectlProxyURL)

			proxyServer, proxyHandler := testProxy(t, ctx, kubectlProxyURL)
			t.Log("test-proxy listening at:", proxyServer.URL)

			directKubeClient := getKubeClient(t)
			kubeClient := getKubeClient(t, proxyServer.URL)

			factory := informers.NewBuildInformerFactory(ctx, kubeClient, factoryNamespace, factoryLabels)
			t.Cleanup(factory.Shutdown)

			observedUpdates := make(chan *v1.ConfigMap)
			eventHandler := func(obj any) {
				cm := obj.(*v1.ConfigMap)
				select {
				case observedUpdates <- cm:
				default:
				}
			}

			configMapInformer := factory.Core().V1().ConfigMaps().Informer()
			_, err := configMapInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
				AddFunc: eventHandler,
				UpdateFunc: func(oldObj, newObj any) {
					eventHandler(newObj)
				},
			})
			require.NoError(t, err, "registering event handler")

			err = factory.EnsureSynced()
			require.NoError(t, err, "ensure cache sync")

			cm := newConfigMap(factoryNamespace, "some-cm", factoryLabels)
			cm, err = kubeClient.CoreV1().ConfigMaps(factoryNamespace).Create(ctx, cm, metav1.CreateOptions{})
			require.NoError(t, err, "creating configMap")

			t.Cleanup(func() {
				err := directKubeClient.CoreV1().ConfigMaps(factoryNamespace).Delete(context.TODO(), cm.GetName(), metav1.DeleteOptions{
					GracePeriodSeconds: ptr(int64(0)),
				})
				require.NoError(t, err, "deleting configMap")
			})

			// continuously update an object our informer should react on; this is done directly, not through the proxies
			go labelUpdater(t, ctx, directKubeClient, factoryNamespace, cm.GetName())

			// before we inject errors, we wait for a couple of update to come through
			waitForUpdates(t, observedUpdates, waitBefore, 2)

			t.Logf("---> connection disruption for %s: start", disruptionDuration)
			test.disrupter(time.After(disruptionDuration), proxyServer, proxyHandler)
			t.Log("<--- connection disruptions: revert")

			// after reverting the connection issues, we wait for another couple of events to come through
			waitForUpdates(t, observedUpdates, waitAfter, 2)
		})
	}
}

func duration(durs ...time.Duration) time.Duration {
	for _, d := range durs {
		if d != 0 {
			return d
		}
	}
	return time.Second
}

func waitForUpdates(t *testing.T, ch <-chan *v1.ConfigMap, timeout time.Duration, count int) {
	i := 0
	to := time.After(timeout)

	for i < count {
		now := time.Now()
		select {
		case cm := <-ch:
			i++
			t.Logf("got update after %s with labels: %s", time.Since(now), cm.GetLabels())
		case <-to:
			assert.Equal(t, count, i, "Did not get number of expected updates")
			return
		}
	}
}

func newConfigMap(namespace, name string, labels map[string]string) *v1.ConfigMap {
	cm := &v1.ConfigMap{}
	cm.SetNamespace(namespace)
	cm.SetGenerateName(name + "-")
	cm.SetLabels(labels)
	return cm
}

func labelUpdater(t *testing.T, ctx context.Context, kubeClient kubernetes.Interface, namespace, name string) {
	i := 0
	ticker := time.Tick(time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker:
			cm, err := kubeClient.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
			if errors.Is(err, context.Canceled) {
				return
			}
			assert.NoError(t, err, "getting cm")

			labels := cm.GetLabels()
			labels["count"] = fmt.Sprint(i)
			cm.SetLabels(labels)
			i++

			_, err = kubeClient.CoreV1().ConfigMaps(namespace).Update(ctx, cm, metav1.UpdateOptions{})
			if errors.Is(err, context.Canceled) {
				return
			}
			assert.NoError(t, err, "updating cm")
		}
	}
}

// testProxy sets up a reverse proxy which can be used to hijack / manipulate data flowing through
func testProxy(t *testing.T, ctx context.Context, upstreamURL *url.URL) (*httptest.Server, *httputil.ReverseProxy) {
	handler := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstreamURL)
		},
	}
	server := httptest.NewServer(handler)

	t.Cleanup(func() {
		<-ctx.Done()
		server.Close()
	})

	return server, handler
}

// kubectlProxy starts a proxy in front of the kubeAPI, handling all things TLS, auth, ... so that it's easier to hook
// in to the now plain http connections.
func kubectlProxy(t *testing.T, ctx context.Context) *url.URL {
	cmd := exec.CommandContext(ctx, "kubectl", "proxy", "--port=0")

	stdoutPipe, err := cmd.StdoutPipe()
	require.NoError(t, err, "setting up stdout pipe")

	err = cmd.Start()
	require.NoError(t, err, "starting kubectl-proxy")

	// wait with the test teardown until the process is actually shut down
	t.Cleanup(func() {
		_ = cmd.Wait()
	})

	stdoutReader := bufio.NewReader(stdoutPipe)
	for {
		line, err := stdoutReader.ReadString('\n')
		require.NoError(t, err, "reading stdout line")

		rawURL, ok := strings.CutPrefix(line, "Starting to serve on ")
		if !ok {
			continue
		}

		u, err := url.Parse("http://" + strings.Trim(rawURL, "\n\r "))
		require.NoError(t, err, "parsing kubectl-proxy URL")

		return u
	}
}

func ptr[T any](v T) *T { return &v }
