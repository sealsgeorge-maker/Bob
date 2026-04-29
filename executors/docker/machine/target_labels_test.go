//go:build !integration

package machine

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestTargetLabelsFromConfig(t *testing.T) {
	tests := map[string]struct {
		in   common.DockerMachineTarget
		want targetLabels
	}{
		"all fields populated": {
			in: common.DockerMachineTarget{
				Zone:         "us-east1-d",
				Region:       "us-east1",
				Project:      "gitlab-r-saas-l-s-amd64-2",
				Architecture: "amd64",
				MachineType:  "n2d-standard-2",
			},
			want: targetLabels{
				zone:         "us-east1-d",
				region:       "us-east1",
				project:      "gitlab-r-saas-l-s-amd64-2",
				architecture: "amd64",
				machineType:  "n2d-standard-2",
			},
		},
		"empty config yields empty labels": {
			in:   common.DockerMachineTarget{},
			want: targetLabels{},
		},
		"partial config carries only what's set": {
			in: common.DockerMachineTarget{
				Zone:   "us-central1-a",
				Region: "us-central1",
			},
			want: targetLabels{
				zone:   "us-central1-a",
				region: "us-central1",
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, targetLabelsFromConfig(tc.in))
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
