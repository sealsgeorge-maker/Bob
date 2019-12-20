package referees

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
)

func newMetricsExecutorMock(t *testing.T) (*MockMetricsExecutor, func()) {
	m := new(MockMetricsExecutor)
	cleanup := func() {
		m.AssertExpectations(t)
	}

	return m, cleanup
}

func Test_CreateReferees(t *testing.T) {
	mockMetricsExecutor := func(t *testing.T) (interface{}, func()) {
		m, cleanup := newMetricsExecutorMock(t)
		m.On("GetMetricsLabelName").Return("name").Maybe()
		m.On("GetMetricsLabelValue").Return("value").Maybe()

		return m, cleanup
	}

	testCases := map[string]struct {
		mockExecutor     func(t *testing.T) (interface{}, func())
		config           *Config
		expectedReferees []Referee
	}{
		"Executor doesn't support any referee": {
			mockExecutor:     func(t *testing.T) (interface{}, func()) { return struct{}{}, func() {} },
			config:           &Config{Metrics: &MetricsRefereeConfig{QueryInterval: 0}},
			expectedReferees: nil,
		},
		"Executor supports metrics referee": {
			mockExecutor:     mockMetricsExecutor,
			config:           &Config{Metrics: &MetricsRefereeConfig{QueryInterval: 0}},
			expectedReferees: []Referee{&MetricsReferee{}},
		},
		"No config provided": {
			mockExecutor:     mockMetricsExecutor,
			config:           nil,
			expectedReferees: nil,
		},
	}

	for testName, test := range testCases {
		t.Run(testName, func(t *testing.T) {
			logger := logrus.WithField("test", t.Name())

			executor, cleanup := test.mockExecutor(t)
			defer cleanup()

			referees := CreateReferees(executor, test.config, logger)

			if test.expectedReferees == nil {
				assert.Nil(t, referees)
				return
			}

			assert.Len(t, referees, len(test.expectedReferees))
			for i, referee := range test.expectedReferees {
				assert.IsType(t, referee, referees[i])
			}
		})
	}
}
