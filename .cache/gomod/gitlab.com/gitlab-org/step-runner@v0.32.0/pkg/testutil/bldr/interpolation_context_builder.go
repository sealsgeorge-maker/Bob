package bldr

import (
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
)

type InterpolationCtxBuilder struct {
	env         map[string]string
	workDir     string
	outputFile  string
	exportFile  string
	funcDir     string
	inputs      map[string]*structpb.Value
	jobVars     map[string]*structpb.Value
	stepResults map[string]*expression.StepResultView
}

func InterpolationCtx() *InterpolationCtxBuilder {
	return &InterpolationCtxBuilder{
		env:         map[string]string{},
		workDir:     "work.dir",
		outputFile:  "/files/output",
		exportFile:  "/files/export",
		funcDir:     "func.dir",
		inputs:      map[string]*structpb.Value{},
		jobVars:     map[string]*structpb.Value{},
		stepResults: map[string]*expression.StepResultView{},
	}
}

func (bldr *InterpolationCtxBuilder) WithEnv(env map[string]string) *InterpolationCtxBuilder {
	bldr.env = env
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithEnvVar(name, value string) *InterpolationCtxBuilder {
	bldr.env[name] = value
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithWorkDir(workDir string) *InterpolationCtxBuilder {
	bldr.workDir = workDir
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithOutputFile(outputFile string) *InterpolationCtxBuilder {
	bldr.outputFile = outputFile
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithExportFile(exportFile string) *InterpolationCtxBuilder {
	bldr.exportFile = exportFile
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithFuncDir(funcDir string) *InterpolationCtxBuilder {
	bldr.funcDir = funcDir
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithInputs(inputs map[string]*structpb.Value) *InterpolationCtxBuilder {
	bldr.inputs = inputs
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithJobVars(jobVars map[string]*structpb.Value) *InterpolationCtxBuilder {
	bldr.jobVars = jobVars
	return bldr
}

func (bldr *InterpolationCtxBuilder) WithStepResults(stepResults map[string]*expression.StepResultView) *InterpolationCtxBuilder {
	bldr.stepResults = stepResults
	return bldr
}

func (bldr *InterpolationCtxBuilder) Build() *expression.InterpolationContext {
	return &expression.InterpolationContext{
		Env:         bldr.env,
		ExportFile:  bldr.exportFile,
		Inputs:      bldr.inputs,
		Vars:        bldr.jobVars,
		OutputFile:  bldr.outputFile,
		FuncDir:     bldr.funcDir,
		StepResults: bldr.stepResults,
		WorkDir:     bldr.workDir,
	}
}
