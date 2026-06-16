package vault

// NewAPIResponseErrorForTest constructs an *unwrappedAPIResponseError without
// going through the real Vault HTTP client. It is intended for unit tests in
// other packages that need to exercise IsUserAuthError without a live Vault
// server. Do not call this from production code.
func NewAPIResponseErrorForTest(statusCode int, errors []string) error {
	return newUnwrappedAPIResponseError(statusCode, errors)
}
