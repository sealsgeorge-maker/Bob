// Package service implements the gRPC API declared in ../../../proto/step.proto
package service

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"gitlab.com/gitlab-org/step-runner/pkg/api"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/jobs"
	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/variables"
	"gitlab.com/gitlab-org/step-runner/pkg/internal/syncmap"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/function"
	"gitlab.com/gitlab-org/step-runner/proto"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

type errBadJobID struct{ id string }

func (e *errBadJobID) Error() string { return fmt.Sprintf("no job with id %q", e.id) }

func (e *errBadJobID) GRPCStatus() *status.Status {
	return status.New(codes.NotFound, e.Error())
}

var executeAsync = func(delegate func()) { go delegate() }

// StepRunnerService implements the gRPC StepRunner service.
type StepRunnerService struct {
	proto.StepRunnerServer
	stepParser runner.StepParser

	env     *runner.Environment
	jobs    *syncmap.SyncMap[string, *jobs.Job]
	execute func(delegate func())
}

func New(stepParser runner.StepParser, env *runner.Environment, options ...func(*StepRunnerService)) *StepRunnerService {
	svc := &StepRunnerService{
		stepParser: stepParser,
		env:        env,
		jobs:       syncmap.New[string, *jobs.Job](),
		execute:    executeAsync,
	}

	for _, option := range options {
		option(svc)
	}

	return svc
}

// Run parses, prepares, and initiates execution of a RunRequest.
func (s *StepRunnerService) Run(ctx context.Context, request *proto.RunRequest) (response *proto.RunResponse, err error) {
	if _, ok := s.jobs.Get(request.Id); ok {
		return &proto.RunResponse{}, nil
	}

	specDef, err := s.loadSteps(request.Steps, request)
	if err != nil {
		return nil, fmt.Errorf("loading step: %w", err)
	}

	timeout, err := getJobTimeout(request.Job)
	if err != nil {
		return nil, err
	}

	gracefulExitTimeout, err := getGracefulExitTimeout(request.Job)
	if err != nil {
		return nil, err
	}

	jobCtrl := runner.NewJobCtrl(gracefulExitTimeout)
	job, err := jobs.New(
		request.Id, specDef.Dir(), timeout, jobCtrl,
		jobs.WithMaskedPhrases(maskedVariableValues(request.Job)),
	)
	if err != nil {
		return nil, fmt.Errorf("initializing request: %w", err)
	}

	defer func() {
		if err != nil {
			job.Close()
		}
	}()

	jobVars, err := variables.Prepare(request.Job, job.TmpDir)
	if err != nil {
		return nil, fmt.Errorf("preparing environment: %w", err)
	}

	env, err := runner.GlobalEnvironment(s.env, jobVars)
	if err != nil {
		return nil, fmt.Errorf("initializing global environment: %w", err)
	}

	globalCtxEnv := env.AddLexicalScope(request.Env)
	stdout, stderr := job.Logs()
	globCtx := runner.NewGlobalContext(job.WorkDir, jobVars, globalCtxEnv, stdout, stderr, jobCtrl)

	params := runner.NewEmptyStepParams()
	step, err := s.stepParser.Parse(globCtx, specDef, params, runner.StepDefinedInGitLabJob)
	if err != nil {
		return nil, fmt.Errorf("failed to start step-runner service: %w", err)
	}

	inputs := params.InputsWithDefault(specDef.SpecInputs())
	stepsCtx, err := runner.NewStepsContext(globCtx, specDef.Dir(), inputs, globCtx.Env())
	if err != nil {
		return nil, err
	}

	// actually execute the steps request
	s.jobs.Put(request.Id, job)
	s.execute(func() { job.Run(stepsCtx, function.WithPanicRecovery(step)) })
	return &proto.RunResponse{}, nil
}

func getJobTimeout(job *proto.Job) (time.Duration, error) {
	if job == nil || !job.Timeout.IsValid() {
		return api.DefaultJobTimeout, nil
	}

	d := job.Timeout.AsDuration()
	if d <= 0 {
		return -1, fmt.Errorf("invalid job timeout %s", d)
	}
	return d, nil
}

// maskedVariableValues returns values of CI variables marked
// masked=true, skipping file-type and empty values.
func maskedVariableValues(job *proto.Job) []string {
	if job == nil {
		return nil
	}
	var phrases []string
	for _, v := range job.Variables {
		if v == nil || !v.Masked || v.File {
			continue
		}
		if v.Value == "" {
			continue
		}
		phrases = append(phrases, v.Value)
	}
	return phrases
}

func getGracefulExitTimeout(job *proto.Job) (time.Duration, error) {
	if job == nil || !job.GracefulExitTimeout.IsValid() {
		return api.DefaultGracefulExitTimeout, nil
	}

	d := job.GracefulExitTimeout.AsDuration()
	if d <= 0 {
		return -1, fmt.Errorf("invalid graceful exit timeout %s", d)
	}
	return d, nil
}

func (s *StepRunnerService) loadSteps(stepsStr string, request *proto.RunRequest) (*runner.FunctionDescriptor, error) {
	spec, step, err := schema.ReadSteps(stepsStr)
	if err != nil {
		return nil, fmt.Errorf("reading steps %q: %w", stepsStr, err)
	}
	protoSpec, err := spec.Compile()
	if err != nil {
		return nil, fmt.Errorf("compiling steps: %w", err)
	}
	protoDef, err := step.Compile()
	if err != nil {
		return nil, fmt.Errorf("compiling steps: %w", err)
	}

	dir := request.WorkDir
	if request.Job != nil && request.Job.BuildDir != "" {
		dir = request.Job.BuildDir
	}

	return runner.NewFunctionDescriptor(protoSpec, protoDef, dir), nil
}

func (s *StepRunnerService) Cancel(_ context.Context, request *proto.CancelRequest) (*proto.CancelResponse, error) {
	job, ok := s.jobs.Get(request.Id)
	if ok {
		job.Cancel()
	}

	return &proto.CancelResponse{}, nil
}

func (s *StepRunnerService) Close(_ context.Context, request *proto.CloseRequest) (*proto.CloseResponse, error) {
	job, ok := s.jobs.Get(request.Id)
	if ok {
		job.Close()
		s.jobs.Remove(request.Id)
	}

	return &proto.CloseResponse{}, nil
}

// toIOWriter can be used to "cast" a func([]byte)(int, error) to an io.Writer.
type toIOWriter func([]byte) (int, error)

func (w toIOWriter) Write(p []byte) (int, error) { return w(p) }

func (s *StepRunnerService) FollowLogs(request *proto.FollowLogsRequest, writer proto.StepRunner_FollowLogsServer) error {
	job, ok := s.jobs.Get(request.Id)
	if !ok {
		return &errBadJobID{id: request.Id}
	}

	return job.FollowLogs(writer.Context(), request.Offset, toIOWriter(func(p []byte) (int, error) {
		err := writer.Send(&proto.FollowLogsResponse{Data: p})
		if err != nil {
			return 0, err
		}

		return len(p), nil
	}))
}

func (s *StepRunnerService) Status(ctx context.Context, request *proto.StatusRequest) (*proto.StatusResponse, error) {
	var stats []*proto.Status
	if request.Id != "" {
		job, ok := s.jobs.Get(request.Id)
		if !ok {
			return nil, &errBadJobID{id: request.Id}
		}
		stats = append(stats, job.Status())
	} else {
		for _, j := range s.jobs.All() {
			stats = append(stats, j.Status())
		}
	}

	return &proto.StatusResponse{Jobs: stats}, nil
}

func WithExecutor(executor func(delegate func())) func(service *StepRunnerService) {
	return func(service *StepRunnerService) {
		service.execute = executor
	}
}
