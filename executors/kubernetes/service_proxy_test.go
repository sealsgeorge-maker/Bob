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
		apiVersion                   = "v1"
		testPodNameRunning           = "running"
		testPodNamePending           = "pending"
		testPodNameNotExist          = "not-exist"
		testPodNameContainerNotReady = "container-not-ready"
		testNamespace                = "someNamespace"
		testContainerName            = "someContainer"

		testKubeHost         = "localhost:123"
		testScheme           = "http"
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

	runningPod := api.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: testPodNameRunning, Namespace: testNamespace},
		Spec:       api.PodSpec{Containers: []api.Container{{Name: testContainerName}}},
		Status:     api.PodStatus{Phase: api.PodRunning},
	}
	pendingPod := api.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: testPodNamePending, Namespace: testNamespace},
		Spec:       api.PodSpec{Containers: []api.Container{{Name: testContainerName}}},
		Status:     api.PodStatus{Phase: api.PodPending},
	}
	containerNotReadyPod := api.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: testPodNameContainerNotReady, Namespace: testNamespace},
		Spec:       api.PodSpec{Containers: []api.Container{{Name: testContainerName}}},
		Status:     api.PodStatus{Phase: api.PodRunning, ContainerStatuses: []api.ContainerStatus{{Ready: false}}},
	}
	notExistPod := api.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: testPodNameNotExist, Namespace: "someNotExistNamespace"},
		Spec:       api.PodSpec{Containers: []api.Container{{Name: testContainerName}}},
		Status:     api.PodStatus{Phase: api.PodRunning},
	}
	testPods := func() []*api.Pod {
		return []*api.Pod{
			&runningPod,
			&pendingPod,
			&containerNotReadyPod,
			&notExistPod,
		}
	}
	existPods := func() []*api.Pod {
		return []*api.Pod{
			&runningPod,
			&pendingPod,
			&containerNotReadyPod,
		}
	}

	tests := map[string]struct {
		port               string
		podName            string
		proxySettings      *proxy.Settings
		endpointURI        string
		requestedURI       string
		expectedStatusCode int
		expectedBody       string
	}{
		// "Invalid port number": {port: "81", expectedStatusCode: http.StatusNotFound},
		// "Invalid port name":   {port: "foobar", expectedStatusCode: http.StatusNotFound},
		// "Pod is not ready yet": {
		// 	port:               "80",
		// 	podName:            testPodNamePending,
		// 	expectedStatusCode: http.StatusServiceUnavailable,
		// 	expectedBody:       "Service Unavailable\n",
		// },
		// "Service containers are not ready yet": {
		// 	port:               "80",
		// 	podName:            testPodNameContainerNotReady,
		// 	expectedStatusCode: http.StatusServiceUnavailable,
		// 	expectedBody:       "Service Unavailable\n",
		// },
		// "Pod not exist": {
		// 	port:               "80",
		// 	podName:            testPodNameNotExist,
		// 	expectedStatusCode: http.StatusServiceUnavailable,
		// 	expectedBody:       "Service Unavailable\n",
		// },
		// "Returns error if invalid port protocol": {
		// 	podName:            testPodNameRunning,
		// 	proxySettings:      &proxy.Settings{ServiceName: testServiceName, Ports: []proxy.Port{{Number: testPortNumber, Protocol: "whatever"}}},
		// 	expectedStatusCode: http.StatusServiceUnavailable,
		// 	expectedBody:       "Service Unavailable\n",
		// },
		"Handles HTTP requests": {
			podName:            testPodNameRunning,
			endpointURI:        defaultProxyEndpoint,
			expectedStatusCode: http.StatusOK,
			expectedBody:       testBody,
		},
		// "Adds the requested URI to the proxy path": {
		// 	podName:            testPodNameRunning,
		// 	requestedURI:       "foobar",
		// 	endpointURI:        defaultProxyEndpoint + "/foobar",
		// 	expectedStatusCode: http.StatusOK,
		// 	expectedBody:       testBody,
		// },
		// "Uses the right protocol based on the proxy configuration": {
		// 	podName:       testPodNameRunning,
		// 	proxySettings: &proxy.Settings{ServiceName: testServiceName, Ports: []proxy.Port{{Number: testPortNumber, Protocol: "https"}}},
		// 	requestedURI:  "foobar",
		// 	endpointURI: fmt.Sprintf(
		// 		"/%s/%s/namespaces/%s/services/https:%s:%d/proxy",
		// 		testBasePath,
		// 		testVersionedAPIPath,
		// 		testNamespace,
		// 		defaultProxySettings.ServiceName,
		// 		testPortNumber,
		// 	),
		// 	expectedStatusCode: http.StatusOK,
		// 	expectedBody:       testBody,
		// },
	}

	for name, test := range tests {
		name, test := name, test
		t.Run(name, func(t *testing.T) {
			ex := newExecutor()
			ex.AbstractExecutor.Context = t.Context()
			ex.AbstractExecutor.Config.RunnerSettings.Kubernetes = &common.KubernetesConfig{Host: testKubeHost}
			ex.configurationOverwrites = &overwrites{}

			if test.podName == "" {
				test.podName = testPodNameRunning
			}

			// Select / register pod
			testPods := testPods()
			var basePod *api.Pod
			for _, p := range testPods {
				if p.Name == test.podName {
					cp := p.DeepCopy()
					basePod = cp
					break
				}
			}

			ex.pod = basePod

			var runtimeObjs []runtime.Object
			for _, pod := range existPods() {
				runtimeObjs = append(runtimeObjs, pod)
			}
			clientset := fakeclientset.NewSimpleClientset(runtimeObjs...)

			fakeRESTRequest := restclient.NewRequestWithClient(
				&url.URL{Host: testKubeHost, Scheme: testScheme, Path: defaultProxyEndpoint},
				testVersionedAPIPath,
				restclient.ClientContentConfig{
					GroupVersion: schema.GroupVersion{Group: "", Version: "v1"},
				},
				nil,
			)
			fakeRESTClient := &FakeRESTClient{
				fakePostRequest: fakeRESTRequest,
				fakeGetRequest:  fakeRESTRequest,
			}
			fakeClient := &FakeClient{
				FakeCoreV1: &FakeCoreV1{
					CoreV1Interface: clientset.CoreV1(),
					FakeRESTClient:  fakeRESTClient,
				},
			}
			ex.kubeClient = fakeClient
			mockRequester := proxy.NewMockRequester(t)

			mockRequester.
				On("Stream", t.Context(), http.MethodPost).
				Return("OK", nil).
				Once()

			portArg := test.port
			if portArg == "" {
				portArg = strconv.Itoa(testPortNumber)
			}

			settings := defaultProxySettings
			if test.proxySettings != nil {
				settings = test.proxySettings
			}
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ex.ProxyRequest(w, r, "", portArg, settings)
			})

			// Request setup
			rw := httptest.NewRecorder()
			req, err := http.NewRequest(http.MethodGet, "/", nil)
			require.NoError(t, err)

			h.ServeHTTP(rw, req)

			resp := rw.Result()
			assert.Equal(t, test.expectedStatusCode, resp.StatusCode)
			if test.expectedBody != "" {
				b, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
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
