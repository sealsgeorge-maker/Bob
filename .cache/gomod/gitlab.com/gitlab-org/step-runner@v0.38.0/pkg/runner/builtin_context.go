package runner

import (
	"context"
	"io"
	"maps"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/precond"
	"gitlab.com/gitlab-org/step-runner/proto"
)

// Compile-time check that builtinContext satisfies BuiltinContext.
var (
	_ BuiltinContext = (*builtinContext)(nil)
	_ BuiltinContext = (*StepsContext)(nil)
)

// BuiltinContext provides the execution context for builtin functions.
// It exposes only the minimal set of methods a builtin needs, preventing
// access to other steps' results or internal runner state.
type BuiltinContext interface {
	GetInput(name string, kind Kind) (*structpb.Value, error)
	GetInputWithDefault(name string, kind Kind, inputSpec map[string]*proto.Spec_Content_Input) (*structpb.Value, error)
	GetEnv(name string) string
	GetEnvs() map[string]string
	GetEnvList() []string
	LookupEnv(key string) (string, bool)
	WorkDir() string
	ProjectDir() string
	Pipe() (io.Writer, io.Writer)
	GetExportFile() string
	GetOutputFile() string
	GetJobVars() map[string]*structpb.Value
	ListenCancel(context.Context) (context.Context, context.CancelFunc)
	GracefulExitDelay() time.Duration
}

// NewBuiltinContext extracts only the data a builtin needs from a StepsContext.
// The returned value holds no reference to StepsContext or its step results.
// It does retain a reference to GlobalContext via LookupEnv so that builtins
// can see environment variables exported by prior steps.
func NewBuiltinContext(sc *StepsContext) BuiltinContext {
	precond.MustNotBeNil(sc, "builtin context requires a steps context")

	stdout, stderr := sc.Pipe()
	return &builtinContext{
		inputs:  maps.Clone(sc.inputs),
		jobVars: sc.globalCtx.Job(),
		env:     sc.env.Values(),
		// lookupEnvFn retains a reference to globalCtx, which is intentional:
		// LookupEnv must reflect the latest global environment (e.g., exported vars
		// from prior steps), matching the original StepsContext behavior.
		lookupEnvFn: sc.globalCtx.LookupEnv,
		workDir:     sc.globalCtx.WorkDir(),
		projectDir:  sc.globalCtx.ProjectDir(),
		stdout:      stdout,
		stderr:      stderr,
		exportFile:  sc.exportFile.Path(),
		outputFile:  sc.outputFile.Path(),
		jobCtrl:     sc.globalCtx.JobCtrl(),
	}
}

// builtinContext is a standalone context for builtin functions. It holds
// copied data rather than a reference to StepsContext, ensuring builtins
// cannot access step results even through reflection.
type builtinContext struct {
	inputs      map[string]*structpb.Value
	jobVars     map[string]*structpb.Value
	env         map[string]string
	lookupEnvFn func(string) (string, bool)
	workDir     string
	projectDir  string
	stdout      io.Writer
	stderr      io.Writer
	exportFile  string
	outputFile  string
	jobCtrl     *JobCtrl
}

func (b *builtinContext) GetInput(name string, kind Kind) (*structpb.Value, error) {
	return getInputWithDefault(b.inputs, name, kind, nil)
}

func (b *builtinContext) GetInputWithDefault(name string, kind Kind, inputSpec map[string]*proto.Spec_Content_Input) (*structpb.Value, error) {
	return getInputWithDefault(b.inputs, name, kind, inputSpec)
}

func (b *builtinContext) GetEnv(name string) string {
	return b.env[name]
}

func (b *builtinContext) GetEnvs() map[string]string {
	return maps.Clone(b.env)
}

func (b *builtinContext) GetEnvList() []string {
	r := make([]string, 0, len(b.env))
	for k, v := range b.env {
		r = append(r, k+"="+v)
	}
	return r
}

func (b *builtinContext) LookupEnv(key string) (string, bool) {
	return b.lookupEnvFn(key)
}

func (b *builtinContext) WorkDir() string {
	return b.workDir
}

func (b *builtinContext) ProjectDir() string {
	return b.projectDir
}

func (b *builtinContext) Pipe() (io.Writer, io.Writer) {
	return b.stdout, b.stderr
}

func (b *builtinContext) GetExportFile() string {
	return b.exportFile
}

func (b *builtinContext) GetOutputFile() string {
	return b.outputFile
}

func (b *builtinContext) GetJobVars() map[string]*structpb.Value {
	return b.jobVars
}

func (b *builtinContext) ListenCancel(ctx context.Context) (context.Context, context.CancelFunc) {
	return b.jobCtrl.ListenCancel(ctx)
}

func (b *builtinContext) GracefulExitDelay() time.Duration {
	return b.jobCtrl.GracefulExitDelay
}
