package labels

import (
	"errors"
	"fmt"
	"strconv"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const (
	// runnerLabelNamespace is used to build the k8s objects' labels and annotations, and for checking if user-defined
	// labels and label overwrites are allowed; i.e. labels within this namespace cannot be set or overwritten by
	// users, though other labels can.
	runnerLabelNamespace = "runner.gitlab.com"
)

var (
	ErrMissingConfiguration = errors.New("missing configuration")
)

type Factory struct {
	JobFactory    *JobFactory
	RunnerFactory *RunnerFactory
}

func NewFactory(build *common.Build, runnerConfig *common.RunnerConfig) (*Factory, error) {
	jf, err := NewJobFactory(build)
	if err != nil {
		return nil, err
	}

	rf, err := NewRunnerFactory(runnerConfig)
	if err != nil {
		return nil, err
	}

	f := &Factory{
		JobFactory:    jf,
		RunnerFactory: rf,
	}

	return f, nil
}

func (f *Factory) Labels() Labels {
	return Labels{
		f.JobFactory.LegacyPod(),
		f.JobFactory.Pod(),
		f.JobFactory.ProjectID(),
		f.JobFactory.ProjectName(),
		f.JobFactory.ProjectNamespaceID(),
		f.JobFactory.ProjectNamespace(),
		f.JobFactory.ProjectRootNamespaceID(),
		f.JobFactory.ProjectRootNamespace(),
		f.JobFactory.ProjectOrganizationID(),
		f.JobFactory.ProjectGitLabInstanceUUID(),
		f.RunnerFactory.ManagerName(),
		f.RunnerFactory.ManagerShortID(),
		f.RunnerFactory.ManagerSystemID(),
	}
}

func (f *Factory) Annotations() Labels {
	return Labels{
		f.JobFactory.JobID(),
		f.JobFactory.JobName(),
		f.JobFactory.JobURL(),
		f.JobFactory.JobSHA(),
		f.JobFactory.JobBeforeSHA(),
		f.JobFactory.JobRef(),
		f.JobFactory.JobTimeout(),
		f.JobFactory.ProjectID(),
	}
}

type RunnerFactory struct {
	runnerConfig *common.RunnerConfig
}

func NewRunnerFactory(runnerConfig *common.RunnerConfig) (*RunnerFactory, error) {
	if runnerConfig == nil {
		return nil, fmt.Errorf("%w: runnerConfig", ErrMissingConfiguration)
	}

	f := &RunnerFactory{
		runnerConfig: runnerConfig,
	}

	return f, nil
}

func (f *RunnerFactory) ManagerName() Label {
	return NewLabel(
		RunnerLabelKey("manager", "name"),
		SanitizeLabel(f.runnerConfig.Name),
	)
}

func (f *RunnerFactory) ManagerShortID() Label {
	return NewLabel(
		RunnerLabelKey("manager", "id-short"),
		SanitizeLabel(f.runnerConfig.ShortDescription()),
	)
}

func (f *RunnerFactory) ManagerSystemID() Label {
	return NewLabel(
		RunnerLabelKey("manager", "system-id"),
		SanitizeLabel(f.runnerConfig.SystemID),
	)
}

type JobFactory struct {
	build *common.Build
}

func NewJobFactory(build *common.Build) (*JobFactory, error) {
	if build == nil {
		return nil, fmt.Errorf("%w: build", ErrMissingConfiguration)
	}

	f := &JobFactory{
		build: build,
	}

	return f, nil
}

// LegacyPod provides label with the pod name
//
// DEPRECATED: Retained for backwards compatibility, may be removed in future release!
func (f *JobFactory) LegacyPod() Label {
	return NewLabel("pod", SanitizeLabel(f.build.ProjectUniqueName()))
}

func (f *JobFactory) ProjectID() Label {
	return NewLabel(
		RunnerLabelKey("project", "id"),
		strconv.FormatInt(f.build.JobInfo.ProjectID, 10),
	)
}

func (f *JobFactory) ProjectName() Label {
	return NewLabel(
		RunnerLabelKey("project", "name"),
		SanitizeLabel(f.build.JobInfo.ProjectName),
	)
}

func (f *JobFactory) ProjectNamespaceID() Label {
	return NewLabel(
		RunnerLabelKey("project", "namespace-id"),
		strconv.FormatInt(f.build.JobInfo.NamespaceID, 10),
	)
}

func (f *JobFactory) ProjectNamespace() Label {
	return NewLabel(
		RunnerLabelKey("project", "namespace"),
		SanitizeLabel(f.build.Variables.Value("CI_PROJECT_NAMESPACE")),
	)
}

func (f *JobFactory) ProjectRootNamespaceID() Label {
	return NewLabel(
		RunnerLabelKey("project", "root-namespace-id"),
		strconv.FormatInt(f.build.JobInfo.RootNamespaceID, 10),
	)
}

func (f *JobFactory) ProjectRootNamespace() Label {
	return NewLabel(
		RunnerLabelKey("project", "root-namespace"),
		SanitizeLabel(f.build.Variables.Value("CI_PROJECT_ROOT_NAMESPACE")),
	)
}

func (f *JobFactory) ProjectOrganizationID() Label {
	return NewLabel(
		RunnerLabelKey("project", "organization-id"),
		strconv.FormatInt(f.build.JobInfo.OrganizationID, 10),
	)
}

func (f *JobFactory) ProjectGitLabInstanceUUID() Label {
	return NewLabel(
		RunnerLabelKey("project", "gitlab-instance-uuid"),
		SanitizeLabel(f.build.JobInfo.InstanceUUID),
	)
}

// Pod provides label with the pod name
//
// Used for setting up services for the build pod.
func (f *JobFactory) Pod() Label {
	return NewLabel(
		RunnerLabelKey("job", "pod"),
		SanitizeLabel(f.build.ProjectUniqueName()),
	)
}

func (f *JobFactory) JobID() Label {
	return NewLabel(
		RunnerLabelKey("job", "id"),
		strconv.FormatInt(f.build.ID, 10),
	)
}

func (f *JobFactory) JobName() Label {
	return NewLabel(
		RunnerLabelKey("job", "name"),
		f.build.JobInfo.Name,
	)
}

func (f *JobFactory) JobURL() Label {
	return NewLabel(
		RunnerLabelKey("job", "url"),
		f.build.JobURL(),
	)
}

func (f *JobFactory) JobSHA() Label {
	return NewLabel(
		RunnerLabelKey("job", "sha"),
		f.build.GitInfo.Sha,
	)
}

func (f *JobFactory) JobBeforeSHA() Label {
	return NewLabel(
		RunnerLabelKey("job", "before_sha"),
		f.build.GitInfo.BeforeSha,
	)
}

func (f *JobFactory) JobRef() Label {
	return NewLabel(
		RunnerLabelKey("job", "ref"),
		f.build.GitInfo.Ref,
	)
}

func (f *JobFactory) JobTimeout() Label {
	return NewLabel(
		RunnerLabelKey("job", "timeout"),
		f.build.GetBuildTimeout().String(),
	)
}
