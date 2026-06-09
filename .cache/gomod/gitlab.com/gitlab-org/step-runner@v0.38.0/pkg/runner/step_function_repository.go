package runner

import (
	"context"
	"fmt"
	"sync"

	"gitlab.com/gitlab-org/step-runner/proto"
)

type StepFuncFinder func(stepName string) (*proto.Spec, StepFunc, error)

// StepFunc is the implementation of a builtin step function.
type StepFunc func(ctx context.Context, builtinCtx BuiltinContext) error

type stepFuncSpecDef struct {
	Spec *proto.Spec
	Def  StepFunc
}

type StepFunctionRepository struct {
	functions map[string]*stepFuncSpecDef
	lock      sync.RWMutex
}

func NewStepFunctionRepository() *StepFunctionRepository {
	return &StepFunctionRepository{
		functions: make(map[string]*stepFuncSpecDef),
	}
}

func (r *StepFunctionRepository) Register(step string, spec *proto.Spec, stepFunc StepFunc) error {
	if step == "" {
		return fmt.Errorf("register: function name cannot be empty")
	}

	if spec == nil {
		return fmt.Errorf("register: function spec is required for function %q", step)
	}

	if stepFunc == nil {
		return fmt.Errorf("register: function implementation is required for function %q", step)
	}

	r.lock.Lock()
	defer r.lock.Unlock()

	if _, ok := r.functions[step]; ok {
		return fmt.Errorf("register: function %q is already registered", step)
	}

	r.functions[step] = &stepFuncSpecDef{spec, stepFunc}
	return nil
}

func (r *StepFunctionRepository) Find(step string) (*proto.Spec, StepFunc, error) {
	r.lock.RLock()
	defer r.lock.RUnlock()

	funcSpecDef, ok := r.functions[step]
	if !ok {
		return nil, nil, fmt.Errorf("find: function %q is not registered", step)
	}

	return funcSpecDef.Spec, funcSpecDef.Def, nil
}
