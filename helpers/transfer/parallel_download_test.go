//go:build !integration

package transfer

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParallelRangeDownload_WriteAt(t *testing.T) {
	t.Parallel()

	const total = int64(100)
	payload := bytes.Repeat([]byte("x"), int(total))

	fetchChunk := func(offset, length int64) (io.ReadCloser, error) {
		end := offset + length
		if end > total {
			end = total
		}
		return io.NopCloser(bytes.NewReader(payload[offset:end])), nil
	}

	f, err := os.CreateTemp(t.TempDir(), "parallel-range")
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })

	err = ParallelRangeDownload(total, 7, 4, f, fetchChunk)
	require.NoError(t, err)

	got, err := os.ReadFile(f.Name())
	require.NoError(t, err)
	assert.Equal(t, payload, got)
}
