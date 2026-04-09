package runner

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

func TestErrorCtx_Errorf(t *testing.T) {
	t.Run("creates error with message", func(t *testing.T) {
		ctx := log.NewContext(t.Context(), os.Stdout, "info")

		errCtx := NewErrorCtx("description", []byte("additional details"))
		err := errCtx.Errorf(ctx, "failed: %w", errors.New("simulated.err"))
		require.Equal(t, "failed: simulated.err", err.Error())
	})

	t.Run("creates error with message and additional context", func(t *testing.T) {
		ctx := log.NewContext(t.Context(), os.Stdout, "debug")

		errCtx := NewErrorCtx("description", []byte("additional details"))
		err := errCtx.Errorf(ctx, "failed: %w", errors.New("simulated.err"))
		require.Equal(t, "failed: simulated.err, description: additional details", err.Error())
	})
}
