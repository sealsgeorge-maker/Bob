package bldr

import (
	"bytes"
	"io"
	"testing"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
)

type GlobalContextBuilder struct {
	jobVars runner.JobVariables
	stdout  io.Writer
	stderr  io.Writer
	jobCtrl *runner.JobCtrl
	t       *testing.T
}

func GlobalContext(t *testing.T) *GlobalContextBuilder {
	return &GlobalContextBuilder{
		jobVars: JobVars(t).Build(),
		stdout:  &bytes.Buffer{},
		stderr:  &bytes.Buffer{},
		jobCtrl: runner.NewJobCtrl(0),
		t:       t,
	}
}

func (b *GlobalContextBuilder) WithStdOutputs(stdout, stderr io.Writer) *GlobalContextBuilder {
	b.stdout = stdout
	b.stderr = stderr
	return b
}

func (b *GlobalContextBuilder) WithJobVars(jobVars runner.JobVariables) *GlobalContextBuilder {
	b.jobVars = jobVars
	return b
}

func (b *GlobalContextBuilder) WithProjectDir(projDir string) *GlobalContextBuilder {
	b.jobVars = JobVars(b.t).WithProjectDir(projDir).Build()
	return b
}

func (b *GlobalContextBuilder) WithJobCtrl(jobCtrl *runner.JobCtrl) *GlobalContextBuilder {
	b.jobCtrl = jobCtrl
	return b
}

func (b *GlobalContextBuilder) Build() *runner.GlobalContext {
	return runner.NewGlobalContext(".", b.jobVars, runner.NewEmptyEnvironment(), b.stdout, b.stderr, b.jobCtrl)
}
