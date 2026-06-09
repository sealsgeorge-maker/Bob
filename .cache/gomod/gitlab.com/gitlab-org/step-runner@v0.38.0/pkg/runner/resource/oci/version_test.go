package oci

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSemanticVersion(t *testing.T) {
	tests := []struct {
		name      string
		version   string
		expect    *Version
		expectErr bool
	}{
		{name: "major.minor.patch", version: "2.6.2", expect: NewVersion(2, 6, 2, "")},
		{name: "major.minor.patch-release", version: "2.6.2-rc123", expect: NewVersion(2, 6, 2, "rc123")},
		{name: "major", version: "2", expectErr: true},
		{name: "major.minor", version: "1.6", expectErr: true},
		{name: "not semver", version: "edge", expectErr: true},
		{name: "empty string", version: "", expectErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			version, err := ParseSemanticVersion(test.version)
			if test.expectErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, test.expect, version)
			}
		})
	}
}

func TestVersion_TagsToUpdate(t *testing.T) {
	tests := []struct {
		name          string
		version       string
		existing      []string
		expectNewTags []string
	}{
		{
			name:          "publishes major and minor when publishing latest tag",
			version:       "3.5.1",
			existing:      []string{"3.5.0"},
			expectNewTags: []string{"3.5.1", "3.5", "3", "latest"},
		},
		{
			name:          "publishes major and minor when no tags exist",
			version:       "3.5.1",
			existing:      []string{},
			expectNewTags: []string{"3.5.1", "3.5", "3", "latest"},
		},
		{
			name:          "publishes major when updating old minor",
			version:       "3.5.1",
			existing:      []string{"3.6.0", "3.5.0"},
			expectNewTags: []string{"3.5.1", "3.5"},
		},
		{
			name:          "publishes old major and minor when updating old major",
			version:       "2.1.2",
			existing:      []string{"3.5.0", "2.1.0", "2.1.1"},
			expectNewTags: []string{"2.1.2", "2.1", "2"},
		},
		{
			name:          "don't update major or minor when when updating not latest",
			version:       "2.1.2",
			existing:      []string{"3.5.0", "2.2.0", "2.1.1", "2.1.3"},
			expectNewTags: []string{"2.1.2"},
		},
		{
			name:          "ignore published release candidates",
			version:       "2.1.2",
			existing:      []string{"2.1.2-rc123", "2.1.3-rc123", "2.2.0-rc123", "3.0.0-rc123"},
			expectNewTags: []string{"2.1.2", "2.1", "2", "latest"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			version, err := ParseSemanticVersion(test.version)
			require.NoError(t, err)

			newTags := version.TagsToUpdate(parseSemanticVersions(t, test.existing))
			require.Equal(t, test.expectNewTags, newTags)
		})
	}
}

func parseSemanticVersions(t *testing.T, tags []string) Versions {
	versions := make([]*Version, 0)

	for _, tag := range tags {
		version, err := ParseSemanticVersion(tag)
		assert.NoError(t, err)
		versions = append(versions, version)
	}
	return versions
}

func TestParsePartialVersion(t *testing.T) {
	tests := map[string]struct {
		version  string
		expected []string
	}{
		// Valid version formats
		"major version only":                        {version: "1", expected: []string{"1", "1", "", "", ""}},
		"major.minor version":                       {version: "1.2", expected: []string{"1.2", "1", "2", "", ""}},
		"major.minor.patch version":                 {version: "1.2.3", expected: []string{"1.2.3", "1", "2", "3", ""}},
		"version with prerelease":                   {version: "1.2.3-alpha", expected: []string{"1.2.3-alpha", "1", "2", "3", "alpha"}},
		"version with numeric prerelease":           {version: "1.2.3-123", expected: []string{"1.2.3-123", "1", "2", "3", "123"}},
		"major version with prerelease (edge case)": {version: "1-alpha", expected: nil},
		"multi-digit versions":                      {version: "10.20.30", expected: []string{"10.20.30", "10", "20", "30", ""}},
		"version with leading zeros":                {version: "01.02.03", expected: []string{"01.02.03", "01", "02", "03", ""}},
		"large version numbers":                     {version: "999.888.777", expected: []string{"999.888.777", "999", "888", "777", ""}},
		"empty prerelease":                          {version: "1.2.3-", expected: []string{"1.2.3-", "1", "2", "3", ""}},

		// Invalid version formats (should return nil)
		"empty string":                     {version: "", expected: nil},
		"version with complex prerelease":  {version: "1.2.3-alpha.1.beta", expected: nil},
		"special characters in prerelease": {version: "1.2.3-alpha@beta", expected: nil},
		"non-numeric major version":        {version: "v1.2.3", expected: nil},
		"version starting with dot":        {version: ".1.2.3", expected: nil},
		"version ending with dot":          {version: "1.2.3.", expected: nil},
		"version with letters in numbers":  {version: "1.2a.3", expected: nil},
		"version with spaces":              {version: "1.2.3 ", expected: nil},
		"version with leading spaces":      {version: " 1.2.3", expected: nil},
		"multiple dots without numbers":    {version: "1..3", expected: nil},
		"version with dash but no patch":   {version: "1.2-alpha", expected: nil},
		"only prerelease":                  {version: "-alpha", expected: nil},
		"too many version parts":           {version: "1.2.3.4", expected: nil},
		"negative version":                 {version: "-1.2.3", expected: nil},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			result := ParsePartialVersion(tt.version)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func Test_Version_Satisfies(t *testing.T) {
	testCases := map[string]struct {
		partial  string
		semver   string
		expected bool
	}{
		"exact version match - full semver": {
			partial:  "1.0.0",
			semver:   "1.0.0",
			expected: true,
		},
		"exact version match - with prerelease": {
			partial:  "2.1.0-alpha",
			semver:   "2.1.0-alpha",
			expected: true,
		},
		"major version match": {
			partial:  "1",
			semver:   "1.0.0",
			expected: true,
		},
		"major.minor version match": {
			partial:  "2.1",
			semver:   "2.1.5",
			expected: true,
		},
		"major.minor version match with prerelease": {
			partial:  "1.5",
			semver:   "1.5.0-beta",
			expected: true,
		},
		"major version mismatch": {
			partial:  "2.0.0",
			semver:   "1.0.0",
			expected: false,
		},
		"minor version mismatch": {
			partial:  "1.1.0",
			semver:   "1.0.0",
			expected: false,
		},
		"patch version mismatch": {
			partial:  "1.0.1",
			semver:   "1.0.0",
			expected: false,
		},
		"requested longer than annotated": {
			partial:  "1.0.0-alpha",
			semver:   "1.0.0",
			expected: false,
		},
		"release mismismatch": {
			partial:  "1.0.0-beta",
			semver:   "1.0.0-alpha",
			expected: false,
		},
		"partial IS semver and semver has release": {
			partial:  "1.0.0",
			semver:   "1.0.0-alpha",
			expected: false,
		},
		"release with invalid characters mismatch": {
			partial:  "2.0.0-rc-1@",
			semver:   "2.0.0-rc-1-build-123",
			expected: false,
		},
		"invalid partial version": {
			partial:  "2-shabba",
			semver:   "2.0.0",
			expected: false,
		},
		"another invalid partial version": {
			partial:  "2.0-shabba",
			semver:   "2.0.0",
			expected: false,
		},
		"more invalid partial version": {
			partial:  "2.0.0-foo.bar_baz",
			semver:   "2.0.0",
			expected: false,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			v, err := ParseSemanticVersion(tc.semver)
			require.NoError(t, err, tc.semver)
			result := v.Satisfies(tc.partial)
			require.Equal(t, tc.expected, result,
				"Requested: %s, Annotated: %s\nExpected: %v, Got: %v",
				tc.partial, tc.semver, tc.expected, result)
		})
	}
}
