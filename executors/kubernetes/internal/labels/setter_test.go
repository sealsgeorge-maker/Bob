//go:build !integration

package labels

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
)

func TestSafeSetter_Set(t *testing.T) {
	const (
		testLabel1        = "label_1"
		testLabel2        = "label_2"
		testValue1        = "value-1"
		testValue2        = "value-2"
		testValue3        = "value-3"
		testOverrideValue = "override-value"
	)

	var (
		testRunnerLabelNamespacedLabel = fmt.Sprintf("test.%s/test", runnerLabelNamespace)
	)

	assertUnchangedLabels := func(t *testing.T, l map[string]string) {
		assert.Len(t, l, 2)
		require.Contains(t, l, testLabel1)
		assert.Equal(t, testValue1, l[testLabel1])
		require.Contains(t, l, testLabel2)
		assert.Equal(t, testValue2, l[testLabel2])
	}

	tests := map[string]struct {
		key             string
		value           string
		mockTrace       func(t *testing.T, m *buildlogger.MockTrace)
		assertLabels    func(t *testing.T, l map[string]string)
		assertLogOutput func(t *testing.T, output string)
	}{
		"empty key": {
			key:          "",
			value:        testValue3,
			assertLabels: assertUnchangedLabels,
			assertLogOutput: func(t *testing.T, output string) {
				assert.Contains(t, output, "not setting pod label, key cannot be empty")
			},
		},
		"overriding built-in runner label": {
			key:          testRunnerLabelNamespacedLabel,
			value:        testOverrideValue,
			assertLabels: assertUnchangedLabels,
			assertLogOutput: func(t *testing.T, output string) {
				assert.Contains(t, output, "not setting pod label")
				assert.Contains(t, output, testRunnerLabelNamespacedLabel)
				assert.Contains(t, output, `overwrite of labels in the \"runner.gitlab.com\" namespace is not allowed`)
			},
		},
		"allowed label": {
			key:   testLabel2,
			value: testOverrideValue,
			assertLabels: func(t *testing.T, l map[string]string) {
				assert.Len(t, l, 2)
				require.Contains(t, l, testLabel1)
				assert.Equal(t, testValue1, l[testLabel1])
				require.Contains(t, l, testLabel2)
				assert.Equal(t, testOverrideValue, l[testLabel2])
			},
		},
		"allowed label referencing job variable": {
			key:   testLabel2,
			value: fmt.Sprintf("$%s", testJobVariable),
			assertLabels: func(t *testing.T, l map[string]string) {
				assert.Len(t, l, 2)
				require.Contains(t, l, testLabel1)
				assert.Equal(t, testValue1, l[testLabel1])
				require.Contains(t, l, testLabel2)
				assert.Equal(t, testJobVariableValue, l[testLabel2])
			},
		},
	}

	for tn, tt := range tests {
		t.Run(tn, func(t *testing.T) {
			require.NotNil(t, tt.assertLabels)

			var testLabels = map[string]string{
				testLabel1: testValue1,
				testLabel2: testValue2,
			}

			trace := buildlogger.NewMockTrace(t)
			trace.EXPECT().IsStdout().Return(false).Once()
			if tt.mockTrace != nil {
				tt.mockTrace(t, trace)
			}

			buf := bytes.NewBuffer(nil)
			log := logrus.New()
			log.Out = buf
			log.SetLevel(logrus.DebugLevel)

			logger := buildlogger.New(trace, log.WithField("test", tt.key), buildlogger.Options{})
			s := NewSafeSetter(testLabels, logger, testBuild)

			s.Set(tt.key, tt.value)
			tt.assertLabels(t, testLabels)

			if tt.assertLogOutput != nil {
				tt.assertLogOutput(t, buf.String())
			}
		})
	}
}
