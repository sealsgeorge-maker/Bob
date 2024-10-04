//go:build !integration

package events

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPublisher_publish(t *testing.T) {
	const (
		testTopic = "test-topic"
	)

	defaultBrokerClientMock := func(t *testing.T, m *mockBrokerClient) {
		m.EXPECT().Publish(testTopic, []byte(nil)).Return(nil).Maybe()
	}

	tt := map[string]struct {
		getContext       func() context.Context
		mockBrokerClient func(t *testing.T, m *mockBrokerClient)
		assertError      func(t *testing.T, err error)
	}{
		"context done": {
			getContext: func() context.Context {
				ctx, cancelFn := context.WithCancel(context.Background())
				cancelFn()

				return ctx
			},
			mockBrokerClient: defaultBrokerClientMock,
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, context.Canceled)
			},
		},
		"error on publishing": {
			mockBrokerClient: func(t *testing.T, m *mockBrokerClient) {
				m.EXPECT().Publish(testTopic, []byte(nil)).Return(assert.AnError).Once()
			},
			assertError: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, assert.AnError)
			},
		},
		"no error": {
			mockBrokerClient: defaultBrokerClientMock,
		},
	}

	for tn, tc := range tt {
		t.Run(tn, func(t *testing.T) {
			ctx := context.Background()
			if tc.getContext != nil {
				ctx = tc.getContext()
			}

			client := newMockBrokerClient(t)
			publisher := NewPublisher(client)

			tc.mockBrokerClient(t, client)

			err := publisher.publish(ctx, testTopic, nil)
			if tc.assertError == nil {
				assert.NoError(t, err)
				return
			}

			tc.assertError(t, err)
		})
	}
}
