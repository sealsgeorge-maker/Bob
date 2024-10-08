//go:build integration && kubernetes

package kubernetes_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildtest"
	"gitlab.com/gitlab-org/gitlab-runner/executors/kubernetes"
	"gitlab.com/gitlab-org/gitlab-runner/testutil"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func execInPod(t *testing.T, config *common.KubernetesConfig, command string) {
	client := getTestKubeClusterClient(t)

	pods, err := client.
		CoreV1().
		Pods(kubernetes.DefaultResourceIdentifier).
		List(context.Background(), metav1.ListOptions{
			LabelSelector: labels.Set(config.PodLabels).String(),
		})

	require.NoError(t, err)
	require.NotEmpty(t, pods.Items)

	pod := pods.Items[0].Name
	args := []string{
		"exec",
		"-n", kubernetes.DefaultResourceIdentifier,
		"-c", "build",
		"-it",
		pod,
		"--",
		"sh", "-c", command,
	}
	err = exec.Command("kubectl", args...).Run()
	require.NoError(t, err)
}

func getBuildWithNotifyFile(t *testing.T) (*common.Build, func(signal int)) {
	tmpfile := fmt.Sprintf("/tmp/notify-%d", time.Now().UnixNano())

	script := fmt.Sprintf(`
file_path="%s"
timeout=300
interval=1

touch "$file_path"

elapsed=0

while [[ $elapsed -lt $timeout ]]; do
    if [[ -s "$file_path" ]]; then
        content=$(cat "$file_path")
        if [[ "$content" == "1" ]]; then
			echo "Sleep signal received..."
			rm "$file_path"
			sleep 2
        elif [[ "$content" == "2" ]]; then
			echo "Exit signal, bye..."
			break
        fi
    fi
    sleep $interval
    elapsed=$((elapsed + interval))
    echo "File is empty after ${elapsed}s..."
done
`, tmpfile)

	build := getTestBuildWithImage(t, common.TestAlpineImage, func() (common.JobResponse, error) {
		return common.GetRemoteBuildResponse(script)
	})

	build.Runner.Store = &common.StoreConfig{
		Name:           common.StoreNameFile,
		HealthInterval: testutil.Ptr(common.DurationOrSeconds(time.Second)),
		HealthTimeout:  testutil.Ptr(common.DurationOrSeconds(5 * time.Second)),
		MaxRetries:     testutil.Ptr(2),
		File: &common.FileStore{
			Path: testutil.Ptr("/tmp/store"),
		},
	}

	jfs, err := common.NewJobFileStore(build.Runner)
	require.NoError(t, err)
	build.JobStore = jfs

	build.SystemInterrupt = make(chan os.Signal, 1)

	notify := func(signal int) {
		execInPod(t, build.Runner.Kubernetes, fmt.Sprintf("echo %d > %s", signal, tmpfile))
	}

	return build, notify
}

func waitForLogLine(r io.Reader, expr string) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		if matched, _ := regexp.MatchString(expr, scanner.Text()); matched {
			return
		}
	}
}

// we need to drain the buffer since io.Pipe isn't buffered
// if we don't the writer will block on writing
func drainBuffer(r io.Reader) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
	}
}

func assertJobLogIntegrity(t *testing.T, log io.Reader) {
	var counter int
	var sleepSignal bool
	var exitSignal bool
	var succeeded bool

	scanner := bufio.NewScanner(log)
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) == 0 {
			continue
		}

		if strings.Contains(line, "Job succeeded") && sleepSignal && exitSignal {
			succeeded = true
			break
		}

		if line == "File is empty after 1s..." {
			counter++
			continue
		}

		if counter > 0 {
			if line == "Sleep signal received..." {
				sleepSignal = true
				continue
			}

			if line == "Exit signal, bye..." {
				exitSignal = true
				continue
			}

			if line != fmt.Sprintf("File is empty after %ds...", counter+1) {
				t.Fatalf("Unexpected log line: %q", line)
			}

			counter++
		}
	}

	assert.True(t, counter >= 15, "Expected at least 15 iterations, got %d", counter)
	assert.True(t, sleepSignal, "Expected to receive sleep signal")
	assert.True(t, exitSignal, "Expected to receive exit signal")
	assert.True(t, succeeded, "Expected job to succeed")
}

func TestFaultToleranceStopDuringScript(t *testing.T) {
	var fullJobLog bytes.Buffer
	build, notify := getBuildWithNotifyFile(t)
	t.Cleanup(func() {
		build.SystemInterrupt <- os.Kill
	})

	buildSuspended := make(chan struct{})
	go func() {
		r, w := io.Pipe()
		t.Cleanup(func() {
			_ = w.Close()
		})

		trace := &common.Trace{Writer: io.MultiWriter(w, os.Stdout, &fullJobLog)}
		go func() {
			waitForLogLine(r, "File is empty after 3s...")
			notify(1)
			waitForLogLine(r, "Sleep signal received")

			// disable the trace so it doesn't mess with our tests output
			// the sleep in the job script will make sure this gets executed before
			// the job starts printing again
			trace.Disable()

			go drainBuffer(r)
			require.NoError(t, build.JobStore.Update(build.Job))

			close(buildSuspended)
		}()

		err := buildtest.RunBuildWithTrace(t, build, trace)
		require.NoError(t, err)
	}()

	<-buildSuspended

	// wait for the job health check to expire
	time.Sleep(time.Duration(*build.Runner.Store.HealthTimeout) + time.Second)

	job, err := build.JobStore.Request()
	require.NoError(t, err)
	require.NotNil(t, job)

	r, w := io.Pipe()
	t.Cleanup(func() {
		_ = w.Close()
	})
	trace := &common.Trace{Writer: io.MultiWriter(w, os.Stdout, &fullJobLog)}
	// usually the job manager is responsible for disabling the job upon resume
	// since we don't have a manager we do it manually just like requesting and resuming manually
	trace.Disable()
	job.State.Resume()

	go func() {
		waitForLogLine(r, "File is empty after 15s...")
		notify(2)
		waitForLogLine(r, "Exit signal, bye...")

		go drainBuffer(r)
	}()

	newBuild := common.NewBuild(job, build.JobStore, build.Runner)
	err = buildtest.RunBuildWithTrace(t, newBuild, trace)
	require.NoError(t, err)

	assertJobLogIntegrity(t, &fullJobLog)
}

type kubernetesRunnerTestPaths struct {
	tmpdir string
	config string
	store  string
	binary string
	log    string
}

func initializePaths(t *testing.T) kubernetesRunnerTestPaths {
	tmpdir, err := os.MkdirTemp("", t.Name())
	require.NoError(t, err)
	fmt.Println("Test working dir:", tmpdir)
	t.Cleanup(func() {
		_ = os.RemoveAll(tmpdir)
	})

	paths := kubernetesRunnerTestPaths{
		tmpdir: tmpdir,
		config: filepath.Join(tmpdir, "config.toml"),
		store:  filepath.Join(tmpdir, "store"),
		binary: filepath.Join(tmpdir, "runner"),
		log:    filepath.Join(tmpdir, "runner.log"),
	}

	fmt.Printf("Paths: %+v\n", paths)

	return paths
}

func initializeConfig(t *testing.T, storePath, configPath, url string) *common.RunnerConfig {
	config := common.NewConfig()
	config.LogLevel = testutil.Ptr("debug")
	config.CheckInterval = 5

	runner := &common.RunnerConfig{
		Name:  "integration-kubernetes-runner",
		Limit: 1,
		RunnerCredentials: common.RunnerCredentials{
			URL:   url,
			Token: "test",
		},
		RunnerSettings: common.RunnerSettings{
			Executor: "kubernetes",
			Kubernetes: &common.KubernetesConfig{
				Image: common.TestAlpineImage,
			},
			Store: &common.StoreConfig{
				Name:            common.StoreNameFile,
				HealthInterval:  testutil.Ptr(common.DurationOrSeconds(time.Second)),
				CleanupInterval: testutil.Ptr(common.DurationOrSeconds(time.Second)),
				HealthTimeout:   testutil.Ptr(common.DurationOrSeconds(5 * time.Second)),
				MaxRetries:      testutil.Ptr(3),
				File: &common.FileStore{
					Path: testutil.Ptr(storePath),
				},
			},
		},
	}

	config.Runners = []*common.RunnerConfig{runner}

	fmt.Println("Saving config")
	require.NoError(t, config.SaveConfig(configPath))

	return runner
}

func initializeMockGitlabHTTPServer(t *testing.T, script string, logSink io.Writer) *httptest.Server {
	var responded atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()

		switch r.URL.Path {
		case "/api/v4/jobs/request":
			w.Header().Set("Content-Type", "application/json")

			if !responded.CompareAndSwap(false, true) {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			w.WriteHeader(http.StatusCreated)

			response, err := common.GetRemoteBuildResponse(script)
			require.NoError(t, err)

			responseJSON, err := json.Marshal(response)
			require.NoError(t, err)

			_, err = io.Copy(w, bytes.NewReader(responseJSON))
			require.NoError(t, err)
		case "/api/v4/jobs/0/trace":
			_, err := io.Copy(logSink, r.Body)
			require.NoError(t, err)
			w.WriteHeader(http.StatusAccepted)
		default:

		}
	}))
	t.Cleanup(func() {
		ts.Close()
	})

	return ts
}

func startRunnerCommand(t *testing.T, binaryPath, configPath string, logFile io.Writer) *exec.Cmd {
	cmd := exec.Command(binaryPath, "run", "--config", configPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	t.Cleanup(func() {
		_ = cmd.Process.Kill()
	})

	return cmd
}

func TestFaultToleranceApplication(t *testing.T) {
	paths := initializePaths(t)

	script := `for i in $(seq 1 1500); do echo "Time elapsed ${i}s"; sleep 1; done`

	var jobLog bytes.Buffer
	r, w := io.Pipe()

	ts := initializeMockGitlabHTTPServer(t, script, io.MultiWriter(&jobLog, w, os.Stdout))

	initializeConfig(t, paths.store, paths.config, ts.URL)

	buildtest.MustBuildBinary("../../", paths.binary)

	logFile, err := os.OpenFile(paths.log, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	require.NoError(t, err)

	cmd := startRunnerCommand(t, paths.binary, paths.config, logFile)
	go func() {
		fmt.Printf("Executing %v\n", cmd)

		err = cmd.Run()
		require.EqualError(t, err, "signal: killed")
	}()

	waitForLogLine(r, "Time elapsed 5s")

	require.NoError(t, cmd.Process.Kill())

	cmd = startRunnerCommand(t, paths.binary, paths.config, logFile)
	go func() {
		fmt.Printf("Executing %v\n", cmd)

		err = cmd.Run()
		require.EqualError(t, err, "signal: killed")
	}()

	waitForLogLine(r, "Job (succeeded|failed)")
	require.NoError(t, cmd.Process.Kill())
}
