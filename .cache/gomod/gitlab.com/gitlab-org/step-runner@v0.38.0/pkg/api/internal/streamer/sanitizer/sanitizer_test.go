package sanitizer

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeAddMaskDirective(t *testing.T) {
	buf := new(bytes.Buffer)
	s := New(Config{}, buf)

	userpass := base64.StdEncoding.EncodeToString([]byte("user:password"))

	_, _ = s.Get(0).Write([]byte("::add-mask::simple\n"))
	_, _ = s.Get(0).Write([]byte("::add-mask::test\r\n"))
	_, _ = s.Get(0).Write([]byte("::add-mask::password\r\n"))
	// Following writes should see the previously-declared masks applied.
	_, _ = s.Get(0).Write([]byte("thi"))
	_, _ = s.Get(0).Write([]byte("s is a sim"))
	_, _ = s.Get(0).Write([]byte("ple test\n"))
	_, _ = s.Get(0).Write([]byte(userpass))
	require.NoError(t, s.Close())

	contents := buf.String()
	for _, leak := range []string{"simple", "test", "password", userpass} {
		assert.NotContainsf(t, contents, leak, "leaked phrase %q", leak)
	}
}

func TestPreknownPhrases(t *testing.T) {
	buf := new(bytes.Buffer)
	s := New(Config{Phrases: []string{"hunter2"}}, buf)

	_, _ = s.Get(0).Write([]byte("login=admin password=hunter2 done\n"))
	require.NoError(t, s.Close())

	contents := buf.String()
	assert.NotContains(t, contents, "hunter2", "leaked pre-known phrase")
	assert.Contains(t, contents, "[MASKED]", "missing mask placeholder")
}

func TestCrossStreamMasking(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	s := New(Config{}, stdout, stderr)

	// Declare a secret on stdout. It should be masked when emitted on stderr too.
	_, _ = s.Get(0).Write([]byte("::add-mask::topsecret\n"))
	_, _ = s.Get(1).Write([]byte("error: connecting with topsecret failed\n"))
	require.NoError(t, s.Close())

	assert.NotContains(t, stderr.String(), "topsecret", "secret declared on stdout leaked on stderr")
}

func TestTokenPrefixMasking(t *testing.T) {
	tests := map[string]struct {
		input string
		// Each leak that must NOT appear in the output.
		leaks []string
		// Substrings that MUST appear in the output (e.g. surrounding context).
		keep []string
	}{
		"glpat default prefix masked": {
			input: "before glpat-abcDEF123_456 after\n",
			leaks: []string{"glpat-abcDEF123_456"},
			keep:  []string{"before", "after", "[MASKED]"},
		},
		"non-default GitLab prefix masked": {
			input: "x glagent-XYZ y\n",
			leaks: []string{"glagent-XYZ"},
			keep:  []string{"[MASKED]"},
		},
		"prefix at end of stream is masked on close": {
			input: "tail glpat-abc",
			leaks: []string{"glpat-abc"},
			keep:  []string{"tail", "[MASKED]"},
		},
		"non-prefix similar text is not masked": {
			input: "hello world\n",
			keep:  []string{"hello world"},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			s := New(Config{}, buf)
			_, _ = s.Get(0).Write([]byte(tt.input))
			require.NoError(t, s.Close())

			got := buf.String()
			for _, leak := range tt.leaks {
				assert.NotContainsf(t, got, leak, "leaked %q", leak)
			}
			for _, want := range tt.keep {
				assert.Containsf(t, got, want, "missing expected substring %q", want)
			}
		})
	}
}

func TestTokenPrefixOverride(t *testing.T) {
	t.Run("custom prefixes replace defaults", func(t *testing.T) {
		buf := new(bytes.Buffer)
		s := New(Config{TokenPrefixes: []string{"myorg-"}}, buf)
		_, _ = s.Get(0).Write([]byte("default glpat-abc custom myorg-xyz\n"))
		require.NoError(t, s.Close())

		got := buf.String()
		// Custom prefix is masked.
		assert.NotContains(t, got, "myorg-xyz", "custom-prefix token leaked")
		// Default prefix is no longer masked because we overrode the list.
		assert.Contains(t, got, "glpat-abc", "default prefix unexpectedly masked when overridden")
	})

	t.Run("empty prefixes disable token masking", func(t *testing.T) {
		buf := new(bytes.Buffer)
		s := New(Config{TokenPrefixes: []string{}}, buf)
		_, _ = s.Get(0).Write([]byte("token glpat-abc here\n"))
		require.NoError(t, s.Close())

		assert.Contains(t, buf.String(), "glpat-abc", "default prefix masked when token masking should be disabled")
	})
}

func TestURLParamMasking(t *testing.T) {
	tests := map[string]struct {
		input    string
		expected string
	}{
		"private_token first param": {
			input:    "GET /api?private_token=secret123 HTTP/1.1\n",
			expected: "GET /api?private_token=[MASKED] HTTP/1.1\n",
		},
		"x-amz-signature mid-query": {
			input:    "url=https://s3?foo=1&x-amz-signature=abc123def456&bar=2\n",
			expected: "url=https://s3?foo=1&x-amz-signature=[MASKED]&bar=2\n",
		},
		"AWS canonical CamelCase pre-signed URL": {
			input:    "GET https://bucket.s3.amazonaws.com/key?X-Amz-Signature=abc123def456 HTTP/1.1\n",
			expected: "GET https://bucket.s3.amazonaws.com/key?X-Amz-Signature=[MASKED] HTTP/1.1\n",
		},
		"AWS CamelCase credential and security-token": {
			input:    "url=https://s3?X-Amz-Credential=AKIA/20260505&X-Amz-Security-Token=stsTOKEN&foo=1\n",
			expected: "url=https://s3?X-Amz-Credential=[MASKED]&X-Amz-Security-Token=[MASKED]&foo=1\n",
		},
		"unknown param keys pass through": {
			input:    "GET /api?safe=1&other=value\n",
			expected: "GET /api?safe=1&other=value\n",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			s := New(Config{}, buf)
			_, _ = s.Get(0).Write([]byte(tt.input))
			require.NoError(t, s.Close())
			assert.Equal(t, tt.expected, buf.String())
		})
	}
}

func TestConcurrentWriters(t *testing.T) {
	const (
		streams          = 4
		secretsPerWriter = 20
	)

	bufs := make([]*bytes.Buffer, streams)
	writers := make([]io.Writer, len(bufs))
	for i := range bufs {
		bufs[i] = new(bytes.Buffer)
		writers[i] = bufs[i]
	}

	s := New(Config{}, writers...)

	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w := s.Get(idx)
			for j := 0; j < secretsPerWriter; j++ {
				secret := fmt.Sprintf("secret-%d-%d", idx, j)
				_, _ = fmt.Fprintf(w, "::add-mask::%s\n", secret)
			}
		}(i)
	}
	wg.Wait()

	require.NoError(t, s.Close())

	// Every secret declared via ::add-mask:: should be masked everywhere
	// it could appear. The directive itself re-emits "::add-mask::SECRET",
	// which the masker scrubs once the secret is registered, so a passing
	// run leaves no plaintext "secret-i-j" in any wrapped buffer.
	for i, buf := range bufs {
		contents := buf.String()
		for ii := 0; ii < streams; ii++ {
			for jj := 0; jj < secretsPerWriter; jj++ {
				secret := fmt.Sprintf("secret-%d-%d", ii, jj)
				assert.NotContainsf(t, contents, secret, "buffer %d leaked secret %q", i, secret)
			}
		}
	}
}
