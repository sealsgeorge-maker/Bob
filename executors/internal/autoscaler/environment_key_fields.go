package autoscaler

import (
	"fmt"
	"net/url"
)

const acquisitionKeyField = "acquisition-key"

type autoscalerEnvironmentKeyFields struct {
	acquisitionKey string
}

func (a autoscalerEnvironmentKeyFields) toFields() url.Values {
	return url.Values{acquisitionKeyField: []string{a.acquisitionKey}}
}

// parseAutoscalerEnvironmentKeyFields returns the autoscaler-owned fields
// and a fresh copy of the executor-owned remainder.
func parseAutoscalerEnvironmentKeyFields(fields url.Values) (autoscalerEnvironmentKeyFields, url.Values, error) {
	ak := fields.Get(acquisitionKeyField)
	if ak == "" {
		return autoscalerEnvironmentKeyFields{}, nil, fmt.Errorf("autoscaler environment key fields: %s is required", acquisitionKeyField)
	}
	executor := url.Values{}
	for k, v := range fields {
		if k == acquisitionKeyField {
			continue
		}
		executor[k] = v
	}
	return autoscalerEnvironmentKeyFields{acquisitionKey: ak}, executor, nil
}
