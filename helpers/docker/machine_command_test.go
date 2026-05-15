//go:build !integration

package docker

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func guardMachineOperationTest(t *testing.T, name string, callback func(t *testing.T)) {
	tempHomeDir := t.TempDir()

	machineDir := path.Join(tempHomeDir, ".docker", "machine")
	err := os.MkdirAll(machineDir, 0755)
	require.NoError(t, err)

	t.Setenv("MACHINE_STORAGE_PATH", machineDir)
	t.Run(name, callback)
}

func TestList(t *testing.T) {
	guardMachineOperationTest(t, "no machines", func(t *testing.T) {
		err := os.MkdirAll(getMachineDir(), 0755)
		require.NoError(t, err)

		mc := NewMachineCommand()
		hostNames, err := mc.List()
		assert.Empty(t, hostNames)
		assert.NoError(t, err)
	})

	guardMachineOperationTest(t, "one machine", func(t *testing.T) {
		err := os.MkdirAll(getMachineDir(), 0755)
		require.NoError(t, err)

		machineDir := path.Join(getMachineDir(), "machine-1")
		err = os.MkdirAll(machineDir, 0755)
		require.NoError(t, err)

		mc := NewMachineCommand()
		hostNames, err := mc.List()
		assert.Contains(t, hostNames, "machine-1")
		assert.Len(t, hostNames, 1)
		assert.NoError(t, err)
	})

	guardMachineOperationTest(t, "machines directory doesn't exist", func(t *testing.T) {
		mc := NewMachineCommand()
		hostNames, err := mc.List()
		assert.Empty(t, hostNames)
		assert.NoError(t, err)
	})

	guardMachineOperationTest(t, "machines directory is invalid", func(t *testing.T) {
		err := os.MkdirAll(getBaseDir(), 0755)
		require.NoError(t, err)

		err = os.WriteFile(getMachineDir(), []byte{}, 0o600)
		require.NoError(t, err)

		mc := NewMachineCommand()
		hostNames, err := mc.List()
		assert.Empty(t, hostNames)
		assert.Error(t, err)
	})
}

func mockDockerMachineExecutable(t *testing.T) func() {
	tempDir := t.TempDir()

	dmExecutable := filepath.Join(tempDir, "docker-machine")
	if runtime.GOOS == "windows" {
		dmExecutable += ".exe"
	}

	err := os.WriteFile(dmExecutable, []byte{}, 0o777)
	require.NoError(t, err)

	currentDockerMachineExecutable := dockerMachineExecutable
	dockerMachineExecutable = dmExecutable

	return func() {
		dockerMachineExecutable = currentDockerMachineExecutable
	}
}

var dockerMachineCommandArgs = []string{"version", "--help"}

func getDockerMachineCommandExpectedArgs(token string) []string {
	if token == "" {
		token = "no-report"
	}

	return []string{dockerMachineExecutable, fmt.Sprintf("--bugsnag-api-token=%s", token), "version", "--help"}
}

var dockerMachineCommandTests = map[string]struct {
	tokenEnvValue string
	expectedArgs  func() []string
}{
	"MACHINE_BUGSNAG_API_TOKEN is defined by the user": {
		tokenEnvValue: "some-other-token",
		expectedArgs:  func() []string { return getDockerMachineCommandExpectedArgs("some-other-token") },
	},
	"MACHINE_BUGSNAG_API_TOKEN is not defined by the user": {
		tokenEnvValue: "",
		expectedArgs:  func() []string { return getDockerMachineCommandExpectedArgs("") },
	},
}

func TestInspect(t *testing.T) {
	// writeConfig drops a config.json file in the per-machine state dir
	// like docker-machine would.
	writeConfig := func(t *testing.T, name, content string) {
		t.Helper()
		dir := filepath.Join(getMachineDir(), name)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o644))
	}

	guardMachineOperationTest(t, "google driver populates Zone / MachineType / Project", func(t *testing.T) {
		writeConfig(t, "m1", `{
			"DriverName": "google",
			"Driver": {
				"Zone": "us-east1-c",
				"MachineType": "n2d-standard-4",
				"Project": "gitlab-r-saas-l-m-amd64-1",
				"SomeOtherField": "ignored"
			}
		}`)

		mc := NewMachineCommand()
		info, err := mc.Inspect("m1")
		require.NoError(t, err)
		assert.Equal(t, MachineInfo{
			DriverName:  "google",
			Zone:        "us-east1-c",
			MachineType: "n2d-standard-4",
			Project:     "gitlab-r-saas-l-m-amd64-1",
		}, info)
	})

	guardMachineOperationTest(t, "non-google driver returns only DriverName", func(t *testing.T) {
		// Even though Zone / MachineType are physically present in the
		// file, Inspect must NOT surface them — the consumer's GCE-style
		// heuristics would produce nonsense for AWS-style values.
		writeConfig(t, "m2", `{
			"DriverName": "amazonec2",
			"Driver": {
				"Zone": "us-east-1a",
				"MachineType": "m5.large",
				"Project": "should-not-leak"
			}
		}`)

		mc := NewMachineCommand()
		info, err := mc.Inspect("m2")
		require.NoError(t, err)
		assert.Equal(t, MachineInfo{DriverName: "amazonec2"}, info)
	})

	guardMachineOperationTest(t, "missing config file returns error", func(t *testing.T) {
		mc := NewMachineCommand()
		_, err := mc.Inspect("does-not-exist")
		require.Error(t, err)
	})

	guardMachineOperationTest(t, "malformed JSON returns error", func(t *testing.T) {
		writeConfig(t, "m3", `{not json`)

		mc := NewMachineCommand()
		_, err := mc.Inspect("m3")
		require.Error(t, err)
	})

	guardMachineOperationTest(t, "google ResolvedZone / ResolvedMachineType take precedence", func(t *testing.T) {
		// docker-machine!168's post-create discovery writes
		// ResolvedZone / ResolvedMachineType after a MIG-mode create,
		// because the MIG (or Flex policy) owns placement and the
		// operator's flag values are ignored. Inspect must surface the
		// resolved values when present.
		writeConfig(t, "mig-resolved", `{
			"DriverName": "google",
			"Driver": {
				"Zone": "us-central1-a",
				"MachineType": "n1-standard-1",
				"Project": "iwiedler-x",
				"ResolvedZone": "us-east1-c",
				"ResolvedMachineType": "n2-standard-2"
			}
		}`)
		mc := NewMachineCommand()
		info, err := mc.Inspect("mig-resolved")
		require.NoError(t, err)
		assert.Equal(t, MachineInfo{
			DriverName:  "google",
			Zone:        "us-east1-c",
			MachineType: "n2-standard-2",
			Project:     "iwiedler-x",
		}, info, "ResolvedZone and ResolvedMachineType must override the operator-intent fields")
	})

	guardMachineOperationTest(t, "google falls back to Zone / MachineType when Resolved fields absent", func(t *testing.T) {
		// Non-MIG callers never populate Resolved*; Inspect must keep
		// returning the operator-intent values unchanged.
		writeConfig(t, "non-mig", `{
			"DriverName": "google",
			"Driver": {
				"Zone": "us-east1-b",
				"MachineType": "n2d-standard-4",
				"Project": "p"
			}
		}`)
		mc := NewMachineCommand()
		info, err := mc.Inspect("non-mig")
		require.NoError(t, err)
		assert.Equal(t, MachineInfo{
			DriverName:  "google",
			Zone:        "us-east1-b",
			MachineType: "n2d-standard-4",
			Project:     "p",
		}, info)
	})

	guardMachineOperationTest(t, "missing Driver subobject leaves driver fields empty", func(t *testing.T) {
		// libmachine writes the file early in the create flow; a very
		// stale or pre-PreCreate state might lack the Driver block.
		// Must not error — just no driver-specific data to surface.
		writeConfig(t, "m4", `{"DriverName": "google"}`)

		mc := NewMachineCommand()
		info, err := mc.Inspect("m4")
		require.NoError(t, err)
		assert.Equal(t, MachineInfo{DriverName: "google"}, info)
	})
}

func TestNewDockerMachineCommand(t *testing.T) {
	for tn, tc := range dockerMachineCommandTests {
		t.Run(tn, func(t *testing.T) {
			err := os.Setenv("MACHINE_BUGSNAG_API_TOKEN", tc.tokenEnvValue)
			require.NoError(t, err)

			ctx, ctxCancelFn := context.WithTimeout(t.Context(), 1*time.Hour)
			defer ctxCancelFn()

			cmd := newDockerMachineCommand(ctx, dockerMachineCommandArgs...)

			assert.Equal(t, tc.expectedArgs(), cmd.Args)
			assert.NotEmpty(t, cmd.Env)
		})
	}
}
