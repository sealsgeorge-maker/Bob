package oci_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func newRemoteImageStore(t *testing.T, options ...func(*oci.RemoteImageStore)) (string, *oci.RemoteImageStore) {
	storePath := filepath.Join(t.TempDir(), "remote-store")
	return storePath, oci.NewRemoteImageStore(storePath, options...)
}

func TestRemoteImageStore_Fetch_Basic(t *testing.T) {
	t.Run("successfully fetches image from registry and write it to file", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		ref := registry.RefToImage("test-image", "1.0.0")

		img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
		imgIndex := bldr.OCIImageIndex(t).
			WithImageForThisPlatform(img).
			Build()
		registry.PushImageIndex(ref, imgIndex)

		storePath, store := newRemoteImageStore(t)
		wantPath := filepath.Join(storePath, oci.PathReplacer.Replace(ref.Name()))

		gotPath, err := store.Fetch(t.Context(), os.LookupEnv, ref)
		require.NoError(t, err)
		require.Equal(t, wantPath, gotPath)

		stepFile := filepath.Join(wantPath, "test-file")
		assert.FileExists(t, stepFile)
		content, err := os.ReadFile(stepFile)
		require.NoError(t, err)
		assert.Equal(t, "test content", string(content))
	})

	t.Run("authenticates to registry", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t, bldr.WithRequireAuth("username222", "password333"))
		remoteImgRef := registry.RefToImage("my-image", "1.0.0")

		imgIndex := bldr.OCIImageIndex(t).Build()
		registry.PushImageIndex(remoteImgRef, imgIndex)

		lookupEnv := func(_ string) (string, bool) {
			addr := registry.Address()
			token := base64.StdEncoding.EncodeToString([]byte("username222:password333"))
			return fmt.Sprintf(`{"auths":{%q:{"auth":%q}}}`, addr, token), true
		}

		_, store := newRemoteImageStore(t)
		_, err := store.Fetch(context.Background(), lookupEnv, remoteImgRef)
		require.NoError(t, err)
	})

	t.Run("fails if image is not an image index", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		remoteImgRef := registry.RefToImage("my-image", "1.0.0")

		registry.Push(remoteImgRef, bldr.OCIImage(t).WithEmptyFile("/my-file").Build())

		_, store := newRemoteImageStore(t)
		_, err := store.Fetch(context.Background(), os.LookupEnv, remoteImgRef)
		require.Error(t, err)
		require.Contains(t, err.Error(), "MANIFEST_UNKNOWN: OCI manifest found, but accept header does not support OCI manifests")
	})

	t.Run("fails if image does not exist on registry", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		remoteImgRef := registry.RefToImage("my-image", "1.2.3")

		_, store := newRemoteImageStore(t)
		_, err := store.Fetch(context.Background(), os.LookupEnv, remoteImgRef)
		require.Error(t, err)
		require.Contains(t, err.Error(), "MANIFEST_UNKNOWN: manifest unknown; unknown tag=1.2.3")
	})
}

func TestRemoteImageStore_Fetch_With_Platforms(t *testing.T) {
	tests := []struct {
		name             string
		imgIndex         v1.ImageIndex
		downloadFor      []*v1.Platform
		expectFileExists string
		expectError      string
	}{
		{
			name: "downloads linux amd64",
			imgIndex: bldr.OCIImageIndex(t).
				WithPlatformImage(bldr.OCIPlatform.LinuxAMD64, bldr.OCIImage(t).WithEmptyFile("/amd64").Build()).
				Build(),
			downloadFor:      []*v1.Platform{bldr.OCIPlatform.LinuxAMD64},
			expectFileExists: "/amd64",
		},
		{
			name: "downloads windows amd64",
			imgIndex: bldr.OCIImageIndex(t).
				WithPlatformImage(bldr.OCIPlatform.WindowsAMD64, bldr.OCIImage(t).WithEmptyFile("/win").Build()).
				Build(),
			downloadFor:      []*v1.Platform{bldr.OCIPlatform.WindowsAMD64},
			expectFileExists: "/win",
		},
		{
			name: "downloads linux arm64",
			imgIndex: bldr.OCIImageIndex(t).
				WithPlatformImage(bldr.OCIPlatform.LinuxARM64, bldr.OCIImage(t).WithEmptyFile("/arm64").Build()).
				Build(),
			downloadFor:      []*v1.Platform{bldr.OCIPlatform.LinuxARM64},
			expectFileExists: "/arm64",
		},
		{
			name: "downloads linux arm64 if v8 isn't available",
			imgIndex: bldr.OCIImageIndex(t).
				WithPlatformImage(bldr.OCIPlatform.LinuxARM64, bldr.OCIImage(t).WithEmptyFile("/arm64").Build()).
				Build(),
			downloadFor:      []*v1.Platform{bldr.OCIPlatform.LinuxARM64v8},
			expectFileExists: "/arm64",
		},
		{
			name: "downloads linux arm64v8 if arm64 isn't available",
			imgIndex: bldr.OCIImageIndex(t).
				WithPlatformImage(bldr.OCIPlatform.LinuxARM64v8, bldr.OCIImage(t).WithEmptyFile("/arm64v8").Build()).
				Build(),
			downloadFor:      []*v1.Platform{bldr.OCIPlatform.LinuxARM64},
			expectFileExists: "/arm64v8",
		},
		{
			name: "falls back to generic",
			imgIndex: bldr.OCIImageIndex(t).
				WithPlatformImage(bldr.OCIPlatform.Generic, bldr.OCIImage(t).WithEmptyFile("/generic").Build()).
				Build(),
			downloadFor:      []*v1.Platform{bldr.OCIPlatform.LinuxARM64v7, bldr.OCIPlatform.Generic},
			expectFileExists: "/generic",
		},
		{
			name: "prints all platforms in error message",
			imgIndex: bldr.OCIImageIndex(t).WithPlatformImage(bldr.OCIPlatform.WindowsAMD64, bldr.OCIImage(t).Build()).
				Build(),
			downloadFor: []*v1.Platform{bldr.OCIPlatform.LinuxARM64v8, bldr.OCIPlatform.Generic},
			expectError: "no image matching platform linux/arm64/v8 or generic",
		},
	}

	registry := bldr.StartOCIRegistryServer(t)
	remoteImgRef := registry.RefToImage("my-image", "1.0.0")

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			registry.PushImageIndex(remoteImgRef, test.imgIndex)

			_, store := newRemoteImageStore(t, oci.WithPlatforms(test.downloadFor...))

			imageDir, err := store.Fetch(t.Context(), os.LookupEnv, remoteImgRef)

			if test.expectError == "" {
				require.NoError(t, err)
				require.FileExists(t, filepath.Join(imageDir, test.expectFileExists))
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), test.expectError)
			}
		})
	}
}

func TestRemoteImageStore_Version_Success(t *testing.T) {
	t.Run("Version for reference tag version", func(t *testing.T) {
		tests := map[string]struct {
			refTag  string
			version string
		}{
			"partial version":      {"1", "1.0.0"},
			"more partial version": {"1.0", "1.0.0"},
			"semver":               {"1.0.0", "1.0.0"},
			"semver with release":  {"1.0.0-rc1", "1.0.0-rc1"},
			"latest tag":           {"latest", "1.0.0"},
		}

		for tname, tc := range tests {
			t.Run(tname, func(t *testing.T) {
				registry := bldr.StartOCIRegistryServer(t)
				ref := registry.RefToImage("test-image", tc.refTag)

				img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
				imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(tc.version).Build()
				registry.PushImageIndex(ref, imgIndex)

				_, store := newRemoteImageStore(t)

				version, err := store.Version(t.Context(), os.LookupEnv, ref)
				require.NoError(t, err)
				require.NotNil(t, version)
				require.Equal(t, tc.version, version.String())
			})
		}
	})

	t.Run("Version for reference tag digest", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		ref := registry.RefToImage("test-image", "1.0.0")

		img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
		imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).Build()
		registry.PushImageIndex(ref, imgIndex)

		digest, err := imgIndex.Digest()
		require.NoError(t, err)

		_, store := newRemoteImageStore(t)

		version, err := store.Version(t.Context(), os.LookupEnv, registry.RefToImageDigest("test-image", digest))
		require.NoError(t, err)
		require.NotNil(t, version)
		require.Equal(t, "1.0.0", version.String())
	})
}

func TestRemoteImageStore_Version_Failures(t *testing.T) {
	tests := map[string]struct {
		refTag  string
		version string
	}{
		"invalid partial version tag":                    {"1-shabba", "1.0.0"},
		"annotation is not semver":                       {"1.0.0", "1.0"},
		"annotated version does not satisfy tag version": {"1.0.0", "1.0.1"},
		"release mismatch":                               {"1.0.0-rc1", "1.0.0"},
	}

	for tname, tc := range tests {
		t.Run(tname, func(t *testing.T) {
			registry := bldr.StartOCIRegistryServer(t)
			ref := registry.RefToImage("test-image", tc.refTag)

			img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
			imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(tc.version).Build()
			registry.PushImageIndex(ref, imgIndex)

			_, store := newRemoteImageStore(t)

			version, err := store.Version(t.Context(), os.LookupEnv, ref)
			require.Error(t, err)
			require.Nil(t, version)
		})
	}
}

func TestRemoteImageStore_fetch_Success(t *testing.T) {
	tests := map[string]struct {
		refTag  string
		version string
	}{
		"partial version":      {"1", "1.0.0"},
		"more partial version": {"1.0", "1.0.0"},
		"semver":               {"1.0.0", "1.0.0"},
		"semver with release":  {"1.0.0-rc1", "1.0.0-rc1"},
	}

	for tname, tc := range tests {
		t.Run(tname, func(t *testing.T) {
			registry := bldr.StartOCIRegistryServer(t)
			ref := registry.RefToImage("test-image", tc.refTag)

			img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
			imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(tc.version).Build()
			registry.PushImageIndex(ref, imgIndex)

			_, store := newRemoteImageStore(t)

			image, err := store.FetchImage(t.Context(), os.LookupEnv, ref)
			require.NoError(t, err)
			require.NotNil(t, image)

			layers, err := image.Layers()
			require.NoError(t, err)
			require.Len(t, layers, 1)
		})
	}

	t.Run("fetch reference tag digest", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		ref := registry.RefToImage("test-image", "1.0.0")

		img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
		imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).Build()
		registry.PushImageIndex(ref, imgIndex)

		digest, err := imgIndex.Digest()
		require.NoError(t, err)

		_, store := newRemoteImageStore(t)

		image, err := store.FetchImage(t.Context(), os.LookupEnv, registry.RefToImageDigest("test-image", digest))
		require.NoError(t, err)
		require.NotNil(t, image)

		layers, err := image.Layers()
		require.NoError(t, err)
		require.Len(t, layers, 1)
	})
}

func TestRemoteImageStore_fetch_Failures(t *testing.T) {
	tests := map[string]struct {
		refTag  string
		version string
	}{
		"invalid partial version tag":                    {"1-shabba", "1.0.0"},
		"annotation is not semver":                       {"1.0.0", "1.0"},
		"annotated version does not satisfy tag version": {"1.0.0", "1.0.1"},
		"release mismatch":                               {"1.0.0-rc1", "1.0.0"},
	}

	for tname, tc := range tests {
		t.Run(tname, func(t *testing.T) {
			registry := bldr.StartOCIRegistryServer(t)
			ref := registry.RefToImage("test-image", tc.refTag)

			img := bldr.OCIImage(t).WithFile("/test-file", []byte("test content")).Build()
			imgIndex := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(tc.version).Build()
			registry.PushImageIndex(ref, imgIndex)

			_, store := newRemoteImageStore(t)

			image, err := store.FetchImage(t.Context(), os.LookupEnv, ref)
			require.Error(t, err)
			require.Nil(t, image)
		})
	}
}
