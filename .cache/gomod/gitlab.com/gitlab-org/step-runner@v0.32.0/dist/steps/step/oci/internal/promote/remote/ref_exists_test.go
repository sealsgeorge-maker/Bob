package remote_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/promote/remote"
)

func TestRefExists(t *testing.T) {
	t.Run("exists", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		imgRef := registry.RefToImage("app", "3.0.0")

		registry.PushImageIndex(imgRef, bldr.OCIImageIndex(t).Build())

		exists, err := remote.RefExists(t.Context(), imgRef, os.LookupEnv)
		require.NoError(t, err)
		require.True(t, exists)
	})

	t.Run("doesn't exist", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)

		exists, err := remote.RefExists(t.Context(), registry.RefToImage("app", "3.0.0"), os.LookupEnv)
		require.NoError(t, err)
		require.False(t, exists)
	})
}
