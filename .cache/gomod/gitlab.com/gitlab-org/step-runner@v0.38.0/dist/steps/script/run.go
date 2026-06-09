package script

import (
	"context"
	"strconv"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/gracefulexitcmd"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/dist/steps/script/internal"
	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func Spec() *proto.Spec {
	return &proto.Spec{
		Spec: &proto.Spec_Content{
			Inputs: map[string]*proto.Spec_Content_Input{
				// The script to execute
				"script": {
					Type:      proto.ValueType_string,
					Default:   nil,
					Sensitive: false,
				},
				// The export file of the parent step. Used to workaround expression evaluation limitations
				"parent_export_file": {
					Type:      proto.ValueType_string,
					Default:   structpb.NewStringValue("${{ export_file }}"),
					Sensitive: false,
				},
			},
		},
	}
}

func Run(ctx context.Context, builtinCtx runner.BuiltinContext) error {
	scriptInput, err := builtinCtx.GetInput("script", runner.KindString)
	if err != nil {
		return err
	}

	parentExportFileInput, err := builtinCtx.GetInput("parent_export_file", runner.KindString)
	if err != nil {
		return err
	}

	/*
	 The following example demonstrates an issue with ${{ export_file }}.
	 During compile, script steps are converted to a dist script step with input: script: [user script containing ${{export_file}}]
	 Before the dist script step runs, inputs with expressions are evaluated using the run step view context, so ${{export_file}}
	 becomes the run step export file.

	 The following workaround replaces the run step export file with the script step export file. As a result, exported variables
	 can be accessed by subsequent steps in the run step.

	 Presumably a better solution will be found when the expression language is more powerful.

	 spec:
	 ---
	 run:
	  - name: set_env
	    script: echo "{\"name\":\"MESSAGE\",\"value\":\"Hi\"}" > ${{ export_file }}
	  - name: use_env
	    script: echo ${{ env.MESSAGE }} # fails, MESSAGE not found in env
	*/
	script := strings.ReplaceAll(scriptInput.GetStringValue(), parentExportFileInput.GetStringValue(), builtinCtx.GetExportFile())

	shell, err := internal.FindShell()
	if err != nil {
		return err
	}

	log.Debug(ctx, "running script", "command", strings.Join([]string{shell, "-c", strconv.Quote(script)}, " "))

	cancelCtx, cancel := builtinCtx.ListenCancel(ctx)
	defer cancel()

	cmd := gracefulexitcmd.New(cancelCtx, builtinCtx.GracefulExitDelay(), shell, "-c", script)
	cmd.Env = builtinCtx.GetEnvList()
	cmd.Dir = builtinCtx.WorkDir()
	cmd.Stdout, cmd.Stderr = builtinCtx.Pipe()

	return cmd.Run()
}
