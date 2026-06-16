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

// StatusCode returns the HTTP status code of the underlying Vault API response.
// Exposed so callers can distinguish user-induced errors (e.g. 401/403 from a
// misconfigured JWT role) from genuine server/system failures (5xx).
func (e *unwrappedAPIResponseError) StatusCode() int {
	return e.statusCode
}

// IsUserAuthError reports whether err is a Vault API error caused by the user's
// authentication or authorization setup (HTTP 400, 401, 403). These are
// configuration problems on the user's side, not faults of the runner itself,
// and should not be counted as runner system failures.
func IsUserAuthError(err error) bool {
	var apiErr *unwrappedAPIResponseError
	if !errors.As(err, &apiErr) {
		return false
	}

	switch apiErr.statusCode {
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
