package machine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractTargetLabels(t *testing.T) {
	tests := map[string]struct {
		driver string
		opts   []string
		want   targetLabels
	}{
		"google driver with zone, project, and machine-type": {
			driver: "google",
			opts: []string{
				"google-project=gitlab-r-saas-l-s-amd64-2",
				"google-zone=us-east1-d",
				"google-machine-type=n2d-standard-2",
				"google-disk-size=30",
			},
			want: targetLabels{
				zone:         "us-east1-d",
				region:       "us-east1",
				project:      "gitlab-r-saas-l-s-amd64-2",
				machineType:  "n2d-standard-2",
				architecture: "amd64",
			},
		},
		"google driver with arm64 sku": {
			driver: "google",
			opts: []string{
				"google-zone=us-central1-a",
				"google-machine-type=t2a-standard-8",
				"google-project=gitlab-r-saas-l-l-arm64-1",
			},
			want: targetLabels{
				zone:         "us-central1-a",
				region:       "us-central1",
				project:      "gitlab-r-saas-l-l-arm64-1",
				machineType:  "t2a-standard-8",
				architecture: "arm64",
			},
		},
		"google driver with unknown SKU family leaves architecture empty": {
			driver: "google",
			opts: []string{
				"google-zone=us-east1-b",
				"google-machine-type=weird-future-standard-1",
			},
			want: targetLabels{
				zone:        "us-east1-b",
				region:      "us-east1",
				machineType: "weird-future-standard-1",
			},
		},
		"google driver with no location opts returns empty struct": {
			driver: "google",
			opts:   []string{"google-label=foo:bar"},
			want:   targetLabels{},
		},
		"non-google driver returns empty struct even with matching-looking opts": {
			driver: "amazonec2",
			opts: []string{
				"amazonec2-region=us-east-1",
				"amazonec2-instance-type=t3.small",
			},
			want: targetLabels{},
		},
		"zone without dash leaves region empty (no guessing)": {
			driver: "google",
			opts:   []string{"google-zone=weirdzone"},
			want: targetLabels{
				zone: "weirdzone",
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := extractTargetLabels(tc.driver, tc.opts)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestActionLabels(t *testing.T) {
	got := actionLabels("creation-failed", targetLabels{
		zone:         "us-east1-d",
		region:       "us-east1",
		project:      "p",
		architecture: "amd64",
		machineType:  "n2d-standard-2",
	})
	assert.Equal(t, []string{
		"creation-failed",
		"us-east1-d",
		"us-east1",
		"p",
		"amd64",
		"n2d-standard-2",
	}, got)
	// Label order must match the CounterVec schema.
	assert.Equal(t, 1+len(targetLabelNames), len(got))
}
