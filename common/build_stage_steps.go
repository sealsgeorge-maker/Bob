package common

import (
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v2"

	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

var buildStageSteps = map[BuildStage]string{}

func StepsJSON(stage BuildStage, runScript string) (string, error) {
	if !StageImplementedAsStep(stage) {
		return "", fmt.Errorf("build stage %s is not supported in steps", stage)
	}

	if stage == "step_script" {
		return addStepsPreamble(runScript)
	}

	return buildStageSteps[stage], nil
}

// StageImplementedAsStep returns true if the build stage has a step that can run instead of the generated script
func StageImplementedAsStep(stage BuildStage) bool {
	if stage == "step_script" {
		return true
	}

	_, ok := buildStageSteps[stage]
	return ok
}

func addStepsPreamble(jsonSteps string) (string, error) {
	stepSchema := &schema.Step{}

	err := json.Unmarshal([]byte(jsonSteps), &stepSchema.Run)
	if err != nil {
		return "", fmt.Errorf("unmarshalling steps %q: %w", jsonSteps, err)
	}
	yamlSteps, err := yaml.Marshal(stepSchema)
	if err != nil {
		return "", fmt.Errorf("marshalling steps: %w", err)
	}

	return "{}\n---\n" + string(yamlSteps), nil
}
