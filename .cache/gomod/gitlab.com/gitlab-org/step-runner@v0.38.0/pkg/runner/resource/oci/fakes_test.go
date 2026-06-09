package oci_test

import (
	"context"

	"github.com/google/go-containerregistry/pkg/name"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

// fakeImageStore is a test fake for the ImageStore interface that returns pre-configured results.
type fakeImageStore struct {
	path           string
	err            error
	onFetch        func()
	receivedRef    name.Reference
	receivedLookup oci.LookupValue
}

func (f *fakeImageStore) Fetch(_ context.Context, lookupEnv oci.LookupValue, ref name.Reference) (string, error) {
	f.receivedRef = ref
	f.receivedLookup = lookupEnv
	if f.onFetch != nil {
		f.onFetch()
	}
	return f.path, f.err
}

// fakeVersionLookup is a test fake for the VersionLookup interface that returns pre-configured results.
type fakeVersionLookup struct {
	version *oci.Version
	err     error
}

func (f *fakeVersionLookup) Version(_ context.Context, _ oci.LookupValue, _ name.Reference) (*oci.Version, error) {
	return f.version, f.err
}
