//go:build !integration

package kubernetes

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	fakeclientset "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	restclient "k8s.io/client-go/rest"
	"k8s.io/client-go/rest/fake"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/session/proxy"
)

func defaultProxySettings() *proxy.Settings {
	return &proxy.Settings{
		ServiceName: "service-name",
		Ports: []proxy.Port{
			{
				Number:   80,
				Protocol: "http",
				Name:     "port-name",
			},
		},
	}
}

func TestPoolGetter(t *testing.T) {
	pool := proxy.Pool{"test": &proxy.Proxy{Settings: defaultProxySettings()}}
	ex := newExecutor()
	ex.AbstractExecutor.ProxyPool = pool

	assert.Equal(t, pool, ex.Pool())
}

func TestProxyRequestHTTP(t *testing.T) {
	const (
		testPodNameRunning           = "running"
		testPodNamePending           = "pending"
		testPodNameNotExist          = "not-exist"
		testPodNameContainerNotReady = "container-not-ready"
		testNamespace                = "someNamespace"
		testContainerName            = "someContainer"

		testKubeHost         = "some-host:123"
		testScheme           = "some-scheme"
		testBasePath         = "basePath"
		testVersionedAPIPath = "versionedAPI"
		testServiceName      = "service-name"
		testBody             = "ACK"
		testPortNumber       = 80
	)

	defaultProxySettings := defaultProxySettings()
	defaultProxyEndpoint := fmt.Sprintf(
		"/%s/%s/namespaces/%s/services/http:%s:%d/proxy",
		testBasePath,
		testVersionedAPIPath,
		testNamespace,
		defaultProxySettings.ServiceName,
		testPortNumber,
	)

	testPods := func() map[string]*api.Pod {
		return map[string]*api.Pod{
			testPodNameRunning: {
				ObjectMeta: metav1.ObjectMeta{Name: testPodNameRunning, Namespace: testNamespace},
				Spec: api.PodSpec{
					Containers: []api.Container{{Name: testContainerName}},
				},
				Status: api.PodStatus{Phase: api.PodRunning},
			},
			testPodNamePending: {
				ObjectMeta: metav1.ObjectMeta{Name: testPodNamePending, Namespace: testNamespace},
				Spec: api.PodSpec{
					Containers: []api.Container{{Name: testContainerName}},
				},
				Status: api.PodStatus{Phase: api.PodPending},
			},
			testPodNameContainerNotReady: {
				ObjectMeta: metav1.ObjectMeta{Name: testPodNameContainerNotReady, Namespace: testNamespace},
				Spec: api.PodSpec{
					Containers: []api.Container{{Name: testContainerName}},
				},
				Status: api.PodStatus{
					Phase: api.PodRunning,
					ContainerStatuses: []api.ContainerStatus{
						{Ready: false},
					},
				},
			},
		}
	}

	tests := map[string]struct {
		port               string
		podName            string
		podPhase           api.PodPhase
		containerReady     bool
		proxySettings      *proxy.Settings
		endpointURI        string
		requestedURI       string
		expectedStatusCode int
		expectedBody       string
	}{
		"Invalid port number": {
			port:               "81",
			expectedStatusCode: http.StatusNotFound,
		},
		"Invalid port name": {
			port:               "foobar",
			expectedStatusCode: http.StatusNotFound,
		},
		"Pod is not ready yet": {
			port:               "80",
			podName:            testPodNamePending,
			expectedStatusCode: http.StatusServiceUnavailable,
			expectedBody:       "Service Unavailable\n",
		},
		"Service containers are not ready yet": {
			port:               "80",
			podName:            testPodNameContainerNotReady,
			expectedBody:       "Service Unavailable\n",
			expectedStatusCode: http.StatusServiceUnavailable,
		},
		"Pod not exist": {
			port:               "80",
			podName:            testPodNameNotExist,
			containerReady:     false,
			expectedStatusCode: http.StatusServiceUnavailable,
			expectedBody:       "Service Unavailable\n",
		},
		"Returns error if invalid port protocol": {
			podName: testPodNameRunning,
			proxySettings: &proxy.Settings{
				ServiceName: testServiceName,
				Ports: []proxy.Port{
					{
						Number:   testPortNumber,
						Protocol: "whatever",
					},
				},
			},
			expectedBody:       "Service Unavailable\n",
			expectedStatusCode: http.StatusServiceUnavailable,
		},
		"Handles HTTP requests": {
			podName:            testPodNameRunning,
			endpointURI:        defaultProxyEndpoint,
			expectedBody:       testBody,
			expectedStatusCode: http.StatusOK,
		},
		"Adds the requested URI to the proxy path": {
			podName:            testPodNameRunning,
			requestedURI:       "foobar",
			endpointURI:        defaultProxyEndpoint + "/foobar",
			expectedBody:       testBody,
			expectedStatusCode: http.StatusOK,
		},
		"Uses the right protocol based on the proxy configuration": {
			podName: testPodNameRunning,
			proxySettings: &proxy.Settings{
				ServiceName: testServiceName,
				Ports: []proxy.Port{
					{
						Number:   testPortNumber,
						Protocol: "https",
					},
				},
			},
			endpointURI: fmt.Sprintf(
				"/%s/%s/namespaces/%s/services/https:%s:%d/proxy",
				testBasePath,
				testVersionedAPIPath,
				testNamespace,
				defaultProxySettings.ServiceName,
				testPortNumber,
			),
			expectedBody:       testBody,
			expectedStatusCode: http.StatusOK,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			pods := testPods()
			objs := make([]runtime.Object, 0, len(pods))
			for _, obj := range pods {
				objs = append(objs, obj)
			}
			client := fakeclientset.NewSimpleClientset(objs...)

			ex := newExecutor()
			ex.pod = pods[test.podName]

			if requestedURI := test.requestedURI; requestedURI != "" {
				client.PrependReactor("*", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
					return true, nil, nil
				})
			}
			rw := httptest.NewRecorder()
			req, err := http.NewRequest(http.MethodGet, "/", nil)
			require.NoError(t, err)

			portNumber := strconv.Itoa(testPortNumber)
			var h http.Handler
			if test.proxySettings != nil {
				h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ex.ProxyRequest(w, r, test.requestedURI, portNumber, test.proxySettings)
				})
			} else {
				h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ex.ProxyRequest(w, r, test.requestedURI, portNumber, defaultProxySettings)
				})
			}

			h.ServeHTTP(rw, req)

			resp := rw.Result()
			assert.Equal(t, test.expectedStatusCode, resp.StatusCode)

			if test.expectedBody != "" {
				defer resp.Body.Close()

				b, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				assert.Equal(t, test.expectedBody, string(b))
			}
		})
	}

}

func mockPodRunningStatus(
	req *http.Request,
	version string,
	codec runtime.Codec,
	objectInfo metav1.ObjectMeta,
	status api.PodPhase,
	servicesReady bool,
) (*http.Response, error) {
	switch p, m := req.URL.Path, req.Method; {
	case p == "/api/"+version+"/namespaces/"+objectInfo.Namespace+"/pods/"+objectInfo.Name && m == http.MethodGet:
		pod := &api.Pod{
			ObjectMeta: objectInfo,
			Status: api.PodStatus{
				Phase:             status,
				ContainerStatuses: []api.ContainerStatus{{Ready: servicesReady}},
			},
		}
		return &http.Response{StatusCode: http.StatusOK, Body: objBody(codec, pod), Header: map[string][]string{
			common.ContentType: {"application/json"},
		}}, nil
	default:
		return nil, errors.New("unexpected request")
	}
}

func TestProxyRequestWebsockets(t *testing.T) {
	version, codec := testVersionAndCodec()
	objectInfo := metav1.ObjectMeta{Name: "test-pod", Namespace: "test-ns"}
	defaultPort := "80"
	defaultPortNumber, err := strconv.Atoi(defaultPort)
	require.NoError(t, err)

	serviceName := "service-name"
	proxyEndpointURI :=
		"/api/" + version + "/namespaces/" + objectInfo.Namespace + "/services/http:" +
			serviceName + ":" + defaultPort + "/proxy"
	defaultProxySettings := proxy.Settings{
		ServiceName: serviceName,
		Ports: []proxy.Port{
			{
				Number:   defaultPortNumber,
				Protocol: "http",
			},
		},
	}

	ex := newExecutor()
	ex.AbstractExecutor.Context = t.Context()
	ex.AbstractExecutor.Config.RunnerSettings.Kubernetes = &common.KubernetesConfig{
		Host: "localhost",
	}
	ex.pod = &api.Pod{ObjectMeta: objectInfo}
	ex.configurationOverwrites = &overwrites{}

	tests := map[string]struct {
		podStatus          api.PodPhase
		requestedURI       string
		proxySettings      proxy.Settings
		endpointURI        string
		expectedStatusCode int
	}{
		"Returns error if the service is not ready": {
			podStatus:          api.PodPending,
			proxySettings:      defaultProxySettings,
			expectedStatusCode: http.StatusServiceUnavailable,
		},
		"Returns error if invalid port protocol": {
			podStatus: api.PodRunning,
			proxySettings: proxy.Settings{
				ServiceName: serviceName,
				Ports: []proxy.Port{
					{
						Number:   80,
						Protocol: "whatever",
					},
				},
			},
			expectedStatusCode: http.StatusServiceUnavailable,
		},
		"Handles Websockets requests": {
			podStatus:          api.PodRunning,
			proxySettings:      defaultProxySettings,
			endpointURI:        proxyEndpointURI,
			expectedStatusCode: http.StatusSwitchingProtocols,
		},
		"Adds the requested URI to the proxy path": {
			podStatus:          api.PodRunning,
			requestedURI:       "foobar",
			proxySettings:      defaultProxySettings,
			endpointURI:        proxyEndpointURI + "/foobar",
			expectedStatusCode: http.StatusSwitchingProtocols,
		},
		"Uses the right protocol based on the proxy configuration": {
			podStatus: api.PodRunning,
			proxySettings: proxy.Settings{
				ServiceName: "service-name",
				Ports: []proxy.Port{
					{
						Number:   80,
						Protocol: "https",
					},
				},
			},
			endpointURI: "/api/" + version + "/namespaces/" + objectInfo.Namespace +
				"/services/https:service-name:80/proxy",
			expectedStatusCode: http.StatusSwitchingProtocols,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ex.ProxyRequest(w, r, r.URL.Path, defaultPort, &test.proxySettings)
			})

			// Mocked Kubernetes API server making the proxy request
			kubeAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, test.endpointURI, r.URL.Path)

				upgrader := websocket.Upgrader{}
				c, err := upgrader.Upgrade(w, r, nil)
				require.NoError(t, err)

				for {
					mt, message, err := c.ReadMessage()
					if err != nil {
						break
					}
					err = c.WriteMessage(mt, message)
					if err != nil {
						break
					}
				}
				defer c.Close()
			}))
			defer kubeAPISrv.Close()

			ex.kubeClient = mockKubernetesClientWithHost(
				version,
				kubeAPISrv.Listener.Addr().String(),
				fake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
					return mockPodRunningStatus(req, version, codec, objectInfo, test.podStatus, true)
				}))

			// HTTP server
			srv := httptest.NewServer(h)
			defer srv.Close()

			u := url.URL{
				Scheme: "ws",
				Host:   srv.Listener.Addr().String(),
				Path:   test.requestedURI,
			}

			conn, resp, _ := websocket.DefaultDialer.Dial(u.String(), http.Header{})
			defer func() {
				resp.Body.Close()
				if conn != nil {
					_ = conn.Close()
				}
			}()

			assert.Equal(t, test.expectedStatusCode, resp.StatusCode)

			if resp.StatusCode == http.StatusSwitchingProtocols {
				testMessage := "testmessage"
				err := conn.WriteMessage(websocket.TextMessage, []byte(testMessage))
				require.NoError(t, err)

				_, p, err := conn.ReadMessage()
				require.NoError(t, err)
				assert.Equal(t, testMessage, string(p))
			}
		})
	}
}

func mockKubernetesClientWithHost(version string, host string, httpClient *http.Client) *kubernetes.Clientset {
	conf := restclient.Config{
		Host: host,
		ContentConfig: restclient.ContentConfig{
			GroupVersion: &schema.GroupVersion{Version: version},
		},
	}
	kube := kubernetes.NewForConfigOrDie(&conf)
	fakeClient := fake.RESTClient{Client: httpClient}
	kube.CoreV1().RESTClient().(*restclient.RESTClient).Client = fakeClient.Client
	kube.ExtensionsV1beta1().RESTClient().(*restclient.RESTClient).Client = fakeClient.Client

	return kube
}
