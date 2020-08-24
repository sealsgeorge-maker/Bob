package registry

import (
	"fmt"
)

type ErrFactoryAlreadyRegistered struct {
	factoryType string
	factoryName string
}

func NewErrFactoryAlreadyRegistered(factoryType string, factoryName string) *ErrFactoryAlreadyRegistered {
	return &ErrFactoryAlreadyRegistered{
		factoryType: factoryType,
		factoryName: factoryName,
	}
}

func (e *ErrFactoryAlreadyRegistered) Error() string {
	return fmt.Sprintf("factory for %s %q already registered", e.factoryType, e.factoryName)
}

func (e *ErrFactoryAlreadyRegistered) Is(err error) bool {
	eerr, ok := err.(*ErrFactoryAlreadyRegistered)
	if !ok {
		return false
	}

	return eerr.factoryName == e.factoryName
}

type ErrFactoryNotRegistered struct {
	factoryType string
	factoryName string
}

func NewErrFactoryNotRegistered(factoryType string, factoryName string) *ErrFactoryNotRegistered {
	return &ErrFactoryNotRegistered{
		factoryType: factoryType,
		factoryName: factoryName,
	}
}

func (e *ErrFactoryNotRegistered) Error() string {
	return fmt.Sprintf("factory for %s %q is not registered", e.factoryType, e.factoryName)
}

func (e *ErrFactoryNotRegistered) Is(err error) bool {
	eerr, ok := err.(*ErrFactoryNotRegistered)
	if !ok {
		return false
	}

	return eerr.factoryName == e.factoryName
}

type Registry interface {
	Register(factoryName string, factory interface{}) error
	Get(factoryName string) (interface{}, error)
}

type factoryRegistry struct {
	factoryType string
	store       map[string]interface{}
}

func (r factoryRegistry) Register(factoryName string, factory interface{}) error {
	_, ok := r.store[factoryName]
	if ok {
		return NewErrFactoryAlreadyRegistered(r.factoryType, factoryName)
	}

	r.store[factoryName] = factory

	return nil
}

func (r factoryRegistry) Get(factoryName string) (interface{}, error) {
	factory, ok := r.store[factoryName]
	if !ok {
		return nil, NewErrFactoryNotRegistered(r.factoryType, factoryName)
	}

	return factory, nil
}

func New(factoryType string) Registry {
	return &factoryRegistry{
		factoryType: factoryType,
		store:       make(map[string]interface{}),
	}
}
