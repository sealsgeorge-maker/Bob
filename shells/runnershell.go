package shells

import (
	"context"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/shells/runnershell"
)

func WrapShell(shell common.Shell) common.Shell {
	return &RunnerShell{Shell: shell}
}

type RunnerShell struct {
	Shell common.Shell
}

func (s *RunnerShell) GetName() string {
	return "runnershell:" + s.Shell.GetName()
}

func (s *RunnerShell) GetFeatures(features *common.FeaturesInfo) {
	s.Shell.GetFeatures(features)
}

func (s *RunnerShell) IsDefault() bool {
	return s.Shell.IsDefault()
}

func (s *RunnerShell) GetGitCredHelperCommand() string {
	panic("runnershell: git cred helper command not implemented")
}

func (s *RunnerShell) GetEntrypointCommand(info common.ShellScriptInfo, probeFile string) []string {
	if probeFile != "" {
		return []string{"runnershell", "-p", probeFile}
	}

	return []string{"runnershell"}
}

func (s *RunnerShell) GetConfiguration(info common.ShellScriptInfo) (*common.ShellConfiguration, error) {
	base, err := s.Shell.GetConfiguration(info)
	if err != nil {
		return nil, err
	}

	return &common.ShellConfiguration{
		Command:       info.RunnerCommand,
		Arguments:     []string{"runnershell"},
		DockerCommand: []string{info.Build.TmpProjectDir() + "/gitlab-runner-helper", "runnershell"},
		PassFile:      base.PassFile,
		CmdLine:       info.RunnerCommand + " runnershell",
	}, nil
}

func (s *RunnerShell) GenerateSaveScript(info common.ShellScriptInfo, scriptPath, script string) (string, error) {
	writer := &runnershell.Writer{}
	writer.WriteFile(scriptPath, script)
	return writer.Finish(false), nil
}

func (s *RunnerShell) GenerateScript(ctx context.Context, buildStage common.BuildStage, info common.ShellScriptInfo) (string, error) {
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
