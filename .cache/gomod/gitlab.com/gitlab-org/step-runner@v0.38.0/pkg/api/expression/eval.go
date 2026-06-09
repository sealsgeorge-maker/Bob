package expression

import (
	"gitlab.com/gitlab-org/moa"
	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/stdlib"
	"gitlab.com/gitlab-org/moa/value"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
)

const (
	// Sensitive can be used as a sensitive marker on values
	Sensitive = 1 << iota
)

type Input struct {
	Key   string
	Value value.Value
}

func (i Input) Sensitive() bool {
	return i.Value.HasMarks(Sensitive)
}

func (i Input) MarkSensitive() Input {
	return Input{
		Key:   i.Key,
		Value: i.Value.WithMarks(Sensitive),
	}
}

type Evaluator struct {
	env *stdlib.Env
}

// NewEvaluator creates a new Evaluator for input evaluations.
//
// Use the Eval method to evaluate the provided inputs in some text.
// Sensitive inputs can be marked with the Sensitive mark defined
// in this package.
func NewEvaluator(inputsMap value.Value) (*Evaluator, error) {
	env := expression.NewEnv()
	env.AddContext("job",
		value.MustMap(value.String("inputs"), inputsMap),
	)

	return &Evaluator{
		env: env,
	}, nil
}

// Eval evaluates the Evaluator inputs in the given expression.
//
// The evaluated expression is returned as a moa value.Value.
// Marks, like Sensitive are inferred into that value.
func (e *Evaluator) Eval(text string, expr ast.Expr) (value.Value, error) {
	result, err := moa.Evaluate(expr, e.env.Value())
	if err != nil {
		return result, expression.FormatEvalErr(err, text)
	}

	return result, nil
}
