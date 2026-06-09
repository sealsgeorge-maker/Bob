package runner

import (
	"fmt"
	"io"

	"gitlab.com/gitlab-org/step-runner/pkg/precond"
)

type GlobalContext struct {
	workDir string
	job     JobVariables
	env     *Environment
	stdout  io.Writer
	stderr  io.Writer
	jobCtrl *JobCtrl
}

func NewGlobalContext(workDir string, job JobVariables, env *Environment, stdout, stderr io.Writer, jobCtrl *JobCtrl) *GlobalContext {
	precond.MustNotBeNil(env, "global context must have an environment")
	precond.MustNotBeNil(jobCtrl, "global context must have a JobCtrl")

	return &GlobalContext{
		workDir: workDir,
		job:     job,
		env:     env,
		stdout:  stdout,
		stderr:  stderr,
		jobCtrl: jobCtrl,
	}
}

func (gc *GlobalContext) WorkDir() string {
	return gc.workDir
}

func (gc *GlobalContext) Job() JobVariables {
	return gc.job
}

func (gc *GlobalContext) ProjectDir() string {
	return gc.job.ProjectDir()
}

func (gc *GlobalContext) Env() *Environment {
	return gc.env
}

func (gc *GlobalContext) EnvWithLexicalScope(envVars map[string]string) *Environment {
	return gc.env.AddLexicalScope(envVars)
}

func (gc *GlobalContext) AddGlobalEnv(env *Environment) {
	gc.env.Mutate(env)
}

func (gc *GlobalContext) Pipe() (io.Writer, io.Writer) {
	return gc.stdout, gc.stderr
}

func (gc *GlobalContext) Logf(format string, v ...any) error {
	_, err := fmt.Fprintf(gc.stdout, format, v...)
	if err != nil {
		return fmt.Errorf("writing to stdout: %w", err)
	}

	return nil
}

func (gc *GlobalContext) LookupEnv(key string) (string, bool) {
	val, exists := gc.env.Values()[key]
	return val, exists
}

// JobCtrl returns the process lifecycle controls for the job.
func (gc *GlobalContext) JobCtrl() *JobCtrl {
	return gc.jobCtrl
}
