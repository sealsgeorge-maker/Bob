//go:build integration && kubernetes

package kubernetes_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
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

func waitForLogLine(t *testing.T, r io.Reader, line string) {
	tt := time.AfterFunc(30*time.Second, func() {
		t.Fatalf("Timed out waiting for line: %q", line)
	})
	defer tt.Stop()

	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), line) {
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

func TestFaultTolerance(t *testing.T) {
	t.Run("stop during script", func(t *testing.T) {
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
				waitForLogLine(t, r, "File is empty after 3s...")
				notify(1)
				waitForLogLine(t, r, "Sleep signal received")

				// disable the trace so it doesn't mess with our tests output
				// the sleep in the job script will make sure this gets executed before
				// the job starts printing again
				trace.SetWriter(io.Discard)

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
			waitForLogLine(t, r, "File is empty after 15s...")
			notify(2)
			waitForLogLine(t, r, "Exit signal, bye...")

			go drainBuffer(r)
		}()

		newBuild := common.NewBuild(job, build.JobStore, build.Runner)
		err = buildtest.RunBuildWithTrace(t, newBuild, trace)
		require.NoError(t, err)

		assertJobLogIntegrity(t, &fullJobLog)
	})
}
