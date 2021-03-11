package shells

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/shells/runnershell"
)

func WrapShell(shell common.Shell) common.Shell {
	return &RunnerShell{Shell: shell}
}

type RunnerShell struct {
	Shell common.Shell
}

func (s *RunnerShell) GetName() string {
	return s.Shell.GetName()
}

func (s *RunnerShell) GetFeatures(features *common.FeaturesInfo) {
	s.Shell.GetFeatures(features)
}

func (s *RunnerShell) IsDefault() bool {
	return s.Shell.IsDefault()
}

func (s *RunnerShell) GetGitCredHelperCommand() string {
	panic("runnershell: not implemented")
}

func (s *RunnerShell) fallback(info common.ShellScriptInfo) bool {
	return !info.Build.IsFeatureFlagOn(featureflags.UseRunnerShell) || !common.GetPredefinedEnv(info.Build.CurrentStage())
}

func (s *RunnerShell) GetEntrypointCommand(info common.ShellScriptInfo, probeFile string) []string {
	if s.fallback(info) {
		return s.Shell.GetEntrypointCommand(info, probeFile)
	}

	if probeFile != "" {
		return []string{"runnershell", "-p", probeFile}
	}

	return []string{"runnrershell"}
}

func (s *RunnerShell) GetConfiguration(info common.ShellScriptInfo) (*common.ShellConfiguration, error) {
	return s.Shell.GetConfiguration(info)
}

func (s *RunnerShell) GenerateSaveScript(info common.ShellScriptInfo, scriptPath, script string) (string, error) {
	if s.fallback(info) {
		return s.Shell.GenerateSaveScript(info, scriptPath, script)
	}

	writer := &runnershell.Writer{}
	writer.WriteFile(scriptPath, script)
	return writer.Finish(false), nil
}

func (s *RunnerShell) GenerateScript(ctx context.Context, buildStage common.BuildStage, info common.ShellScriptInfo) (string, error) {
	if s.fallback(info) {
		return s.Shell.GenerateScript(ctx, buildStage, info)
	}

	writer := &runnershell.Writer{}
	writer.Script.TemporaryPath = info.Build.TmpProjectDir()

	cfg, err := s.Shell.GetConfiguration(info)
	if err != nil {
		return "", err
	}

	// Most arbitrary user scripts go to the regular shell. For predefined
	// build stages there's still a couple of user scripts that can be run.
	//
	// For handling these, we open whatever command the underlying shell
	// would typically use and write to stdin any script provided.
	if !cfg.PassFile {
		writer.Script.ShellCommand = append([]string{cfg.Command}, cfg.Arguments...)
	}

	as := new(AbstractShell)
	if err := as.writeScript(ctx, writer, buildStage, info); err != nil {
		return "", err
	}

	return writer.Finish(info.Build.IsDebugTraceEnabled()), nil
}
