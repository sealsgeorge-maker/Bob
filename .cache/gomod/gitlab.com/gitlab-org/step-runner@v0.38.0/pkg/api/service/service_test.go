package service_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/pkg/api"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test/server"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/jobs"
	service "gitlab.com/gitlab-org/step-runner/pkg/api/service"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func echoStep(t *testing.T, name, text string) string {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")
	return fmt.Sprintf(`spec: {}
---
run:
  - name: %s
    func: %s
    inputs:
      echo: %s
`, name, echoStepPath, text)
}

func failingStep(t *testing.T, name string) string {
	failingStepPath := bldr.Project(t).Resource("integration_test/steps/exit")

	return fmt.Sprintf(`spec: {}
---
run:
  - name: %s
    func: %s
    inputs:
      code: 127
`, name, failingStepPath)
}

func sleepStep(t *testing.T, name string, seconds int) string {
	sleepStepPath := bldr.Project(t).Resource("integration_test/steps/sleep")

	return fmt.Sprintf(`spec: {}
---
run:
  - name: %s
    func: %s
    inputs:
      seconds: %d
`, name, sleepStepPath, seconds)
}

var (
	nonAlphaNumericRe = regexp.MustCompile("[^a-zA-Z0-9_]+")
	whitespaceRe      = regexp.MustCompile(`\s+`)
)

func makeEchoStep(t *testing.T, text string) string {
	stepName := whitespaceRe.ReplaceAllString(t.Name(), "_")
	stepName = nonAlphaNumericRe.ReplaceAllString(stepName, "")

	return echoStep(t, stepName, text)
}

func makeFailingStep(t *testing.T) string {
	stepName := whitespaceRe.ReplaceAllString(t.Name(), "_")
	stepName = nonAlphaNumericRe.ReplaceAllString(stepName, "")

	return failingStep(t, stepName)
}

func makeSleepStep(t *testing.T, seconds int) string {
	stepName := whitespaceRe.ReplaceAllString(t.Name(), "_")
	stepName = nonAlphaNumericRe.ReplaceAllString(stepName, "")

	return sleepStep(t, stepName, seconds)
}

func jobFinished(j *jobs.Job) func() bool {
	return func() bool {
		stat := j.Status()
		return stat.Status == proto.StepResult_success || stat.Status == proto.StepResult_failure || stat.Status == proto.StepResult_cancelled
	}
}

func jobStatusIs(j *jobs.Job, status proto.StepResult_Status) func() bool {
	return func() bool {
		return j.Status().Status == status
	}
}

func Test_StepRunnerService_Run_Success(t *testing.T) {
	rr := test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)

	srvr := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

	_, err := apiClient.Run(t.Context(), rr)
	require.NoError(t, err)

	job, ok := srvr.GetJob(rr.Id)
	require.True(t, ok)
	require.Equal(t, statusName(proto.StepResult_success), statusName(job.Status().Status))

	require.Nil(t, job.Status().Error)

	_, err = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id})
	require.NoError(t, err)
	require.Error(t, job.Ctx.Err())
	require.NoDirExists(t, job.TmpDir)

	// the job was removed from the map of jobs
	_, ok = srvr.GetJob(rr.Id)
	require.False(t, ok)
}

func Test_StepRunnerService_Run_Invalid_Timeout(t *testing.T) {
	rr := test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)
	rr.Job = &proto.Job{Timeout: durationpb.New(-time.Second)}

	srvr := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

	_, err := apiClient.Run(t.Context(), rr)
	require.ErrorContains(t, err, "invalid job timeout -1s")
}

func Test_StepRunnerService_Run_Invalid_GracefulExitTimeout(t *testing.T) {
	rr := test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)
	rr.Job.GracefulExitTimeout = durationpb.New(-time.Second)

	srvr := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

	_, err := apiClient.Run(t.Context(), rr)
	require.ErrorContains(t, err, "invalid graceful exit timeout -1s")
}

func Test_StepRunnerService_Run_Timeout(t *testing.T) {
	rr := test.ProtoRunRequest(t, makeSleepStep(t, 1), false)
	rr.Job = &proto.Job{Timeout: durationpb.New(time.Millisecond * 500)}

	srvr := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

	//nolint: errcheck
	defer apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id})

	_, err := apiClient.Run(t.Context(), rr)
	require.NoError(t, err)

	job, ok := srvr.GetJob(rr.Id)
	require.True(t, ok)

	// require eventually used because job.Close has an asynchronous side effect
	require.Eventually(t, jobStatusIs(job, proto.StepResult_cancelled), time.Millisecond*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))
	require.Error(t, job.Ctx.Err())
}

func Test_StepRunnerService_Run(t *testing.T) {
	t.Run("job has unspecified status before running", func(t *testing.T) {
		ctx := context.Background()
		wg := sync.WaitGroup{}
		wg.Add(1)

		executor := func(_ func()) { wg.Done() }
		srvr := server.New(t, server.WithExecutor(executor)).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

		rr := test.ProtoRunRequest(t, makeEchoStep(t, "yes we can!!!"), false)
		t.Cleanup(func() { _, _ = apiClient.Close(ctx, &proto.CloseRequest{Id: rr.Id}) })

		go func() {
			_, err := apiClient.Run(ctx, rr)
			require.NoError(t, err)
		}()

		wg.Wait()
		job, ok := srvr.GetJob(rr.Id)
		require.True(t, ok)
		require.Equal(t, statusName(proto.StepResult_unspecified), statusName(job.Status().Status))
	})
}

func Test_StepRunnerService_Close(t *testing.T) {
	t.Run("close called before request executed", func(t *testing.T) {
		options := []func(*server.TestStepRunnerServer){
			server.WithExecutor(func(_ func()) {
				// don't call the delegate so the job is created and not executed
			}),
		}

		srvr := server.New(t, options...).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

		rr := test.ProtoRunRequest(t, makeEchoStep(t, "test message"), false)
		rr.Job.GracefulExitTimeout = durationpb.New(time.Millisecond)
		_, err := apiClient.Run(t.Context(), rr)
		require.NoError(t, err)

		job, ok := srvr.GetJob(rr.Id)
		require.True(t, ok)

		_, err = apiClient.Close(t.Context(), &proto.CloseRequest{Id: job.ID})
		require.NoError(t, err)

		// require eventually used because job.Close has an asynchronous side effect
		require.Eventually(t, jobStatusIs(job, proto.StepResult_cancelled), time.Millisecond*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))
		require.Error(t, job.Ctx.Err())
		require.Contains(t, job.Status().Error.Message, context.Canceled.Error())
	})

	t.Run("close called before request finishes", func(t *testing.T) {
		// Windows handles process termination differently - killed processes exit with
		// failure status rather than being marked as cancelled via signal handling.
		// This test specifically validates Unix signal-based cancellation behavior.
		if runtime.GOOS == "windows" {
			t.Skip("Signal-based cancellation testing not applicable on Windows")
		}

		wg := sync.WaitGroup{}
		wg.Add(1)

		// run job in a goroutine, as usual. WaitGroup is used to halt the test
		// so the assert eventually starts closer to when the job is started
		executor := server.WithExecutor(func(delegate func()) {
			go delegate()
			wg.Done()
		})

		srvr := server.New(t, executor).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

		// run a step that takes a long time to minimize chances of it finishing before being cancelled
		rr := test.ProtoRunRequest(t, makeSleepStep(t, 5), false)
		_, err := apiClient.Run(t.Context(), rr)
		require.NoError(t, err)

		job, ok := srvr.GetJob(rr.Id)
		require.True(t, ok)

		wg.Wait()
		_, _ = apiClient.Close(t.Context(), &proto.CloseRequest{Id: job.ID})

		require.Eventually(t, jobStatusIs(job, proto.StepResult_cancelled), time.Second*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))
		require.Error(t, job.Ctx.Err())

		// the variability here is due to Go's Cmd.Start checking if the context has an error before starting the process
		require.True(t, strings.Contains(job.Status().Error.Message, "signal: killed") ||
			strings.Contains(job.Status().Error.Message, "context canceled"))
	})
}

func Test_StepRunnerService_Run_Vars(t *testing.T) {
	echoStepPath := bldr.Project(t).Resource("integration_test/steps/echo")

	tests := map[string]struct {
		jobWorkDir bool
		stepYAML   string
		setup      func(*proto.RunRequest)
	}{
		"env vars": {
			stepYAML: fmt.Sprintf(`spec: {}
---
run:
  - name: write_env_vars
    func: %s
    inputs:
      echo: ${{ env.BAR }}`, echoStepPath),
			setup: func(rr *proto.RunRequest) {
				rr.Env = map[string]string{
					"FOO": "blammo.txt",
					"BAR": "foobarbaz",
				}
			},
		},
		"job vars": {
			jobWorkDir: true,
			stepYAML: fmt.Sprintf(`spec: {}
---
run:
  - name: write_job_vars
    func: %s
    inputs:
      echo: ${{ vars.BAR }}`, echoStepPath),
			setup: func(rr *proto.RunRequest) {
				rr.Job.Variables = []*proto.Variable{
					{Key: "FOO", Value: "blammo.txt"},
					{Key: "BAR", Value: "foobarbaz"},
				}
			},
		},
		"job file vars": {
			jobWorkDir: true,
			stepYAML: fmt.Sprintf(`spec: {}
---
run:
  - name: write_job_file_vars
    func: %s
    inputs:
      echo: ${{ vars.BAR }}`, echoStepPath),
			setup: func(rr *proto.RunRequest) {
				rr.Job.Variables = []*proto.Variable{
					{Key: "FOO", Value: "blammo.txt"},
					{Key: "BAR", Value: "foobarbaz", File: true},
				}
			},
		},
	}

	server := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(server.NewConnection())

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rr := test.ProtoRunRequest(t, tt.stepYAML, tt.jobWorkDir)
			tt.setup(rr)

			_, err := apiClient.Run(t.Context(), rr)
			require.NoError(t, err)

			job, ok := server.GetJob(rr.Id)
			require.True(t, ok)

			assert.Eventually(t, jobFinished(job), time.Millisecond*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))
			assert.Equal(t, proto.StepResult_success, job.Status().Status)

			stat := job.Status()
			assert.Nil(t, stat.Error)
			assert.Equal(t, statusName(proto.StepResult_success), statusName(stat.Status))

			// For echo_text, we verify the variable interpolation worked by checking the logs contain the interpolated value
			var buf bytes.Buffer
			err = job.FollowLogs(t.Context(), 0, &buf)
			assert.NoError(t, err)

			if name == "job file vars" {
				// For file variables, ${{ vars.BAR }} gets interpolated to the file path, not the content
				// We verify that the path contains the job ID or temp directory structure
				assert.Contains(t, buf.String(), "step-runner-output")
				assert.Contains(t, buf.String(), "BAR")
			} else {
				// For regular variables, check that the value was interpolated correctly
				assert.Contains(t, buf.String(), "foobarbaz")
			}

			_, err = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id})
			require.NoError(t, err)
			assert.Error(t, job.Ctx.Err())
			assert.NoDirExists(t, job.TmpDir)
		})
	}
}

func Test_StepRunnerService_Run_DuplicateID(t *testing.T) {
	srvr := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())
	t.Cleanup(func() { _, _ = apiClient.Close(t.Context(), &proto.CloseRequest{}) })

	rr := test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)

	_, err := apiClient.Run(t.Context(), rr)
	require.NoError(t, err)

	_, err = apiClient.Run(t.Context(), rr)
	require.NoError(t, err)
}

func Test_StepRunnerService_Close_BadID(t *testing.T) {
	server := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(server.NewConnection())

	bg := context.Background()
	_, err := apiClient.Close(bg, &proto.CloseRequest{Id: "4130"})
	require.NoError(t, err)
}

func Test_StepRunnerService_Cancel_BadID(t *testing.T) {
	srvr := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

	_, err := apiClient.Cancel(t.Context(), &proto.CancelRequest{Id: "4130"})
	require.NoError(t, err)
}

func Test_StepRunnerService_Cancel(t *testing.T) {
	wg := sync.WaitGroup{}
	wg.Add(1)

	executor := server.WithExecutor(func(delegate func()) {
		go delegate()
		wg.Done()
	})

	srvr := server.New(t, executor).Serve()
	apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

	// Use a sleep that is much longer than the expected graceful-exit time so that
	// the only way to reach `cancelled` within the Eventually window is via the
	// Cancel RPC, not the sleep completing on its own.
	rr := test.ProtoRunRequest(t, makeSleepStep(t, 30), false)
	rr.Job.GracefulExitTimeout = durationpb.New(time.Second * 2)
	_, err := apiClient.Run(t.Context(), rr)
	require.NoError(t, err)

	job, ok := srvr.GetJob(rr.Id)
	require.True(t, ok)

	t.Cleanup(func() { job.Close() })

	wg.Wait()
	cancelStart := time.Now()
	_, err = apiClient.Cancel(t.Context(), &proto.CancelRequest{Id: rr.Id})
	require.NoError(t, err)

	require.Eventually(t, jobStatusIs(job, proto.StepResult_cancelled), time.Second*5, time.Millisecond*50,
		"job status %s", statusName(job.Status().Status))

	// The sleep would run for 30 seconds, so reaching `cancelled` quickly proves
	// that cancellation (not natural completion) terminated the step.
	require.Less(t, time.Since(cancelStart), time.Second*10,
		"job should have been cancelled promptly, not waited for sleep to complete")
}

func Test_StepRunnerService_FollowLogs(t *testing.T) {
	rr := test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)
	server := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(server.NewConnection())

	bg := t.Context()
	_, err := apiClient.Run(bg, rr)
	require.NoError(t, err)

	stream, err := apiClient.FollowLogs(bg, &proto.FollowLogsRequest{Id: rr.Id})
	require.NoError(t, err)

	logs := bytes.Buffer{}
	reachedEOF := false

	for {
		p, ierr := stream.Recv()
		if errors.Is(ierr, io.EOF) {
			reachedEOF = true
			break
		}
		logs.Write(p.Data)
		require.NoError(t, ierr)
	}

	_, err = apiClient.Close(bg, &proto.CloseRequest{Id: rr.Id})
	require.NoError(t, err)

	require.True(t, reachedEOF)
	require.Contains(t, logs.String(), "Running step name=Test_StepRunnerService_FollowLogs")
	require.Contains(t, logs.String(), "foo bar baz")
}

func Test_StepRunnerService_Status(t *testing.T) {
	t.Run("returns status of successful job", func(t *testing.T) {
		srvr := server.New(t).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())
		rr := test.ProtoRunRequest(t, makeEchoStep(t, "test message"), false)

		_, err := apiClient.Run(t.Context(), rr)
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id}) })

		sr, err := apiClient.Status(t.Context(), &proto.StatusRequest{Id: rr.Id})
		require.NoError(t, err)
		assert.Len(t, sr.Jobs, 1)
		assert.Equal(t, rr.Id, sr.Jobs[0].Id)
		assert.Equal(t, statusName(proto.StepResult_success), statusName(sr.Jobs[0].Status))
		assert.NotNil(t, sr.Jobs[0].StartTime)
		assert.NotNil(t, sr.Jobs[0].EndTime)
		assert.Nil(t, sr.Jobs[0].Error)
	})

	t.Run("returns status of running job", func(t *testing.T) {
		wg := sync.WaitGroup{}
		wg.Add(1)

		options := []func(*server.TestStepRunnerServer){
			server.WithExecutor(func(delegate func()) {
				// don't call the delegate so the job is created and not executed
				wg.Done()
				delegate()
			}),
		}

		srvr := server.New(t, options...).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())
		rr := test.ProtoRunRequest(t, makeSleepStep(t, 10), false)

		t.Cleanup(func() { _, _ = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id}) })

		go func() {
			_, _ = apiClient.Run(t.Context(), rr)
		}()

		wg.Wait()

		job, ok := srvr.GetJob(rr.Id)
		require.True(t, ok)
		require.Eventually(t, jobStatusIs(job, proto.StepResult_running), time.Millisecond*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))

		sr, err := apiClient.Status(t.Context(), &proto.StatusRequest{})
		require.NoError(t, err)
		require.Len(t, sr.Jobs, 1)
		require.Equal(t, statusName(proto.StepResult_running), statusName(sr.Jobs[0].Status))
		require.Equal(t, rr.Id, sr.Jobs[0].Id)
		require.NotNil(t, sr.Jobs[0].StartTime)
		require.Nil(t, sr.Jobs[0].EndTime)
		require.Nil(t, sr.Jobs[0].Error)
	})

	t.Run("returns status of canceled job", func(t *testing.T) {
		wg := sync.WaitGroup{}
		wg.Add(1)

		options := []func(*server.TestStepRunnerServer){
			server.WithExecutor(func(delegate func()) {
				// don't call the delegate so the job is created and not executed
				wg.Done()
			}),
		}

		srvr := server.New(t, options...).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())
		rr := test.ProtoRunRequest(t, makeEchoStep(t, "test message"), false)
		rr.Job.GracefulExitTimeout = durationpb.New(time.Millisecond)

		t.Cleanup(func() { _, _ = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id}) })

		go func() {
			_, err := apiClient.Run(t.Context(), rr)
			require.NoError(t, err)
		}()

		wg.Wait()

		job, ok := srvr.GetJob(rr.Id)
		require.True(t, ok)

		job.Close()

		// require eventually used because job.Close has an asynchronous side effect
		require.Eventually(t, jobStatusIs(job, proto.StepResult_cancelled), time.Millisecond*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))

		sr, err := apiClient.Status(t.Context(), &proto.StatusRequest{})
		require.NoError(t, err)
		require.Equal(t, statusName(proto.StepResult_cancelled), statusName(sr.Jobs[0].Status))
		require.Contains(t, sr.Jobs[0].Error.Message, "context canceled")
	})

	type spec struct {
		options     []func(*server.TestStepRunnerServer)
		runRequests func(*testing.T) []*proto.RunRequest
		validate    func(*testing.T, *spec, []*proto.RunRequest, *server.TestStepRunnerServer, proto.StepRunnerClient)
	}
	tests := map[string]spec{
		"multiple jobs, no ids in request": {
			runRequests: func(t *testing.T) []*proto.RunRequest {
				return []*proto.RunRequest{
					test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false),
					test.ProtoRunRequest(t, makeEchoStep(t, "bling blang blong"), false),
				}
			},
			validate: func(t *testing.T, s *spec, rrs []*proto.RunRequest, srvr *server.TestStepRunnerServer, apiClient proto.StepRunnerClient) {
				// Wait for both jobs to finish to ensure they're both registered and visible in status
				j1, ok := srvr.GetJob(rrs[0].Id)
				require.True(t, ok)
				j2, ok := srvr.GetJob(rrs[1].Id)
				require.True(t, ok)

				assert.Eventually(t, jobFinished(j1), time.Second*20, time.Millisecond*50, "job1 status %s", statusName(j1.Status().Status))
				assert.Eventually(t, jobFinished(j2), time.Second*20, time.Millisecond*50, "job2 status %s", statusName(j2.Status().Status))

				sr, err := apiClient.Status(context.Background(), &proto.StatusRequest{})
				require.NoError(t, err)
				assert.Len(t, sr.Jobs, 2)
				ids := []string{rrs[0].Id, rrs[1].Id}
				assert.Contains(t, ids, sr.Jobs[0].Id)
				assert.Contains(t, ids, sr.Jobs[1].Id)
			},
		},
		"multiple jobs, single id in request": {
			runRequests: func(t *testing.T) []*proto.RunRequest {
				return []*proto.RunRequest{
					test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false),
					test.ProtoRunRequest(t, makeEchoStep(t, "bling blang blong"), false),
				}
			},
			validate: func(t *testing.T, s *spec, rrs []*proto.RunRequest, srvr *server.TestStepRunnerServer, apiClient proto.StepRunnerClient) {
				rr := rrs[1]
				sr, err := apiClient.Status(context.Background(), &proto.StatusRequest{Id: rr.Id})
				require.NoError(t, err)
				assert.Len(t, sr.Jobs, 1)
				assert.Equal(t, rr.Id, sr.Jobs[0].Id)
			},
		},
		"bad id in request": {
			runRequests: func(t *testing.T) []*proto.RunRequest {
				return []*proto.RunRequest{test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)}
			},
			validate: func(t *testing.T, s *spec, runRequests []*proto.RunRequest, srvr *server.TestStepRunnerServer, apiClient proto.StepRunnerClient) {
				sr, err := apiClient.Status(context.Background(), &proto.StatusRequest{Id: "blablabla"})
				assert.Error(t, err)
				assert.Nil(t, sr)
			},
		},
		"single job failed": {
			runRequests: func(t *testing.T) []*proto.RunRequest {
				return []*proto.RunRequest{test.ProtoRunRequest(t, makeFailingStep(t), false)}
			},
			validate: func(t *testing.T, s *spec, rrs []*proto.RunRequest, srvr *server.TestStepRunnerServer, apiClient proto.StepRunnerClient) {
				rr := rrs[0]
				j, ok := srvr.GetJob(rr.Id)
				require.True(t, ok)

				assert.Eventually(t, jobFinished(j), time.Second*20, time.Millisecond*50, "job status %s", statusName(j.Status().Status))

				sr, err := apiClient.Status(context.Background(), &proto.StatusRequest{Id: rr.Id})
				assert.NoError(t, err)
				assert.Equal(t, statusName(proto.StepResult_failure), statusName(sr.Jobs[0].Status))
				assert.Contains(t, sr.Jobs[0].Error.Message, "exec: exit status 127")
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			srvr := server.New(t, tt.options...).Serve()
			apiClient := proto.NewStepRunnerClient(srvr.NewConnection())
			rrs := tt.runRequests(t)

			for _, rr := range rrs {

				_, err := apiClient.Run(t.Context(), rr)
				require.NoError(t, err)
				t.Cleanup(func() { _, _ = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id}) })
			}

			tt.validate(t, &tt, rrs, srvr, apiClient)
		})
	}
}

func statusName(status proto.StepResult_Status) string {
	return proto.StepResult_Status_name[int32(status)]
}

func Test_errBadJobID_IsNotFound(t *testing.T) {
	svc := service.New(nil, runner.NewEmptyEnvironment())

	_, err := svc.Status(context.Background(), &proto.StatusRequest{Id: "nonexistent"})

	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func Test_getGracefulExitTimeout(t *testing.T) {
	t.Run("returns default when request is nil", func(t *testing.T) {
		d, err := service.GetGracefulExitTimeout(nil)
		require.NoError(t, err)
		assert.Equal(t, api.DefaultGracefulExitTimeout, d)
	})

	t.Run("returns default when field is nil", func(t *testing.T) {
		rr := &proto.Job{}
		d, err := service.GetGracefulExitTimeout(rr)
		require.NoError(t, err)
		assert.Equal(t, api.DefaultGracefulExitTimeout, d)
	})

	t.Run("returns error when duration is zero", func(t *testing.T) {
		rr := &proto.Job{GracefulExitTimeout: durationpb.New(0)}
		_, err := service.GetGracefulExitTimeout(rr)
		require.ErrorContains(t, err, "invalid graceful exit timeout 0s")
	})

	t.Run("returns error when duration is negative", func(t *testing.T) {
		rr := &proto.Job{GracefulExitTimeout: durationpb.New(-5 * time.Second)}
		_, err := service.GetGracefulExitTimeout(rr)
		require.ErrorContains(t, err, "invalid graceful exit timeout -5s")
	})

	t.Run("returns custom value when set", func(t *testing.T) {
		rr := &proto.Job{GracefulExitTimeout: durationpb.New(10 * time.Second)}
		d, err := service.GetGracefulExitTimeout(rr)
		require.NoError(t, err)
		assert.Equal(t, 10*time.Second, d)
	})
}

func Test_MaskedVariableValues(t *testing.T) {
	t.Run("nil job", func(t *testing.T) {
		assert.Nil(t, service.MaskedVariableValues(nil))
	})

	t.Run("filters by masked, skips file vars and empties", func(t *testing.T) {
		job := &proto.Job{Variables: []*proto.Variable{
			{Key: "PUBLIC", Value: "open", Masked: false},
			{Key: "SECRET", Value: "hunter2", Masked: true},
			{Key: "FILE_SECRET", Value: "filebody", Masked: true, File: true},
			{Key: "EMPTY_SECRET", Value: "", Masked: true},
			{Key: "OTHER_SECRET", Value: "topsecret", Masked: true},
		}}
		assert.Equal(t, []string{"hunter2", "topsecret"}, service.MaskedVariableValues(job))
	})

	t.Run("returns nil when no masked variables", func(t *testing.T) {
		job := &proto.Job{Variables: []*proto.Variable{{Key: "X", Value: "y"}}}
		assert.Nil(t, service.MaskedVariableValues(job))
	})
}
