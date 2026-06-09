package runner

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

type ErrorCtx struct {
	description   string // description explains what the additional context is
	additionalCxt []byte // additional context to be logged when in debug mode
}

func NewErrorCtx(description string, additionalCxt []byte) *ErrorCtx {
	return &ErrorCtx{
		description:   description,
		additionalCxt: additionalCxt,
	}
}

func (e *ErrorCtx) Errorf(ctx context.Context, message string, v ...any) error {
	if log.IsDebugMode(ctx) {
		v = append(v, e.description, string(e.additionalCxt))
		return fmt.Errorf(message+", %s: %s", v...)
	}

	return fmt.Errorf(message, v...)
}
