package plugin

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"sync"

	goplugin "github.com/hashicorp/go-plugin"
	"github.com/sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/executors"
	"gitlab.com/gitlab-org/gitlab-runner/network"
)

type pluginExecutorData struct {
	client     ExecutorPlugin
	grpcClient *goplugin.Client
}

func (d *pluginExecutorData) LogFields() map[string]string {
	return map[string]string{}
}

type provider struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (p *provider) CanCreate() bool {
	return true
}

func (p *provider) Create() common.Executor {
	return &executor{
		AbstractExecutor: executors.AbstractExecutor{
			ExecutorOptions: executors.ExecutorOptions{
				DefaultCustomBuildsDirEnabled: true,
				DefaultBuildsDir:              "builds",
				DefaultCacheDir:               "cache",
				SharedBuildsDir:               false,
				Shell: common.ShellScriptInfo{
					Shell:         p.GetDefaultShell(),
					Type:          common.NormalShell,
					RunnerCommand: "gitlab-runner",
				},
				ShowHostname: false,
			},
		},
	}
}

func (p *provider) Acquire(config *common.RunnerConfig) (common.ExecutorData, error) {
	clientConfig, err := discoverPlugin(config.Plugin.PluginPath)
	if err != nil {
		return nil, err
	}
	grpcClient := goplugin.NewClient(&clientConfig)

	rpcClient, err := grpcClient.Client()
	if err != nil {
		grpcClient.Kill()
		return nil, err
	}

	raw, err := rpcClient.Dispense(ExecutorPluginName)
	if err != nil {
		grpcClient.Kill()
		return nil, err
	}

	client, ok := raw.(ExecutorPlugin)
	if !ok {
		grpcClient.Kill()
		return nil, fmt.Errorf("dispensed plugin does not implement ExecutorPlugin")
	}

	data := &pluginExecutorData{
		client:     client,
		grpcClient: grpcClient,
	}

	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.cancel = cancel
	p.mu.Unlock()
	go p.runDiscovery(ctx, data.client, config)

	return data, nil
}

func (p *provider) runDiscovery(ctx context.Context, client ExecutorPlugin, config *common.RunnerConfig) {
	store := newCursorStore(config)
	currentCursor, err := store.Load()
	if err != nil {
		logrus.WithError(err).Warn("Failed to load plugin cursor; starting from 0")
		currentCursor = 0
	}

	err = client.Discover(ctx, currentCursor, true, func(creds Credentials, newCursor uint64) error {
		if err := p.handleDiscoveredWorkload(ctx, client, creds, config); err != nil {
			logrus.WithError(err).Errorf("Failed to handle discovered workload %s", creds.JobID)
			return err
		}
		if saveErr := store.Save(newCursor); saveErr != nil {
			logrus.WithError(saveErr).Warn("Failed to save plugin cursor")
		}
		return nil
	})

	if err != nil && ctx.Err() == nil {
		logrus.WithError(err).Error("Plugin discovery stream failed")
	}
}

func (p *provider) handleDiscoveredWorkload(ctx context.Context, client ExecutorPlugin, creds Credentials, config *common.RunnerConfig) error {
	if len(creds.StatePayload) == 0 {
		logrus.Warnf("Discovered job %s lacks a job token. Garbage collecting.", creds.JobID)
		return client.Delete(ctx, creds)
	}

	jobID, err := strconv.ParseInt(creds.JobID, 10, 64)
	if err != nil {
		return client.Delete(ctx, creds)
	}

	jobToken := string(creds.StatePayload)

	// Use the job token to authenticate the re-attached trace
	jobCredentials := &common.JobCredentials{
		ID:    jobID,
		Token: jobToken,
		URL:   config.URL,
	}

	networkClient := network.NewGitLabClient()
	buildTrace, err := networkClient.ProcessJob(*config, jobCredentials)
	if err != nil {
		return fmt.Errorf("failed to re-authenticate job trace: %w", err)
	}

	go p.resumeJobStream(ctx, client, buildTrace, creds)
	return nil
}

func (p *provider) resumeJobStream(ctx context.Context, client ExecutorPlugin, trace common.JobTrace, creds Credentials) {
	conn, err := client.Connect(ctx, creds)
	if err != nil {
		wrappedErr := fmt.Errorf("failed to reconnect to plugin: %w", err)
		if failErr := trace.Fail(wrappedErr, common.JobFailureData{Reason: common.RunnerSystemFailure}); failErr != nil {
			logrus.WithError(failErr).Error("failed to mark job as failed after reconnect error")
		}
		return
	}
	defer conn.Close()

	_, _ = io.WriteString(trace, "\n\x1b[33;1m[Runner] Daemon restarted. Re-attached to running plugin workload...\x1b[0m\n\n")

	_, err = io.Copy(trace, conn)
	if err != nil && err != io.EOF {
		wrappedErr := fmt.Errorf("stream read error during re-attachment: %w", err)
		if failErr := trace.Fail(wrappedErr, common.JobFailureData{Reason: common.RunnerSystemFailure}); failErr != nil {
			logrus.WithError(failErr).Error("failed to mark job as failed after stream error")
		}
		return
	}

	if exitCode := conn.ExitCode(); exitCode != 0 {
		wrappedErr := fmt.Errorf("script exited with code %d", exitCode)
		if failErr := trace.Fail(wrappedErr, common.JobFailureData{
			Reason:   common.ScriptFailure,
			ExitCode: exitCode,
		}); failErr != nil {
			logrus.WithError(failErr).Error("failed to mark job as failed after non-zero exit")
		}
	} else {
		if err := trace.Success(); err != nil {
			logrus.WithError(err).Error("failed to mark job as successful")
		}
	}
}

func (p *provider) Release(config *common.RunnerConfig, data common.ExecutorData) {
	p.mu.Lock()
	cancel := p.cancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if d, ok := data.(*pluginExecutorData); ok && d.grpcClient != nil {
		d.grpcClient.Kill()
	}
}

func (p *provider) GetFeatures(features *common.FeaturesInfo) error {
	features.Variables = true
	features.Image = true
	features.Services = true
	features.Artifacts = true
	features.Cache = true
	features.Session = false
	return nil
}

func (p *provider) GetDefaultShell() string {
	return "bash"
}

func (p *provider) GetConfigInfo(input *common.RunnerConfig, output *common.ConfigInfo) {
}

func NewProvider() common.ExecutorProvider {
	return &provider{}
}
