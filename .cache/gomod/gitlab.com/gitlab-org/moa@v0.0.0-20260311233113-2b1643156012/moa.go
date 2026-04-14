package moa

import (
	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/internal/eval"
	"gitlab.com/gitlab-org/moa/internal/parser"
	"gitlab.com/gitlab-org/moa/value"
)

type Position interface {
	Offset() int64
	Length() int64
}

func Parse(input string, options ...parser.Option) (ast.Expr, error) {
	tree, err := parser.New(input, options...).Parse()
	if err != nil {
		return nil, err
	}

	// todo: optimize expression

	return tree, nil
}

func Evaluate(expr ast.Expr, env value.Value) (value.Value, error) {
	return eval.Eval(expr, env)
}

func ParseTemplate(input string) (ast.Expr, error) {
	return Parse(input, parser.WithInteroperabilityMode())
}

func EscapeTemplate(input string) string {
	return parser.EscapeTemplate(input)
}
