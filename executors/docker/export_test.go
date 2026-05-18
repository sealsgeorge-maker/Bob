package docker

import "net/url"

// NewEnvKeyFieldsValues is a test helper that constructs an envKeyFields value
// and returns its url.Values representation. It exists so that the external
// test package (package docker_test) can exercise the suspend/resume path
// without needing access to the unexported envKeyFields type.
func NewEnvKeyFieldsValues(buildContainerID, helperContainerID string, serviceContainerIDs []string) url.Values {
	return envKeyFields{
		buildContainerID:    buildContainerID,
		helperContainerID:   helperContainerID,
		serviceContainerIDs: serviceContainerIDs,
	}.toValues()
}
