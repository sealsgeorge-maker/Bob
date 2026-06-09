package runner_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestNewBuiltinContext_GetInput(t *testing.T) {
	t.Run("returns input value when kind matches", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithInput("greeting", structpb.NewStringValue("hello")).
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		val, err := bc.GetInput("greeting", runner.KindString)
		require.NoError(t, err)
		assert.Equal(t, "hello", val.GetStringValue())
	})

	t.Run("returns error when input not found", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		_, err := bc.GetInput("missing", runner.KindString)
		require.ErrorContains(t, err, "input missing: not found")
	})

	t.Run("returns error when kind does not match", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithInput("count", structpb.NewNumberValue(42)).
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		_, err := bc.GetInput("count", runner.KindString)
		require.ErrorContains(t, err, "expected kind string, got number")
	})
}

func TestNewBuiltinContext_GetInputWithDefault(t *testing.T) {
	t.Run("uses default when input not present", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		inputSpec := map[string]*proto.Spec_Content_Input{
			"color": {
				Type:    proto.ValueType_string,
				Default: structpb.NewStringValue("blue"),
			},
		}

		val, err := bc.GetInputWithDefault("color", runner.KindString, inputSpec)
		require.NoError(t, err)
		assert.Equal(t, "blue", val.GetStringValue())
	})

	t.Run("explicit input overrides default", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithInput("color", structpb.NewStringValue("red")).
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		inputSpec := map[string]*proto.Spec_Content_Input{
			"color": {
				Type:    proto.ValueType_string,
				Default: structpb.NewStringValue("blue"),
			},
		}

		val, err := bc.GetInputWithDefault("color", runner.KindString, inputSpec)
		require.NoError(t, err)
		assert.Equal(t, "red", val.GetStringValue())
	})

	t.Run("returns error when no input and no default", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		inputSpec := map[string]*proto.Spec_Content_Input{
			"color": {Type: proto.ValueType_string},
		}

		_, err := bc.GetInputWithDefault("color", runner.KindString, inputSpec)
		require.ErrorContains(t, err, "input color: not found")
	})

	t.Run("nil inputSpec treated as empty map", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithInput("name", structpb.NewStringValue("alice")).
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		val, err := bc.GetInputWithDefault("name", runner.KindString, nil)
		require.NoError(t, err)
		assert.Equal(t, "alice", val.GetStringValue())
	})
}

func TestNewBuiltinContext_InputsAreCopied(t *testing.T) {
	t.Run("mutating original StepsContext inputs does not affect builtinContext", func(t *testing.T) {
		inputs := map[string]*structpb.Value{
			"key": structpb.NewStringValue("original"),
		}
		stepsCtx := bldr.StepsContext(t).WithInputs(inputs).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		// Mutate the original map after constructing the builtin context.
		inputs["key"] = structpb.NewStringValue("mutated")
		inputs["extra"] = structpb.NewStringValue("added")

		val, err := bc.GetInput("key", runner.KindString)
		require.NoError(t, err)
		assert.Equal(t, "original", val.GetStringValue())

		_, err = bc.GetInput("extra", runner.KindString)
		require.ErrorContains(t, err, "input extra: not found")
	})
}

func TestNewBuiltinContext_GetEnv(t *testing.T) {
	t.Run("returns env value by name", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithEnv("HOME", "/home/user").
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		assert.Equal(t, "/home/user", bc.GetEnv("HOME"))
	})

	t.Run("returns empty string for missing env", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		assert.Equal(t, "", bc.GetEnv("MISSING"))
	})
}

func TestNewBuiltinContext_GetEnvs(t *testing.T) {
	t.Run("returns all env values", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithEnv("A", "1").
			WithEnv("B", "2").
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		envs := bc.GetEnvs()
		assert.Equal(t, map[string]string{"A": "1", "B": "2"}, envs)
	})

	t.Run("returns a copy so caller mutations do not affect subsequent calls", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithEnv("KEY", "value").
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		first := bc.GetEnvs()
		first["KEY"] = "tampered"
		first["NEW"] = "injected"

		second := bc.GetEnvs()
		assert.Equal(t, "value", second["KEY"])
		assert.Empty(t, second["NEW"])
	})
}

func TestNewBuiltinContext_GetEnvList(t *testing.T) {
	t.Run("returns env as key=value strings", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithEnv("LANG", "en").
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		list := bc.GetEnvList()
		assert.Contains(t, list, "LANG=en")
	})

	t.Run("returns empty slice when no env vars", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		list := bc.GetEnvList()
		assert.Empty(t, list)
	})
}

func TestNewBuiltinContext_EnvSnapshotIsolation(t *testing.T) {
	t.Run("env snapshot is not affected by later StepsContext env changes", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).
			WithEnv("SNAPSHOT", "before").
			Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		// Expand and apply new env on the StepsContext after creating the builtin context.
		_, err := stepsCtx.ExpandAndApplyEnv(map[string]string{"SNAPSHOT": "after", "ADDED": "new"})
		require.NoError(t, err)

		// The builtin context should still reflect the original snapshot.
		assert.Equal(t, "before", bc.GetEnv("SNAPSHOT"))
		assert.Equal(t, "", bc.GetEnv("ADDED"))
	})
}

func TestNewBuiltinContext_LookupEnv(t *testing.T) {
	t.Run("delegates to global context", func(t *testing.T) {
		globalCtx := runner.NewGlobalContext(
			"/work",
			bldr.JobVars(t).Build(),
			runner.NewEnvironment(map[string]string{"GLOBAL_KEY": "global_val"}),
			&bytes.Buffer{},
			&bytes.Buffer{},
			runner.NewJobCtrl(0),
		)
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		val, ok := bc.LookupEnv("GLOBAL_KEY")
		assert.True(t, ok)
		assert.Equal(t, "global_val", val)
	})

	t.Run("returns false for missing key", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		_, ok := bc.LookupEnv("NONEXISTENT")
		assert.False(t, ok)
	})

	t.Run("reflects global env changes after builtin context creation", func(t *testing.T) {
		globalCtx := runner.NewGlobalContext(
			"/work",
			bldr.JobVars(t).Build(),
			runner.NewEmptyEnvironment(),
			&bytes.Buffer{},
			&bytes.Buffer{},
			runner.NewJobCtrl(0),
		)
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		// Before mutation, key should not exist.
		_, ok := bc.LookupEnv("EXPORTED")
		require.False(t, ok)

		// Simulate a prior step exporting an env var after the builtin context was created.
		stepsCtx.AddGlobalEnv(runner.NewEnvironment(map[string]string{"EXPORTED": "from_prior_step"}))

		// LookupEnv should see the new value because it delegates to the live global context.
		val, ok := bc.LookupEnv("EXPORTED")
		assert.True(t, ok)
		assert.Equal(t, "from_prior_step", val)
	})
}

func TestNewBuiltinContext_WorkDir(t *testing.T) {
	t.Run("returns global context work dir", func(t *testing.T) {
		globalCtx := runner.NewGlobalContext(
			"/custom/workdir",
			bldr.JobVars(t).Build(),
			runner.NewEmptyEnvironment(),
			&bytes.Buffer{},
			&bytes.Buffer{},
			runner.NewJobCtrl(0),
		)
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		assert.Equal(t, "/custom/workdir", bc.WorkDir())
	})
}

func TestNewBuiltinContext_ProjectDir(t *testing.T) {
	t.Run("returns project dir from job variables", func(t *testing.T) {
		globalCtx := runner.NewGlobalContext(
			"/work",
			bldr.JobVars(t).WithProjectDir("/project/root").Build(),
			runner.NewEmptyEnvironment(),
			&bytes.Buffer{},
			&bytes.Buffer{},
			runner.NewJobCtrl(0),
		)
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		assert.Equal(t, "/project/root", bc.ProjectDir())
	})
}

func TestNewBuiltinContext_Pipe(t *testing.T) {
	t.Run("returns stdout and stderr writers from global context", func(t *testing.T) {
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}

		globalCtx := runner.NewGlobalContext(
			"/work",
			bldr.JobVars(t).Build(),
			runner.NewEmptyEnvironment(),
			stdout,
			stderr,
			runner.NewJobCtrl(0),
		)
		stepsCtx := bldr.StepsContext(t).WithGlobalContext(globalCtx).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		gotStdout, gotStderr := bc.Pipe()

		// Writing through the builtin context's Pipe should reach the original buffers.
		_, err := gotStdout.Write([]byte("out"))
		require.NoError(t, err)
		_, err = gotStderr.Write([]byte("err"))
		require.NoError(t, err)

		assert.Equal(t, "out", stdout.String())
		assert.Equal(t, "err", stderr.String())
	})
}

func TestNewBuiltinContext_GetExportFile(t *testing.T) {
	t.Run("returns a non-empty file path", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		path := bc.GetExportFile()
		assert.NotEmpty(t, path)
		assert.Equal(t, stepsCtx.GetExportFile(), path)
	})
}

func TestNewBuiltinContext_GetOutputFile(t *testing.T) {
	t.Run("returns a non-empty file path", func(t *testing.T) {
		stepsCtx := bldr.StepsContext(t).Build()

		bc := runner.NewBuiltinContext(stepsCtx)

		path := bc.GetOutputFile()
		assert.NotEmpty(t, path)
		assert.Equal(t, stepsCtx.GetOutputFile(), path)
	})
}
