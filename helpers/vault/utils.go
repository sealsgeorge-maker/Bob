package vault

import (
	"errors"
	"fmt"
	"strings"

	"github.com/openbao/openbao/api/v2"
)

type unwrappedAPIResponseError struct {
	statusCode int
	apiErrors  string
}

func newUnwrappedAPIResponseError(statusCode int, errors []string) *unwrappedAPIResponseError {
	return &unwrappedAPIResponseError{
		statusCode: statusCode,
		apiErrors:  strings.Join(errors, ", "),
	}
}

func (e *unwrappedAPIResponseError) Error() string {
	return fmt.Sprintf("api error: status code %d: %s", e.statusCode, e.apiErrors)
}

// IsUserAuthError reports whether err is a Vault API error caused by the user's
// authentication or authorization setup (HTTP 400, 401, 403). These are
// configuration problems on the user's side, not faults of the runner itself,
// and should not be counted as runner system failures.
//
// Both the internal *unwrappedAPIResponseError (produced by unwrapAPIResponseError)
// and the upstream *api.ResponseError are recognized so callers do not depend
// on which form they receive.
func IsUserAuthError(err error) bool {
	if err == nil {
		return false
	}

	var unwrapped *unwrappedAPIResponseError
	if errors.As(err, &unwrapped) {
		return isUserAuthStatusCode(unwrapped.statusCode)
	}

	var raw *api.ResponseError
	if errors.As(err, &raw) {
		return isUserAuthStatusCode(raw.StatusCode)
	}

	return false
}

func isUserAuthStatusCode(statusCode int) bool {
	switch statusCode {
	case 400, 401, 403:
		return true
	}
	return false
}

func (e *unwrappedAPIResponseError) Is(err error) bool {
	eerr, ok := err.(*unwrappedAPIResponseError)
	if !ok {
		return false
	}

	return eerr.statusCode == e.statusCode && eerr.apiErrors == e.apiErrors
}

func unwrapAPIResponseError(err error) error {
	if err == nil {
		return nil
	}

	apiErr := new(api.ResponseError)
	if !errors.As(err, &apiErr) {
		return err
	}

	return newUnwrappedAPIResponseError(apiErr.StatusCode, apiErr.Errors)
}
