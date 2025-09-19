package common

import (
	"encoding/json"
	"fmt"
	"strconv"

	"gopkg.in/yaml.v2"

	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

// Presumably these would be steps proto so we don't have to use string templates
var buildStageSteps = map[BuildStage]func(*Build) string{
	BuildStageUploadOnSuccessArtifacts: func(b *Build) string {
		template := `
spec:
---
run:
  - name: upload_artifacts
    step: ./../../../../../../../../../../../runner-steps/upload-artifact.yml
    inputs:
      token: "%s"
      id: "%s"
      file_path: "%s"`

		return fmt.Sprintf(template, b.Token, strconv.FormatInt(b.ID, 10), b.Artifacts[0].Paths[0])
	},
}

func StepsJSON(stage BuildStage, build *Build) (string, error) {
	if !StageImplementedAsStep(stage) {
		return "", fmt.Errorf("build stage %s is not supported in steps", stage)
	}

	if stage == "step_script" {
		return addStepsPreamble(build.JobResponse.Run)
	}

	return buildStageSteps[stage](build), nil
}

// StageImplementedAsStep returns true if the build stage has a step that can run instead of the generated script
func StageImplementedAsStep(stage BuildStage) bool {
	if stage == "step_script" {
		return true
	}

	_, ok := buildStageSteps[stage]
	return ok
}

func StageMustRunOnBuildContainerWhenStep(stage BuildStage) bool {
	return stage == BuildStageUploadOnSuccessArtifacts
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
