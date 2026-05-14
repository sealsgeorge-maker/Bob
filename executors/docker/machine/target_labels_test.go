//go:build !integration

package machine

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/docker"
)

func TestTargetLabelsFromInspect(t *testing.T) {
	tests := map[string]struct {
		in   docker.MachineInfo
		want targetLabels
	}{
		"google driver, all fields populated": {
			in: docker.MachineInfo{
				DriverName:  "google",
				Zone:        "us-east1-d",
				Project:     "gitlab-r-saas-l-s-amd64-2",
				MachineType: "n2d-standard-2",
			},
			want: targetLabels{
				zone:         "us-east1-d",
				region:       "us-east1",
				project:      "gitlab-r-saas-l-s-amd64-2",
				architecture: "amd64",
				machineType:  "n2d-standard-2",
			},
		},
		"google driver, arm64 family": {
			in: docker.MachineInfo{
				DriverName:  "google",
				Zone:        "us-central1-a",
				Project:     "p",
				MachineType: "t2a-standard-4",
			},
			want: targetLabels{
				zone:         "us-central1-a",
				region:       "us-central1",
				project:      "p",
				architecture: "arm64",
				machineType:  "t2a-standard-4",
			},
		},
		"google driver, unknown family yields empty architecture": {
			// Unknown family must not silently mislabel — empty arch is
			// the desired behaviour. New families should be added to
			// gcpFamilyArchitecture as they enter the fleet.
			in: docker.MachineInfo{
				DriverName:  "google",
				Zone:        "europe-west4-a",
				MachineType: "m99-newfamily-4",
			},
			want: targetLabels{
				zone:        "europe-west4-a",
				region:      "europe-west4",
				machineType: "m99-newfamily-4",
			},
		},
		"google driver, regional MIG pre-create state (no zone yet)": {
			// Regional MIG mode: zone is unknown until the MIG places
			// the instance. The state file written by libmachine before
			// driver.Create captures empty Zone. The metric just has an
			// empty target_zone for that emission — better than guessing.
			in: docker.MachineInfo{
				DriverName: "google",
				Project:    "p",
			},
			want: targetLabels{
				project: "p",
			},
		},
		"non-google driver: Inspect normally returns only DriverName, so the rest stay empty": {
			// Inspect itself refuses to surface Zone/MachineType for
			// drivers it doesn't have an explicit schema for. This test
			// case hand-builds a MachineInfo as a defence-in-depth check
			// that targetLabelsFromInspect *also* refuses to derive
			// region/architecture from non-google values — the strip-
			// last-dash heuristic and family-prefix lookup are GCE-only.
			in: docker.MachineInfo{
				DriverName:  "amazonec2",
				Zone:        "us-east-1a",
				MachineType: "m5.large",
			},
			want: targetLabels{},
		},
		"empty info yields empty labels": {
			in:   docker.MachineInfo{},
			want: targetLabels{},
		},
		"malformed zone (no dash) leaves region empty": {
			in: docker.MachineInfo{
				DriverName:  "google",
				Zone:        "unexpected",
				MachineType: "n2-standard-2",
			},
			want: targetLabels{
				zone:         "unexpected",
				architecture: "amd64",
				machineType:  "n2-standard-2",
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, targetLabelsFromInspect(tc.in))
		})
	}
}

func TestArchitectureFromGCPMachineType(t *testing.T) {
	tests := map[string]string{
		"n2d-standard-4":  "amd64",
		"n2-standard-2":   "amd64",
		"n1-standard-1":   "amd64",
		"n4-standard-4":   "amd64",
		"c2-standard-8":   "amd64",
		"c2d-standard-16": "amd64",
		"c3-highmem-4":    "amd64",
		"c3d-highmem-4":   "amd64",
		"c4-standard-8":   "amd64",
		"e2-standard-2":   "amd64",
		"t2a-standard-4":  "arm64",
		"c4a-standard-4":  "arm64",
		// Unknown family — explicit empty rather than guess.
		"m99-foo-4": "",
		// No dash at all: strings.Cut returns the whole string as
		// `before`; not in the map, so empty.
		"weird": "",
		"":      "",
	}
	for in, want := range tests {
		t.Run(in, func(t *testing.T) {
			assert.Equal(t, want, architectureFromGCPMachineType(in))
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
