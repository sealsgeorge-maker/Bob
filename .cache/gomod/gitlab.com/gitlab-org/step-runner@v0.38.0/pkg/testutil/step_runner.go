package testutil

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/di"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

type StepRunnerBuilder struct {
	t             *testing.T
	globalEnv     map[string]string
	jobVarsBldr   *bldr.JobVariablesBuilder
	log           *bytes.Buffer
	timeout       time.Duration
	containerOpts []func(*di.Container)
}

func StepRunner(t *testing.T) *StepRunnerBuilder {
	return &StepRunnerBuilder{
		t:             t,
		globalEnv:     make(map[string]string),
		jobVarsBldr:   bldr.JobVars(t),
		log:           &bytes.Buffer{},
		timeout:       20 * time.Second,
		containerOpts: make([]func(*di.Container), 0),
	}
}

func (b *StepRunnerBuilder) WithEnvKeyVal(key, value string) *StepRunnerBuilder {
	b.globalEnv[key] = value
	return b
}

func (b *StepRunnerBuilder) WithJobKeyVal(key, value string) *StepRunnerBuilder {
	b.jobVarsBldr = b.jobVarsBldr.WithValue(key, value)
	return b
}

func (b *StepRunnerBuilder) WithDebugLogs() *StepRunnerBuilder {
	return b.WithJobKeyVal(runner.LogLevelEnvName, "debug")
}

func (b *StepRunnerBuilder) RegisterStepFunc(name string, spec *proto.Spec, function runner.StepFunc) *StepRunnerBuilder {
	b.containerOpts = append(b.containerOpts, di.WithStepFunc(name, spec, function))
	return b
}

func (b *StepRunnerBuilder) Run(yaml string) (*proto.StepResult, string, error) {
	schemaSpec, schemaStep, err := schema.ReadSteps(yaml)
	require.NoError(b.t, err)

	protoSpec, err := schemaSpec.Compile()
	require.NoError(b.t, err)

	protoDef, err := schemaStep.Compile()
	require.NoError(b.t, err)

	dir, err := os.Getwd()
	require.NoError(b.t, err)

	specDef := runner.NewFunctionDescriptor(protoSpec, protoDef, dir)
	require.NoError(b.t, err)

	diContainer := di.NewContainer(b.containerOpts...)

	osEnv, err := runner.NewEnvironmentFromOS()
	require.NoError(b.t, err)

	jobVars := b.jobVarsBldr.Build()
	env, err := runner.GlobalEnvironment(osEnv, jobVars)
	require.NoError(b.t, err)

	if b.globalEnv != nil {
		env = env.AddLexicalScope(b.globalEnv)
	}

	workDir, err := os.UserHomeDir()
	require.NoError(b.t, err)

	stepLog := io.MultiWriter(b.log, os.Stdout)
	globalCtx := runner.NewGlobalContext(workDir, jobVars, env, stepLog, stepLog, runner.NewJobCtrl(0))
	params := runner.NewEmptyStepParams()

	stepParser, err := diContainer.StepParser()
	require.NoError(b.t, err)

	step, err := stepParser.Parse(globalCtx, specDef, params, runner.StepDefinedInGitLabJob)
	require.NoError(b.t, err)

	inputs := params.InputsWithDefault(specDef.SpecInputs())
	stepsCtx, err := runner.NewStepsContext(globalCtx, specDef.Dir(), inputs, globalCtx.Env())
	require.NoError(b.t, err)

	ctx, cancel := context.WithTimeout(context.Background(), b.timeout)
	defer cancel()

	ctx = log.NewContext(ctx, stepLog, stepsCtx.GetEnv(runner.LogLevelEnvName))
	run, err := step.Run(ctx, stepsCtx)

	return run, b.log.String(), err
}
