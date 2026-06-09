package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/api"
	"gitlab.com/gitlab-org/step-runner/pkg/di"
	"gitlab.com/gitlab-org/step-runner/pkg/report"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
	"gitlab.com/gitlab-org/step-runner/schema/v1"
)

type Options struct {
	Step              string
	OCIRegistry       string
	OCIRepository     string
	OCITag            string
	OCIDir            string
	OCIFilename       string
	GitURL            string
	GitRev            string
	GitDir            string
	Inputs            map[string]string
	Env               map[string]string
	Job               map[string]string
	TextProtoStepFile string
	WriteStepResults  bool
	StepResultsFile   string
	StepResultsFormat string
}

func NewCmd() *cobra.Command {
	options := &Options{}

	cmd := &cobra.Command{
		Use:   "run [local or remote function, function starting with 'func: [location]', or omit if using git flags]",
		Short: "Run a step locally",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				options.Step = args[0]
			}

			return run(options)
		},
	}

	cmd.Flags().StringVar(&options.OCIRegistry, "oci-registry", "", "oci registry of function, <host>[:<port>]")
	cmd.Flags().StringVar(&options.OCIRepository, "oci-repository", "", "oci repository of function")
	cmd.Flags().StringVar(&options.OCITag, "oci-tag", "", "oci tag of function")
	cmd.Flags().StringVar(&options.OCIDir, "oci-dir", "", "oci dir of function")
	cmd.Flags().StringVar(&options.OCIFilename, "oci-filename", "", "oci filename of function yaml")
	cmd.Flags().StringVar(&options.GitURL, "git-url", "", "git url of function")
	cmd.Flags().StringVar(&options.GitRev, "git-rev", "", "git revision of function")
	cmd.Flags().StringVar(&options.GitDir, "git-dir", "", "git directory of function")
	cmd.Flags().StringToStringVar(&options.Inputs, "inputs", make(map[string]string), "provide inputs to step")
	cmd.Flags().StringToStringVar(&options.Env, "env", make(map[string]string), "provide environment to step")
	cmd.Flags().StringToStringVar(&options.Job, "job", make(map[string]string), "provide job variables to step")
	cmd.Flags().StringVar(&options.TextProtoStepFile, "text-proto-step-file", "", "file containing a text protobuf definition of a step")

	cmd.Flags().BoolVar(&options.WriteStepResults, "write-steps-results", false, "write step-results.json file, note this file may contain secrets")
	cmd.Flags().StringVar(&options.StepResultsFile, "step-results-file", "", "file to write step-results")
	cmd.Flags().StringVar(&options.StepResultsFormat, "step-results-format", "json", "format in which to write step-results (`json` or `prototext`)")
	return cmd
}

func run(options *Options) error {
	var funcDesc *runner.FunctionDescriptor

	if options.TextProtoStepFile != "" {
		data, err := os.ReadFile(options.TextProtoStepFile)
		if err != nil {
			return err
		}

		defn := &proto.Definition{}
		err = prototext.Unmarshal(data, defn)
		if err != nil {
			return err
		}

		spec := &proto.Spec{Spec: &proto.Spec_Content{}}
		dir := filepath.Dir(options.TextProtoStepFile)
		funcDesc = runner.NewFunctionDescriptor(spec, defn, dir)
	} else {

		yml, err := yamlStep(options)
		if err != nil {
			return err
		}

		def, err := wrapStepsInSingleStep(yml)
		if err != nil {
			return err
		}

		protoDef, err := def.Compile()
		if err != nil {
			return err
		}

		spec := &proto.Spec{Spec: &proto.Spec_Content{}}
		funcDesc = runner.NewFunctionDescriptor(spec, protoDef, "")
	}

	diContainer := di.NewContainer()

	globalCtx, err := createGlobalCtx(options)
	if err != nil {
		return err
	}

	stepParser, err := diContainer.StepParser()
	if err != nil {
		return err
	}

	params := runner.NewEmptyStepParams()
	step, err := stepParser.Parse(globalCtx, funcDesc, params, runner.StepDefinedInGitLabJob)
	if err != nil {
		return err
	}

	inputs := params.InputsWithDefault(funcDesc.SpecInputs())
	stepsCtx, err := runner.NewStepsContext(globalCtx, funcDesc.Dir(), inputs, globalCtx.Env())
	if err != nil {
		return err
	}

	defer stepsCtx.Cleanup()

	ctx := log.NewContext(context.Background(), os.Stdout, stepsCtx.GetEnv(runner.LogLevelEnvName))
	result, err := step.Run(ctx, stepsCtx)

	if options.WriteStepResults || options.StepResultsFile != "" {
		reptErr := report.NewStepResultReport(
			options.StepResultsFile,
			report.Format(options.StepResultsFormat),
		).Write(result)
		if reptErr != nil {
			fmt.Println(reptErr)
		}
	}

	return err
}

func createGlobalCtx(options *Options) (*runner.GlobalContext, error) {
	env, err := runner.NewEnvironmentFromOS(excludeJobVars)
	if err != nil {
		return nil, err
	}

	jobVars := make(map[string]*structpb.Value)
	for k, v := range options.Job {
		jobVars[k] = structpb.NewStringValue(v)
	}

	env, err = runner.GlobalEnvironment(env, jobVars)
	if err != nil {
		return nil, err
	}

	workDir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to create work dir: %w", err)
	}

	globalCtx := runner.NewGlobalContext(workDir, jobVars, env, os.Stdout, os.Stderr, runner.NewJobCtrl(api.DefaultGracefulExitTimeout))
	return globalCtx, nil
}

func excludeJobVars(envName string) bool {
	return strings.HasPrefix(envName, "CI_") ||
		strings.HasPrefix(envName, "GITLAB_") ||
		strings.HasPrefix(envName, "FF_") ||
		strings.HasPrefix(envName, "DOCKER_ENV_")
}

func wrapStepsInSingleStep(ymlSteps []byte) (*schema.Step, error) {
	def := &schema.Step{}
	err := yaml.Unmarshal(ymlSteps, &def.Run)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal func: %w", err)
	}

	return def, nil
}

func yamlStep(options *Options) ([]byte, error) {
	yml := bytes.NewBufferString("")

	if strings.HasPrefix(options.Step, "func:") {
		_, _ = fmt.Fprintf(yml, "- %s\n", options.Step)
	} else if options.Step != "" {
		_, _ = fmt.Fprintf(yml, "- func: %s\n", options.Step)
	} else if options.GitURL != "" {
		yml.WriteString("- func:\n")
		yml.WriteString("    git:\n")
		_, _ = fmt.Fprintf(yml, "      url: %s\n", options.GitURL)

		if options.GitRev != "" {
			_, _ = fmt.Fprintf(yml, "      rev: %s\n", options.GitRev)
		}

		if options.GitDir != "" {
			_, _ = fmt.Fprintf(yml, "      dir: %s\n", options.GitDir)
		}
	} else if options.OCIRegistry != "" {
		yml.WriteString("- func:\n")
		yml.WriteString("    oci:\n")
		_, _ = fmt.Fprintf(yml, "      registry: %s\n", options.OCIRegistry)
		_, _ = fmt.Fprintf(yml, "      repository: %s\n", options.OCIRepository)
		_, _ = fmt.Fprintf(yml, "      tag: %s\n", options.OCITag)

		if options.OCIDir != "" {
			_, _ = fmt.Fprintf(yml, "      dir: %s\n", options.OCIDir)
		}

		if options.OCIFilename != "" {
			_, _ = fmt.Fprintf(yml, "      file: %s\n", options.OCIFilename)
		}
	} else {
		return nil, fmt.Errorf("no step specified")
	}

	yml.WriteString("  name: step\n")
	yml.WriteString(yamlObject("inputs", options.Inputs))
	yml.WriteString(yamlObject("env", options.Env))
	return yml.Bytes(), nil
}

func yamlObject(name string, values map[string]string) string {
	if len(values) == 0 {
		return ""
	}

	yml := bytes.NewBufferString(fmt.Sprintf("  %s:\n", name))

	for name, value := range values {
		_, _ = fmt.Fprintf(yml, "    %s: %s\n", name, value)
	}

	return yml.String()
}
