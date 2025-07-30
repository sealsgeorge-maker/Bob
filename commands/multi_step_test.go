package commands

import (
	"testing"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func TestShouldUseStepExecutor(t *testing.T) {
	cmd := &RunCommand{}

	tests := []struct {
		name        string
		runnerCfg   *common.RunnerConfig
		jobData     *common.JobResponse
		expected    bool
		description string
	}{
		{
			name: "step executor with run field",
			runnerCfg: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Executor: "step",
				},
			},
			jobData: &common.JobResponse{
				Run: "- run: echo hello",
			},
			expected:    true,
			description: "Should use step executor for step executor with run field",
		},
		{
			name: "step executor without run field",
			runnerCfg: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Executor: "step",
				},
			},
			jobData: &common.JobResponse{
				Run: "",
			},
			expected:    true,
			description: "Should use step executor for step executor without run field (error handled later)",
		},
		{
			name: "docker executor with run field",
			runnerCfg: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Executor: "docker",
				},
			},
			jobData: &common.JobResponse{
				Run: "- run: echo hello",
			},
			expected:    false,
			description: "Should not use step executor for non-step executor",
		},
		{
			name: "kubernetes executor",
			runnerCfg: &common.RunnerConfig{
				RunnerSettings: common.RunnerSettings{
					Executor: "kubernetes",
				},
			},
			jobData: &common.JobResponse{
				Run: "- run: echo hello",
			},
			expected:    false,
			description: "Should not use step executor for kubernetes executor",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := cmd.shouldUseStepExecutor(tt.runnerCfg, tt.jobData)
			if result != tt.expected {
				t.Errorf("%s: expected %v, got %v", tt.description, tt.expected, result)
			}
		})
	}
}

func TestTransformServices(t *testing.T) {
	cmd := &RunCommand{}

	services := common.Services{
		{
			Name:       "postgres:13",
			Alias:      "db",
			Command:    []string{"postgres"},
			Entrypoint: []string{"/docker-entrypoint.sh"},
			Variables: common.JobVariables{
				{Key: "POSTGRES_DB", Value: "test"},
				{Key: "POSTGRES_USER", Value: "user"},
			},
		},
		{
			Name:  "redis:6",
			Alias: "cache",
		},
	}

	result := cmd.transformServices(services)

	if len(result) != 2 {
		t.Errorf("Expected 2 services, got %d", len(result))
	}

	// Check first service
	firstService := result[0]
	if firstService["name"] != "postgres:13" {
		t.Errorf("Expected service name 'postgres:13', got '%v'", firstService["name"])
	}

	if firstService["alias"] != "db" {
		t.Errorf("Expected service alias 'db', got '%v'", firstService["alias"])
	}

	variables, ok := firstService["variables"].(map[string]string)
	if !ok {
		t.Error("Expected variables to be map[string]string")
	} else {
		if variables["POSTGRES_DB"] != "test" {
			t.Errorf("Expected POSTGRES_DB='test', got '%s'", variables["POSTGRES_DB"])
		}
	}

	// Check second service
	secondService := result[1]
	if secondService["name"] != "redis:6" {
		t.Errorf("Expected service name 'redis:6', got '%v'", secondService["name"])
	}
}

func TestTransformVariables(t *testing.T) {
	cmd := &RunCommand{}

	variables := common.JobVariables{
		{Key: "CI_JOB_ID", Value: "123", Public: true},
		{Key: "SECRET_VAR", Value: "secret", Masked: true},
		{Key: "FILE_VAR", Value: "content", File: true},
	}

	result := cmd.transformVariables(variables)

	if len(result) != 3 {
		t.Errorf("Expected 3 variables, got %d", len(result))
	}

	// Check that all properties are preserved
	for i, variable := range result {
		original := variables[i]
		if variable.Key != original.Key {
			t.Errorf("Expected key '%s', got '%s'", original.Key, variable.Key)
		}
		if variable.Value != original.Value {
			t.Errorf("Expected value '%s', got '%s'", original.Value, variable.Value)
		}
		if variable.Masked != original.Masked {
			t.Errorf("Expected masked %v, got %v", original.Masked, variable.Masked)
		}
		if variable.File != original.File {
			t.Errorf("Expected file %v, got %v", original.File, variable.File)
		}
	}
}
