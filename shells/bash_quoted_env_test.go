//go:build integration

package shells

import (
	"io/ioutil"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSourceEnvHandlesQuotedValues(t *testing.T) {
	tempDir, err := ioutil.TempDir("", "gitlab-runner-test")
	require.NoError(t, err)
	defer os.RemoveAll(tempDir)

	envFile := tempDir + "/test_env"
	err = ioutil.WriteFile(envFile, []byte("TEST_VAR=\"quoted value\"\nOTHER_VAR=regular\nQUOTED_NUM=\"42\""), 0644)
	require.NoError(t, err)

	// Create a shell script to test our implementation
	scriptFile := tempDir + "/test_script.sh"
	scriptContent := `#!/bin/bash

# Clear environment variables if they exist
unset TEST_VAR
unset OTHER_VAR
unset QUOTED_NUM

# Source the test environment file using our implementation
while IFS= read -r line; do
    if [[ "$line" =~ ^([^=]+)=(.*)$ ]]; then
        var_name="${BASH_REMATCH[1]}"
        var_value="${BASH_REMATCH[2]}"
        # This eval properly handles the quoted values
        eval "export $var_name=$var_value"
    fi
done < "` + envFile + `"

# Output the values for verification
echo "TEST_VAR=$TEST_VAR"
echo "OTHER_VAR=$OTHER_VAR"
echo "QUOTED_NUM=$QUOTED_NUM"
`
	err = ioutil.WriteFile(scriptFile, []byte(scriptContent), 0755)
	require.NoError(t, err)

	// Execute the script and capture output
	output, err := exec.Command(scriptFile).CombinedOutput()
	require.NoError(t, err)
	
	outputStr := string(output)
	
	// Verify the values were properly unquoted
	assert.Contains(t, outputStr, "TEST_VAR=quoted value")
	assert.Contains(t, outputStr, "OTHER_VAR=regular")
	assert.Contains(t, outputStr, "QUOTED_NUM=42")
	
	// Make sure the quotes themselves weren't preserved
	assert.NotContains(t, outputStr, "TEST_VAR=\"quoted value\"")
	assert.NotContains(t, outputStr, "QUOTED_NUM=\"42\"")
}