package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
)

type executor struct {
	executors.AbstractExecutor
	plugin ExecutorPlugin
}

// Prepare prepares the environment for build execution. e.g. connects to SSH, creates containers.
func (p *executor) Prepare(options common.ExecutorPrepareOptions) error {
	if err := p.AbstractExecutor.Prepare(options); err != nil {
		return err
	}

	data, ok := options.Build.ExecutorData.(*pluginExecutorData)
	if !ok || data.client == nil {
		return fmt.Errorf("plugin executor data missing or invalid; ensure Acquire succeeded")
	}
	p.plugin = data.client

	return nil
}

func (p *executor) executeJob(conn ExecutionStream, cmd common.ExecutorCommand) error {
	errCh := make(chan error, 2)
	trace := p.BuildLogger.Stream(buildlogger.StreamWorkLevel, buildlogger.Stdout)
	go func() {
		_, err := io.Copy(trace, conn)
		if err != nil && !errors.Is(err, io.EOF) {
			errCh <- fmt.Errorf("stream read error: %w", err)
			return
		}
		errCh <- nil
	}()

	go func() {
		_, err := io.WriteString(conn, cmd.Script)
		if err != nil {
			errCh <- fmt.Errorf("stream write error: %w", err)
			return
		}
		errCh <- nil
	}()

	ctx := cmd.Context
	for i := 0; i < 2; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errCh:
			if err != nil {
				return err
			}
		}
	}

	if exitCode := conn.ExitCode(); exitCode != 0 {
		return &common.BuildError{Inner: fmt.Errorf("script exited with code %d", exitCode)}
	}

	return nil
}

// Run executes a command on the prepared environment.
func (p *executor) Run(cmd common.ExecutorCommand) error {
	ctx := cmd.Context

	reservation, err := p.plugin.Reserve(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = p.plugin.Unreserve(ctx, reservation) }()

	credentials, err := p.prepareCredentials()
	if err != nil {
		return err
	}

	workloadOptions, err := p.plugin.WorkloadOptions(ctx, p.buildSpec())
	if err != nil {
		return err
	}

	trace := p.BuildLogger.Stream(buildlogger.StreamWorkLevel, buildlogger.Stdout)
	if err := p.plugin.Create(ctx, credentials, reservation, trace, workloadOptions); err != nil {
		return err
	}

	conn, err := p.plugin.Connect(ctx, credentials)
	if err != nil {
		return err
	}
	defer conn.Close()

	return p.executeJob(conn, cmd)
}

func (p *executor) prepareCredentials() (Credentials, error) {
	if p.Build == nil {
		return Credentials{}, errors.New("build context is missing")
	}

	creds := Credentials{
		JobID:     strconv.FormatInt(p.Build.ID, 10),
		ProjectID: strconv.FormatInt(p.Build.JobInfo.ProjectID, 10),
		Variables: make(map[string]string),
	}

	for _, v := range p.Build.GetAllVariables() {
		creds.Variables[v.Key] = v.Value
	}

	// StatePayload carries the job token so the runner can re-authenticate
	// a trace after a restart. The plugin receives this opaque bytes field
	// and must treat it as a secret; it is not intended for general use.
	creds.StatePayload = []byte(p.Build.Token)

	return creds, nil
}

func (p *executor) buildSpec() Spec {
	spec := Spec{
		Variables: make(map[string]string),
		Config:    make(map[string]interface{}),
	}

	for _, service := range p.Build.Services {
		spec.Services = append(spec.Services, service.Name)
	}
	for _, v := range p.Build.GetAllVariables() {
		spec.Variables[v.Key] = v.Value
	}

	return spec
}

func (p *executor) Cleanup() {
	if p.plugin != nil && p.Build != nil {
		creds, _ := p.prepareCredentials()
		_ = p.plugin.Delete(context.Background(), creds)
	}
	p.AbstractExecutor.Cleanup()
}

func (p *executor) Shell() *common.ShellScriptInfo {
	shell := p.Config.Shell
	if shell == "" {
		shell = "bash"
	}
	return &common.ShellScriptInfo{
		Shell:         shell,
		Type:          common.NormalShell,
		RunnerCommand: "gitlab-runner",
	}
}
