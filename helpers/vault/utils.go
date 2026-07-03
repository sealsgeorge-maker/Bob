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

// Fault classifies a Vault error by who is responsible for it, so callers can
// map it to an appropriate job failure reason without re-implementing the
// HTTP-status-code logic (which is Vault-specific and stays in this package).
type Fault int

const (
	// FaultNone means the error is not a recognised Vault API error (or is nil).
	// The caller should treat it as an unclassified runner system failure.
	FaultNone Fault = iota

	// FaultUser means the failure is caused by the user's configuration:
	// authentication/authorization (401, 403) or a missing path/secret (404).
	// These should be reported as configuration/script failures, not runner
	// system failures.
	FaultUser

	// FaultServer means Vault itself failed (HTTP 5xx). This is an external
	// dependency failure: the runner is not at fault, but it is also not a
	// user configuration error.
	FaultServer
)

// ClassifyError inspects a Vault error and returns who is at fault. It
// recognises both the internal *unwrappedAPIResponseError (produced by
// unwrapAPIResponseError) and the upstream *api.ResponseError, so callers do
// not depend on which form they receive.
//
// Status code taxonomy:
//   - 401, 403       -> FaultUser  (authentication/authorization is the user's setup)
//   - 404            -> FaultUser  (missing path/secret is usually a user mistake)
//   - >= 500         -> FaultServer (Vault internal failure; runner not to blame)
//   - everything else (incl. 400) -> FaultNone (a 400 typically means our own
//     API request was malformed, i.e. a potential runner fault, so we do not
//     attribute it to the user)
func ClassifyError(err error) Fault {
	statusCode, ok := apiStatusCode(err)
	if !ok {
		return FaultNone
	}

	switch {
	case statusCode == 401 || statusCode == 403 || statusCode == 404:
		return FaultUser
	case statusCode >= 500:
		return FaultServer
	default:
		return FaultNone
	}
}

// apiStatusCode extracts the HTTP status code from a Vault API error, if the
// error is (or wraps) one.
func apiStatusCode(err error) (int, bool) {
	if err == nil {
		return 0, false
	}

	var unwrapped *unwrappedAPIResponseError
	if errors.As(err, &unwrapped) {
		return unwrapped.statusCode, true
	}

	var raw *api.ResponseError
	if errors.As(err, &raw) {
		return raw.StatusCode, true
	}

	return 0, false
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
