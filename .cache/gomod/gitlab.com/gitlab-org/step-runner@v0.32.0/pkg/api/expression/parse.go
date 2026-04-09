package expression

import (
	"gitlab.com/gitlab-org/moa"
	"gitlab.com/gitlab-org/moa/ast"

	"gitlab.com/gitlab-org/step-runner/pkg/internal/expression"
)

func ParseTemplate(text string) (ast.Expr, error) {
	expr, err := moa.ParseTemplate(text)
	if err != nil {
		return expr, expression.FormatParseErr(err, text)
	}

	return expr, nil
}
