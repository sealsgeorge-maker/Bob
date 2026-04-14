package integration_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil"
)

func TestComplexStepExample(t *testing.T) {
	yaml := `
spec: {}
---
run:
  - name: greet_steppy
    func: ./steps/greeting
    inputs:
      name: steppy
      hungry: true
      favorites:
        foods: [hamburger]
  - name: greet_the_crew
    func: ./steps/crew
    inputs: {}
  - name: greet_joe
    func: ./steps/greeting
    inputs:
      name: joe
      age: 42
      favorites:
        characters: 
          - ${{steps.greet_the_crew.outputs.crew_name_1}}
          - ${{steps.greet_the_crew.outputs.crew_name_2}}
`
	expectedLog := `\x1b[32;1mRunning step name=greet_steppy\x1b[0;m
meet steppy who is 1 likes {"foods": ["hamburger"]} and is hungry true
\x1b[32;1mRunning step name=greet_sponge_bob\x1b[0;m
meet sponge bob who is 5 likes {"pants": "square"} and is hungry false
\x1b[32;1mRunning step name=greet_patrick_star\x1b[0;m
meet patrick star who is 7 likes {"color": "red"} and is hungry true
\x1b[32;1mRunning step name=greet_joe\x1b[0;m
meet joe who is 42 likes {"characters": ["sponge bob", "patrick star"]} and is hungry false
`
	expectedLog = strings.ReplaceAll(expectedLog, `\x1b`, "\x1b")
	result, logs, err := testutil.StepRunner(t).Run(yaml)
	require.NoError(t, err)
	require.Contains(t, logs, expectedLog)
	require.Len(t, result.SubStepResults, 3)
}
