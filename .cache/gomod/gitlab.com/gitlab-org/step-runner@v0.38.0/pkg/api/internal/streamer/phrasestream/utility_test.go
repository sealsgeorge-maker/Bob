package phrasestream

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMask(t *testing.T) {
	buf := new(bytes.Buffer)
	require.NoError(t, Mask(buf, "foo", []byte("bar")))
	assert.Equal(t, "[MASKED]", buf.String())
}

func TestStopCRLF(t *testing.T) {
	tests := map[byte]bool{
		'\n': true,
		'\r': true,
		' ':  false,
		'a':  false,
		0:    false,
	}
	for b, want := range tests {
		assert.Equalf(t, want, StopCRLF(b), "StopCRLF(%q)", b)
	}
}
