package sts

import (
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSigner_Sign(t *testing.T) {
	data := []byte(`{"test":"test"}`)
	ks := NewRunnerTokenKeySource("glrt-some-token-here", 123456)

	s := NewSigner(ks)
	output, err := s.Sign(context.Background(), data)
	assert.NoError(t, err)

	parts := strings.Split(string(output), ".")
	require.Len(t, parts, 3)

	header, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, strings.NewReader(parts[0])))
	assert.NoError(t, err)
	assert.Equal(t, []byte(`{"alg":"HS512"}`), header)

	payload, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, strings.NewReader(parts[1])))
	assert.NoError(t, err)
	assert.Equal(t, data, payload)

	assert.Equal(t, "96y6UvID9-rGx0QuwTmAKBpGDC626W4BoTj7xM8fN1Y4Yr2g6Ua039QghBFkfXRfj4KpD6oJE5-bkaRb0ghPlA", parts[2])
}
