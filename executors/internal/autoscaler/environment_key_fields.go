package autoscaler

import (
	"fmt"
	"net/url"
)

type autoscalerEnvironmentKeyFields struct {
	acquisitionKey string
}

func (a autoscalerEnvironmentKeyFields) toFields() url.Values {
	return url.Values{"acquisition-key": []string{a.acquisitionKey}}
}

// parseAutoscalerEnvironmentKeyFields splits combined wire fields into the
// provider-owned fields and the executor-owned remainder. The returned
// url.Values is a copy: callers may mutate it without affecting the input.
func parseAutoscalerEnvironmentKeyFields(fields url.Values) (autoscalerEnvironmentKeyFields, url.Values, error) {
	ak := fields.Get("acquisition-key")
	if ak == "" {
		return autoscalerEnvironmentKeyFields{}, nil, fmt.Errorf("autoscaler environment key fields: acquisition-key is required")
	}
	executor := url.Values{}
	for k, v := range fields {
		if k == "acquisition-key" {
			continue
		}
		executor[k] = v
	}
	return autoscalerEnvironmentKeyFields{acquisitionKey: ak}, executor, nil
}
