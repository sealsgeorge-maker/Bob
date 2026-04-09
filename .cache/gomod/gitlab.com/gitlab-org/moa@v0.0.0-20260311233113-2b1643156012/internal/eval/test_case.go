package eval

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa/internal/parser"
	"gitlab.com/gitlab-org/moa/value"
)

type testCase struct {
	Name   string
	Input  string
	Result value.Value
	Error  string
}

type testOption struct {
	modInput           func(string) string
	templateStringMode bool
}

func templateMode() func(option *testOption) {
	return func(option *testOption) {
		option.templateStringMode = true
	}
}

func (tc testCase) test(env value.Value, testOptions ...func(*testOption)) func(t *testing.T) {
	return func(t *testing.T) {
		testOpt := &testOption{
			modInput:           func(s string) string { return s },
			templateStringMode: false,
		}

		for _, opt := range testOptions {
			opt(testOpt)
		}

		var parserOpts []parser.Option
		if testOpt.templateStringMode {
			parserOpts = append(parserOpts, parser.WithInteroperabilityMode())
		}

		input := testOpt.modInput(tc.Input)

		expr, err := parser.New(input, parserOpts...).Parse()
		require.NoError(t, err, "parsing should succeed")

		result, err := Eval(expr, env)
		if tc.Error != "" {
			require.ErrorContains(t, err, tc.Error)
			require.Equal(t, tc.Result, result)
		} else {
			require.NoError(t, err)
			require.NoError(t, err)

			isEqual, err := tc.Result.Equal(result).Bool()
			require.NoError(t, err)
			require.True(t, isEqual, fmt.Sprintf("Not equal: \nexpected: %s\nactual  : %s", tc.Result, result))
		}
	}
}
