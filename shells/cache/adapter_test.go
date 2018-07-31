package cache

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

var defaultTimeout = 1 * time.Hour

func TestFactoryCreateExisting(t *testing.T) {
	adapterMock := new(MockAdapter)

	adapters = map[string]initializer{
		"test": func() Adapter { return adapterMock },
	}

	config := &common.CacheConfig{
		Type: "test",
	}

	adapterMock.On("SetConfig", config).Once()
	adapterMock.On("SetTimeout", defaultTimeout).Once()
	adapterMock.On("SetObjectName", mock.Anything).Once()
	defer adapterMock.AssertExpectations(t)

	adapter := Factory(config, defaultTimeout, "key")

	assert.Equal(t, adapterMock, adapter)
}

func TestFactoryCreateUnexisting(t *testing.T) {
	adapters = map[string]initializer{}

	config := &common.CacheConfig{
		Type: "test",
	}

	adapter := Factory(config, defaultTimeout, "key")
	assert.Nil(t, adapter)
}
