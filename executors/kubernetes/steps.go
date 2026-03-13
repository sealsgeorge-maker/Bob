package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"

	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/common/buildlogger"
	"gitlab.com/gitlab-org/gitlab-runner/executors/internal/readywriter"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/featureflags"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/retry"
	"gitlab.com/gitlab-org/gitlab-runner/steps"
)

const stepsRunnerBinaryName = "gitlab-runner-helper"

func (s *executor) stepsRunnerBinaryPath() string {
	return path.Join(s.scriptsDir(), stepsRunnerBinaryName)
}

func (s *executor) ensureStepsPod(ctx context.Context) error {
	if s.pod != nil {
		return nil
	}

	if err := s.setupBuildNamespace(ctx); err != nil {
		return fmt.Errorf("setting up build namespace: %w", err)
	}

	if err := s.setupCredentials(ctx); err != nil {
		return fmt.Errorf("setting up credentials: %w", err)
	}

	initContainers, err := s.stepsInitContainers()
	if err != nil {
		return err
	}

	if err := s.setupStepsPod(ctx, initContainers); err != nil {
		return fmt.Errorf("setting up build pod: %w", err)
	}

	if s.Build.IsFeatureFlagOn(featureflags.PrintPodEvents) {
		if err := s.handlePodEvents(); err != nil {
			return err
		}
	}

	var out io.WriteCloser = buildlogger.NewNopCloser(io.Discard)
	if !s.Build.IsFeatureFlagOn(featureflags.PrintPodEvents) {
		out = s.BuildLogger.Stream(buildlogger.StreamExecutorLevel, buildlogger.Stderr)
	}
	defer out.Close()

	if err := s.waitForPod(ctx, out); err != nil {
		return err
	}

	s.captureServiceContainersLogs(ctx, s.pod.Spec.Containers)

	return nil
}

func (s *executor) stepsInitContainers() ([]api.Container, error) {
	bootstrap, err := s.buildStepsBootstrapInitContainer()
	if err != nil {
		return nil, fmt.Errorf("building steps bootstrap init container: %w", err)
	}

	return []api.Container{bootstrap}, nil
}

func (s *executor) buildStepsBootstrapInitContainer() (api.Container, error) {
	pullPolicy, err := s.pullManager.GetPullPolicyFor(helperContainerName)
	if err != nil {
		return api.Container{}, fmt.Errorf("getting pull policy for steps bootstrap: %w", err)
	}

	return api.Container{
		Name:            "init-steps-bootstrap",
		Image:           s.getHelperImage(),
		ImagePullPolicy: pullPolicy,
		Command: []string{
			"gitlab-runner-helper", "steps", "bootstrap", s.stepsRunnerBinaryPath(),
		},
		VolumeMounts: s.stepsVolumeMounts(),
		Resources:    s.initContainerResources(),
		SecurityContext: s.Config.Kubernetes.GetContainerSecurityContext(
			s.Config.Kubernetes.InitPermissionsContainerSecurityContext,
			s.defaultCapDrop()...,
		),
	}, nil
}

// setupStepsPod creates the pod spec and calls the kube API. This is the
// steps-specific equivalent of setupBuildPod.
func (s *executor) setupStepsPod(ctx context.Context, initContainers []api.Container) error {
	s.BuildLogger.Debugln("Setting up steps pod")

	prepareOpts, err := s.createPodConfigPrepareOpts(initContainers)
	if err != nil {
		return err
	}

	podConfig, err := s.stepsPreparePodConfig(prepareOpts)
	if err != nil {
		return err
	}

	s.BuildLogger.Debugln("Checking for ImagePullSecrets or ServiceAccount existence")
	if err := s.checkDependantResources(ctx); err != nil {
		return err
	}

	if s.Build.IsFeatureFlagOn(featureflags.UseAdvancedPodSpecConfiguration) {
		s.BuildLogger.Warningln("Advanced Pod Spec configuration enabled, merging the provided PodSpec to the generated one.")
		podConfig.Spec, err = s.applyPodSpecMerge(&podConfig.Spec)
		if err != nil {
			return err
		}
	}

	s.podWatcher.UpdatePodName(podConfig.GetName())

	s.BuildLogger.Debugln("Creating steps pod")

	s.pod, err = retry.WithValueFn(s, func() (*api.Pod, error) {
		return s.requestPodCreation(ctx, &podConfig, s.configurationOverwrites.namespace)
	}).Run()
	if err != nil {
		return err
	}

	if data, ok := s.Build.ExecutorData.(*executorData); ok {
		data.PodName = s.pod.GetName()
	}

	ownerReferences := s.buildPodReferences()
	if err := s.setOwnerReferencesForResources(ctx, ownerReferences); err != nil {
		return fmt.Errorf("error setting ownerReferences: %w", err)
	}

	s.services, err = s.makePodProxyServices(ctx, ownerReferences)
	return err
}

func (s *executor) stepsPreparePodConfig(opts podConfigPrepareOpts) (api.Pod, error) {
	buildContainer, err := s.stepsBuildContainer()
	if err != nil {
		return api.Pod{}, err
	}

	containers := append([]api.Container{buildContainer}, opts.services...)

	return api.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:        generateNameForK8sResources(s.Build.ProjectUniqueName()),
			Namespace:   s.configurationOverwrites.namespace,
			Labels:      opts.labels,
			Annotations: opts.annotations,
		},
		Spec: api.PodSpec{
			Volumes:                       s.stepsVolumes(),
			SchedulerName:                 s.Config.Kubernetes.SchedulerName,
			ServiceAccountName:            s.configurationOverwrites.serviceAccount,
			AutomountServiceAccountToken:  s.Config.Kubernetes.AutomountServiceAccountToken,
			RestartPolicy:                 api.RestartPolicyNever,
			NodeSelector:                  s.configurationOverwrites.nodeSelector,
			Tolerations:                   s.getPodTolerations(),
			InitContainers:                opts.initContainers,
			Containers:                    containers,
			TerminationGracePeriodSeconds: s.Config.Kubernetes.PodTerminationGracePeriodSeconds,
			ActiveDeadlineSeconds:         s.getPodActiveDeadlineSeconds(),
			ImagePullSecrets:              opts.imagePullSecrets,
			SecurityContext:               s.Config.Kubernetes.GetPodSecurityContext(),
			HostAliases:                   opts.hostAliases,
			Affinity:                      s.Config.Kubernetes.GetAffinity(),
			DNSPolicy:                     s.getDNSPolicy(),
			DNSConfig:                     s.Config.Kubernetes.GetDNSConfig(),
			RuntimeClassName:              s.Config.Kubernetes.RuntimeClassName,
			PriorityClassName:             s.Config.Kubernetes.PriorityClassName,
			Resources:                     s.podResourcesReference(),
		},
	}, nil
}

func (s *executor) stepsBuildContainer() (api.Container, error) {
	kubernetesOptions := s.options.Image.ExecutorOptions.Kubernetes.Expand(s.Build.GetAllVariables())
	securityContext := s.getSecurityContextWithUIDGID(
		string(kubernetesOptions.User),
		buildContainerName,
		s.Config.Kubernetes.BuildContainerSecurityContext,
	)

	if err := s.verifyAllowedImages(containerBuildOpts{
		name:            buildContainerName,
		image:           s.options.Image.Name,
		imageDefinition: s.options.Image,
	}); err != nil {
		return api.Container{}, err
	}

	pullPolicy, err := s.pullManager.GetPullPolicyFor(buildContainerName)
	if err != nil {
		return api.Container{}, err
	}

	// The command is the step-runner serve entrypoint; the image's own
	// entrypoint and cmd are intentionally overridden.
	command := []string{s.stepsRunnerBinaryPath(), "steps", "serve"}
	command = append(command, s.BuildShell.DockerCommand...)

	containerPorts := make([]api.ContainerPort, len(s.options.Image.Ports))
	for i, port := range s.options.Image.Ports {
		containerPorts[i] = api.ContainerPort{ContainerPort: int32(port.Number)}
	}

	return api.Container{
		Name:            buildContainerName,
		Image:           s.options.Image.Name,
		ImagePullPolicy: pullPolicy,
		Command:         command,
		Env:             nil, // step-runner manages env vars over the protocol
		Resources: api.ResourceRequirements{
			Limits:   s.configurationOverwrites.buildLimits,
			Requests: s.configurationOverwrites.buildRequests,
		},
		Ports:           containerPorts,
		VolumeMounts:    s.stepsVolumeMounts(),
		SecurityContext: securityContext,
		Lifecycle:       s.prepareLifecycleHooks(),
		Stdin:           true,
	}, nil
}

func (s *executor) stepsVolumes() []api.Volume {
	volumes := s.getVolumesForConfig()

	if s.isDefaultBuildsDirVolumeRequired() {
		volumes = append(volumes, api.Volume{
			Name: "repo",
			VolumeSource: api.VolumeSource{
				EmptyDir: &api.EmptyDirVolumeSource{},
			},
		})
	}

	// scripts emptyDir: holds the bootstrapped helper binary
	volumes = append(volumes, api.Volume{
		Name: "scripts",
		VolumeSource: api.VolumeSource{
			EmptyDir: &api.EmptyDirVolumeSource{},
		},
	})

	return volumes
}

func (s *executor) stepsVolumeMounts() []api.VolumeMount {
	mounts := []api.VolumeMount{
		{
			Name:      "scripts",
			MountPath: s.scriptsDir(),
		},
	}

	mounts = append(mounts, s.getVolumeMountsForConfig()...)

	if s.isDefaultBuildsDirVolumeRequired() {
		mounts = append(mounts, api.VolumeMount{
			Name:      "repo",
			MountPath: s.AbstractExecutor.RootDir(),
		})
	}

	return mounts
}

// stepsConn wraps bidirectional SPDY streams from a kubectl exec into an
// io.ReadWriteCloser for the step-runner proxy protocol.
type stepsConn struct {
	stdinWriter  *io.PipeWriter
	stdoutReader *io.PipeReader
	cancel       context.CancelFunc
}

func (c *stepsConn) Read(p []byte) (int, error)  { return c.stdoutReader.Read(p) }
func (c *stepsConn) Write(p []byte) (int, error) { return c.stdinWriter.Write(p) }

func (c *stepsConn) Close() error {
	_ = c.stdinWriter.Close()
	c.cancel()
	return c.stdoutReader.Close()
}

// Connect implements the step-runner connection protocol for the Kubernetes
// executor.
//
//nolint:gocognit
func (s *executor) Connect(ctx context.Context) (func() (io.ReadWriteCloser, error), error) {
	switch {
	case s.Build.IsFeatureFlagOn(featureflags.UseConcrete):
		if err := s.ensureStepsPod(ctx); err != nil {
			return nil, fmt.Errorf("ensuring steps pod: %w", err)
		}

	case s.Build.IsFeatureFlagOn(featureflags.UseLegacyKubernetesExecutionStrategy):
		if err := s.setupPodLegacy(ctx); err != nil {
			return nil, fmt.Errorf("setting up pod: %w", err)
		}
	default:
		if err := s.ensurePodsConfigured(ctx); err != nil {
			return nil, fmt.Errorf("ensuring pods configured: %w", err)
		}
	}

	// Separate context for the log stream so we can cancel it
	// independently once the ready marker is detected. After that
	// point all output flows over the bidirectional connection and
	// tailing pod logs is unnecessary.
	logCtx, logCancel := context.WithCancel(ctx)

	stdout := s.BuildLogger.Stream(buildlogger.StreamWorkLevel, buildlogger.Stdout)
	rw, readyCh := readywriter.New(ctx, stdout)

	logs, err := s.kubeClient.CoreV1().Pods(s.pod.Namespace).
		GetLogs(s.pod.Name, &api.PodLogOptions{
			Container: buildContainerName,
			Follow:    true,
		}).Stream(logCtx)
	if err != nil {
		logCancel()
		stdout.Close()
		return nil, fmt.Errorf("streaming build container logs: %w", err)
	}

	logsDone := make(chan error, 1)
	go func() {
		defer logs.Close()
		defer stdout.Close()
		_, err := io.Copy(rw, logs)
		logsDone <- err
	}()

	podStatusCh := s.watchPodStatus(ctx, &podContainerStatusChecker{
		shouldCheckContainerFilter: func(cs api.ContainerStatus) bool {
			return cs.Name == buildContainerName
		},
	})

	var socketPath string
	var readyChOk bool

	select {
	case socketPath, readyChOk = <-readyCh:
		// Step-runner is ready. Kill the log stream — all further
		// output comes over the bidirectional connection.
		logCancel()

		if !readyChOk {
			return nil, fmt.Errorf("step-runner ready channel closed")
		}
		if socketPath == "" {
			return nil, fmt.Errorf("step-runner ready message missing socket path")
		}

	case err := <-logsDone:
		logCancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("build container log stream ended unexpectedly: %w", err)
		}
		return nil, steps.ErrNoStepRunnerButOkay

	case err := <-podStatusCh:
		logCancel()
		if IsKubernetesPodNotFoundError(err) || IsKubernetesPodFailedError(err) {
			return nil, err
		}
		var containerErr *podContainerError
		if errors.As(err, &containerErr) {
			if containerErr.exitCode != 0 {
				return nil, &common.BuildError{Inner: err, ExitCode: containerErr.exitCode}
			}
			return nil, steps.ErrNoStepRunnerButOkay
		}
		return nil, &common.BuildError{Inner: err}

	case err := <-s.podWatcher.Errors():
		logCancel()
		return nil, err

	case <-ctx.Done():
		logCancel()
		return nil, ctx.Err()
	}

	return func() (io.ReadWriteCloser, error) {
		return s.execStepsProxy(ctx, socketPath)
	}, nil
}

// execStepsProxy execs `gitlab-runner-helper steps proxy` in the build
// container and returns a bidirectional stream connected to its stdin/stdout.
func (s *executor) execStepsProxy(ctx context.Context, socketPath string) (io.ReadWriteCloser, error) {
	ctx, cancel := context.WithCancel(ctx)

	req := s.kubeClient.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(s.pod.Name).
		Namespace(s.pod.Namespace).
		SubResource("exec").
		VersionedParams(&api.PodExecOptions{
			Container: buildContainerName,
			Command:   []string{s.stepsRunnerBinaryPath(), "steps", "proxy", "--socket", socketPath},
			Stdin:     true,
			Stdout:    true,
			Stderr:    false,
		}, scheme.ParameterCodec)

	spdyExec, err := remotecommand.NewSPDYExecutor(s.kubeConfig, http.MethodPost, req.URL())
	if err != nil {
		cancel()
		return nil, fmt.Errorf("creating SPDY executor for steps proxy: %w", err)
	}

	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	go func() {
		defer stdinReader.Close()
		defer stdoutWriter.Close()

		streamErr := spdyExec.StreamWithContext(ctx, remotecommand.StreamOptions{
			Stdin:  stdinReader,
			Stdout: stdoutWriter,
		})
		if streamErr != nil {
			_ = stdinReader.CloseWithError(streamErr)
			_ = stdoutWriter.CloseWithError(streamErr)
		}
	}()

	return &stepsConn{
		stdinWriter:  stdinWriter,
		stdoutReader: stdoutReader,
		cancel:       cancel,
	}, nil
}
