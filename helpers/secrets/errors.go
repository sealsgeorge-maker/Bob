package secrets

import (
	"fmt"
)

type ResolvingUnsupportedSecretErr struct {
	name string
}

func NewResolvingUnsupportedSecretErr(name string) error {
	return &ResolvingUnsupportedSecretErr{name: name}
}

func (e *ResolvingUnsupportedSecretErr) Error() string {
	return fmt.Sprintf("trying to resolve unsupported secret: %s", e.name)
}

func (e *ResolvingUnsupportedSecretErr) Is(err error) bool {
	customErr, ok := err.(*ResolvingUnsupportedSecretErr)
	if !ok {
		return false
	}

	return customErr.name == e.name
}
