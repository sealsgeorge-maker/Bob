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
	"google.golang.org/protobuf/types/known/durationpb"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/test/server"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/jobs"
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
	require.Empty(t, job.Status().Message)
	require.NoError(t, job.Ctx.Err())

	_, err = apiClient.Close(t.Context(), &proto.CloseRequest{Id: rr.Id})
	require.NoError(t, err)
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

func Test_StepRunnerService_Cancelled(t *testing.T) {
	t.Run("close called before request executed", func(t *testing.T) {
		options := []func(*server.TestStepRunnerServer){
			server.WithExecutor(func(_ func()) {
				// don't call the delegate so the job is created and not executed
			}),
			server.WithJobRunExitWaitTime(time.Millisecond),
		}

		srvr := server.New(t, options...).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())

		rr := test.ProtoRunRequest(t, makeEchoStep(t, "test message"), false)
		_, err := apiClient.Run(t.Context(), rr)
		require.NoError(t, err)

		job, ok := srvr.GetJob(rr.Id)
		require.True(t, ok)

		_, err = apiClient.Close(t.Context(), &proto.CloseRequest{Id: job.ID})
		require.NoError(t, err)

		// require eventually used because job.Close has an asynchronous side effect
		require.Eventually(t, jobStatusIs(job, proto.StepResult_cancelled), time.Millisecond*500, time.Millisecond*50, "job status %s", statusName(job.Status().Status))
		require.Error(t, job.Ctx.Err())
		require.Contains(t, job.Status().Message, context.Canceled.Error())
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
		require.True(t, strings.Contains(job.Status().Message, "signal: killed") ||
			strings.Contains(job.Status().Message, "context canceled"))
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
			assert.NoError(t, job.Ctx.Err())

			stat := job.Status()
			assert.Empty(t, stat.Message)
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

func Test_StepRunnerService_FollowLogs(t *testing.T) {
	rr := test.ProtoRunRequest(t, makeEchoStep(t, "foo bar baz"), false)
	server := server.New(t).Serve()
	apiClient := proto.NewStepRunnerClient(server.NewConnection())

	bg := context.Background()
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
	require.Contains(t, logs.String(), "foo bar baz\n")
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
		assert.Empty(t, sr.Jobs[0].Message)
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
		require.Empty(t, sr.Jobs[0].Message)
	})

	t.Run("returns status of canceled job", func(t *testing.T) {
		wg := sync.WaitGroup{}
		wg.Add(1)

		options := []func(*server.TestStepRunnerServer){
			server.WithExecutor(func(delegate func()) {
				// don't call the delegate so the job is created and not executed
				wg.Done()
			}),
			server.WithJobRunExitWaitTime(time.Millisecond),
		}

		srvr := server.New(t, options...).Serve()
		apiClient := proto.NewStepRunnerClient(srvr.NewConnection())
		rr := test.ProtoRunRequest(t, makeEchoStep(t, "test message"), false)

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
		require.Contains(t, sr.Jobs[0].Message, "context canceled")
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
				assert.Contains(t, sr.Jobs[0].Message, "exec: exit status 127")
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
