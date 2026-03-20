//go:build !integration

package labels

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLabelsMap(t *testing.T) {
	const (
		testKey           = "key"
		testKey2          = "key-2"
		testValue         = "value"
		testValue2        = "value-2"
		testValueOverride = "value-override"
	)

	tests := map[string]struct {
		labels    Labels
		assertMap func(t *testing.T, m map[string]string)
	}{
		"empty slice": {
			labels: nil,
			assertMap: func(t *testing.T, m map[string]string) {
				assert.Empty(t, m)
			},
		},
		"duplicate entries": {
			labels: Labels{
				{
					Key:   testKey,
					Value: testValue,
				},
				{
					Key:   testKey,
					Value: testValueOverride,
				},
			},
			assertMap: func(t *testing.T, m map[string]string) {
				assert.Len(t, m, 1)
				require.Contains(t, m, testKey)
				assert.Equal(t, m[testKey], testValueOverride)
			},
		},
		"no duplicate entries": {
			labels: Labels{
				{
					Key:   testKey,
					Value: testValue,
				},
				{
					Key:   testKey2,
					Value: testValue2,
				},
			},
			assertMap: func(t *testing.T, m map[string]string) {
				assert.Len(t, m, 2)
				require.Contains(t, m, testKey)
				assert.Equal(t, m[testKey], testValue)
				require.Contains(t, m, testKey2)
				assert.Equal(t, m[testKey2], testValue2)
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			require.NotNil(t, tt.assertMap)
			tt.assertMap(t, tt.labels.Map())
		})
	}
}

func TestRunnerLabelKey(t *testing.T) {
	tests := map[string]struct {
		namespace     string
		key           string
		expectedLabel string
	}{
		"empty namespace": {
			key:           "test-key",
			expectedLabel: "runner.gitlab.com/test-key",
		},
		"namespace provided": {
			namespace:     "test-namespace",
			key:           "test-key",
			expectedLabel: "test-namespace.runner.gitlab.com/test-key",
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			assert.Equal(t, tt.expectedLabel, RunnerLabelKey(tt.namespace, tt.key))
		})
	}
}
