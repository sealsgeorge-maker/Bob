package integration_test

import (
	"regexp"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil"
)

func TestCanRunAScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script steps are not supported on Windows")
	}

	t.Run("script can set export variable", func(t *testing.T) {
		stepYml := `
spec:
---
run:
  - name: set_env
    script: echo "{\"name\":\"MESSAGE\",\"value\":\"Hi\"}" > ${{ export_file }}
  - name: use_env
    script: echo ${{ env.MESSAGE }}`

		_, logs, err := testutil.StepRunner(t).Run(stepYml)
		require.NoError(t, err)
		require.Contains(t, logs, "Hi")
	})

	t.Run("script does not run in the step directory", func(t *testing.T) {
		stepYml := `
spec:
---
run:
  - name: print_work_dir_a
    script: pwd
  - name: print_work_dir_b
    script: pwd`

		_, logs, err := testutil.StepRunner(t).Run(stepYml)
		require.NoError(t, err)

		reStepA := regexp.MustCompile(`.*print_work_dir_a.*\n(.*?)\n`)
		stepAPwd := reStepA.FindStringSubmatch(logs)
		require.Len(t, stepAPwd, 2)

		reStepB := regexp.MustCompile(`.*print_work_dir_b.*\n(.*?)\n`)
		stepBPwd := reStepB.FindStringSubmatch(logs)
		require.Len(t, stepBPwd, 2)
		require.Equal(t, stepAPwd[1], stepBPwd[1]) // check the logged pwd values are the same
	})
}
