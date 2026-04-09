package cmd

import (
	"github.com/spf13/cobra"
)

// stepRunnerVersion is set when the step-runner is compiled in the Dockerfile
var stepRunnerVersion = "UNKNOWN"

func NewRootCmd() *cobra.Command {
	return &cobra.Command{
		Use:          "step-runner",
		Short:        "Step-Runner executes a series of CI steps",
		SilenceUsage: true,
		Version:      stepRunnerVersion,
	}
}
