package expression

import (
	"errors"
	"fmt"

	"gitlab.com/gitlab-org/moa"
)

type ParseError struct {
	err error
}

func (e *ParseError) Error() string {
	return e.err.Error()
}

func (e *ParseError) Unwrap() error {
	return e.err
}

type EvalError struct {
	err error
}

func (e *EvalError) Error() string {
	return e.err.Error()
}

func (e *EvalError) Unwrap() error {
	return e.err
}

func FormatParseErr(err error, value string) error {
	return &ParseError{formatErr(err, "parsing expression", value)}
}

func FormatEvalErr(err error, value string) error {
	return &EvalError{formatErr(err, "evaluating expression", value)}
}

func formatErr(err error, errContext, value string) error {
	errPos, ok := err.(moa.Position)
	if ok {
		start := errPos.Offset()
		end := start + errPos.Length()
		if underlying := errors.Unwrap(err); underlying != nil {
			err = underlying
		}

		return fmt.Errorf("[%d:%d] %s failed at %q: %w", start, end, errContext, value[start:end], err)
	}

	return fmt.Errorf("%s failed: %w", errContext, err)
}
