package promote_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/internal/promote"
)

func TestParseRemoteImageRef(t *testing.T) {
	t.Run("image", func(t *testing.T) {
		tests := []struct {
			name      string
			image     string
			expect    string
			expectErr string
		}{
			{
				name:   "parses",
				image:  "registry.gitlab.com:5000/my_group/my_project/image",
				expect: "registry.gitlab.com:5000/my_group/my_project/image",
			},
			{
				name:   "trims space",
				image:  "  registry.gitlab.com/my_group/my_project/image  ",
				expect: "registry.gitlab.com/my_group/my_project/image",
			},
			{
				name:      "registry cannot be empty",
				image:     "my_group/my_project/image",
				expectErr: "to image: must contain a registry and a repository: my_group/my_project/image:1.0.0",
			},
			{
				name:      "repository cannot be empty",
				image:     "registry.gitlab.com",
				expectErr: "to image: must contain a registry and a repository: registry.gitlab.com:1.0.0",
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				remoteImgRef, err := promote.ParseRemoteImageRef(test.image, "1.0.0")

				if test.expectErr == "" {
					require.NoError(t, err)
					require.Equal(t, test.expect, strings.TrimSuffix(remoteImgRef.String(), ":1.0.0"))
				} else {
					require.Error(t, err)
					require.Contains(t, err.Error(), test.expectErr)
				}
			})
		}
	})

	t.Run("version", func(t *testing.T) {
		tests := []struct {
			name      string
			version   string
			expect    string
			expectErr string
		}{
			{
				name:    "parses",
				version: "1.0.3",
				expect:  "1.0.3",
			},
			{
				name:    "trims space",
				version: "  12.44.32  ",
				expect:  "12.44.32",
			},
			{
				name:      "cannot be empty",
				version:   "",
				expectErr: "version is required",
			},
			{
				name:      "version must be semver including patch",
				version:   "latest",
				expectErr: `version does not conform to semantic versioning major.minor.patch[-release]: latest`,
			},
			{
				name:      "version cannot be major and minor only",
				version:   "2.0",
				expectErr: `version does not conform to semantic versioning major.minor.patch[-release]: 2.0`,
			},
			{
				name:    "version can include release candidate",
				version: "2.0.0-rc1",
				expect:  "2.0.0-rc1",
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				remoteImgRef, err := promote.ParseRemoteImageRef("reg.gl.com/my-image", test.version)

				if test.expectErr == "" {
					require.NoError(t, err)
					require.Contains(t, test.expect, remoteImgRef.MajorMinorPatch().Identifier())
				} else {
					require.Error(t, err)
					require.Contains(t, err.Error(), test.expectErr)
				}
			})
		}
	})
}

func TestRemoteImageRef_SemVerRefs(t *testing.T) {
	tests := []struct {
		name              string
		existingTags      []string
		publish           string
		expectPublishTags []string
	}{
		{
			name:              "publishes sem ver tags when promoting latest version",
			existingTags:      []string{"3", "3.5", "3.5.0"},
			publish:           "3.5.1",
			expectPublishTags: []string{"3.5.1", "3.5", "3", "latest"},
		},
		{
			name:              "don't update sem ver tags when publishing a release candidate",
			existingTags:      []string{"3", "3.5", "3.5.0"},
			publish:           "3.5.1-rc1",
			expectPublishTags: []string{"3.5.1-rc1"},
		},
		{
			name:              "malformed existing tags are ignored",
			existingTags:      []string{"5.7ish"},
			publish:           "5.7.1",
			expectPublishTags: []string{"5.7.1", "5.7", "5", "latest"},
		},
		{
			name:              "published release candidates are ignored",
			existingTags:      []string{"5.7.1-rc1"},
			publish:           "5.7.0",
			expectPublishTags: []string{"5.7.0", "5.7", "5", "latest"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			remoteImgRef, err := promote.ParseRemoteImageRef("registry.gitlab.com/project/image", test.publish)
			require.NoError(t, err)

			refs, err := remoteImgRef.SemVerRefs(t.Context(), test.existingTags)
			require.NoError(t, err)

			tags := make([]string, 0, len(refs))
			for _, ref := range refs {
				tags = append(tags, ref.Identifier())
			}

			require.Equal(t, test.expectPublishTags, tags)
		})
	}
}
