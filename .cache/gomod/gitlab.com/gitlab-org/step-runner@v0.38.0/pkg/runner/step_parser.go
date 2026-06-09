package runner

type StepParser interface {
	Parse(*GlobalContext, *FunctionDescriptor, *StepParams, StepReference) (Function, error)
}
