package phrasestream

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type maskingTest struct {
	input    string
	phrases  []string
	expected string
}

var maskingTests = []maskingTest{
	{
		input:    "0xx1",
		phrases:  []string{"xx200000000000000000000000000000", "xx000", "x"},
		expected: "0[MASKED][MASKED]1",
	},
	{
		input:    "xx0xxxxx0",
		phrases:  []string{"x0xxxxx", "xx10000", "xx20000"},
		expected: "x[MASKED]0",
	},
	{
		input:    "x|xxx",
		phrases:  []string{"xxx"},
		expected: "[MASKED]x",
	},
	{
		input:    "bx|bxxx",
		phrases:  []string{"bxxx"},
		expected: "bx[MASKED]",
	},
	{
		input:    "bx|bxxx",
		phrases:  []string{"bxxx", "bx"},
		expected: "[MASKED][MASKED]",
	},
	{
		input:    "bxxxxxxxxxxxxxxxxxxxxx",
		phrases:  []string{"bxxxxxxxxxxxxxxxxxxxxxx", "xx"},
		expected: "b[MASKED][MASKED][MASKED][MASKED][MASKED][MASKED][MASKED][MASKED][MASKED][MASKED]x",
	},
	{
		input: "0000|0",
		phrases: []string{
			"000010000000000000000000000000000000000000000000",
			"00",
		},
		expected: "[MASKED][MASKED]0",
	},
	{
		input: "secrets|0",
		phrases: []string{
			"secretstuff",
			"secret",
		},
		expected: "[MASKED]s0",
	},
	{
		input:    "\xf6\xf6\xf6\xf6",
		phrases:  []string{"\xf6\xf6\xf600000", "\xf6\xf6"},
		expected: "[MASKED][MASKED]",
	},
	{
		input:    "0",
		phrases:  []string{"000"},
		expected: "0",
	},
	{
		input:    "00hhh",
		phrases:  []string{"hhh00", "hh"},
		expected: "00[MASKED]h",
	},
	{
		input:    "0000",
		phrases:  []string{"00000000", "00"},
		expected: "[MASKED][MASKED]",
	},
	{
		input:    "k00",
		phrases:  []string{"00", "k0"},
		expected: "[MASKED]0",
	},
	{
		input:    "ss|k",
		phrases:  []string{"s}", "k\x01"},
		expected: "ssk",
	},
	{
		input:    "t simples",
		phrases:  []string{"simple", "sample", "stumple", "test"},
		expected: "t [MASKED]s",
	},
	{
		input:    "empty secrets have no affect",
		phrases:  []string{""},
		expected: "empty secrets have no affect",
	},
	{
		input:    "p|l|e|a|s|e",
		phrases:  []string{"play", "plonk", "plink", "pleas"},
		expected: "[MASKED]e",
	},
	{
		input:    "no escaping at all",
		expected: "no escaping at all",
	},
	{
		input:    "fooo|baz",
		phrases:  []string{"fooobar", "ooo", "bazzz"},
		expected: "f[MASKED]baz",
	},
	{
		input:    "fooo|baz|ba|z",
		phrases:  []string{"fooobar", "fooocar", "fo", "bar", "zbaz"},
		expected: "[MASKED]ooba[MASKED]",
	},
	{
		input:    "fooo|bazz",
		phrases:  []string{"fooobar", "fooocar", "fo"},
		expected: "[MASKED]oobazz",
	},
	{
		input:    "fooo|baz|",
		phrases:  []string{"fooobar", "fooocar", "fo"},
		expected: "[MASKED]oobaz",
	},
	{
		input:    "fooo|baz",
		phrases:  []string{"fooobar", "ooo"},
		expected: "f[MASKED]baz",
	},
	{
		input:    "secrets",
		phrases:  []string{"secrets"},
		expected: "[MASKED]",
	},
	{
		input:    "hello secret|s",
		phrases:  []string{"secrets"},
		expected: "hello [MASKED]",
	},
	{
		input:    "s|ecrets",
		phrases:  []string{"secrets"},
		expected: "[MASKED]",
	},
	{
		input:    "secretssecrets",
		phrases:  []string{"secrets"},
		expected: "[MASKED][MASKED]",
	},
	{
		input:    "ssecrets",
		phrases:  []string{"secrets"},
		expected: "s[MASKED]",
	},
	{
		input:    "s|secrets",
		phrases:  []string{"secrets"},
		expected: "s[MASKED]",
	},
	{
		input:    "at the start of the buffer",
		phrases:  []string{"at"},
		expected: "[MASKED] the start of the buffer",
	},
	{
		input:    "in the middle of the buffer",
		phrases:  []string{"middle"},
		expected: "in the [MASKED] of the buffer",
	},
	{
		input:    "at the end of the buffer",
		phrases:  []string{"buffer"},
		expected: "at the end of the [MASKED]",
	},
	{
		input:    "all values are masked",
		phrases:  []string{"all", "values", "are", "masked"},
		expected: "[MASKED] [MASKED] [MASKED] [MASKED]",
	},
	{
		input:    "prefixed and suffixed: xfoox ybary ffoo barr ffooo bbarr",
		phrases:  []string{"foo", "bar"},
		expected: "prefixed and suffixed: x[MASKED]x y[MASKED]y f[MASKED] [MASKED]r f[MASKED]o b[MASKED]r",
	},
	{
		input:    "prefix|ed, su|ffi|xed |and split|:| xfo|ox y|bary ffo|o ba|rr ffooo b|barr",
		phrases:  []string{"foo", "bar"},
		expected: "prefixed, suffixed and split: x[MASKED]x y[MASKED]y f[MASKED] [MASKED]r f[MASKED]o b[MASKED]r",
	},
	{
		input:    "sp|lit al|l val|ues ar|e |mask|ed",
		phrases:  []string{"split", "all", "values", "are", "masked"},
		expected: "[MASKED] [MASKED] [MASKED] [MASKED] [MASKED]",
	},
	{
		input:    "prefix_mask mask prefix_|mask prefix_ma|sk mas|k",
		phrases:  []string{"mask", "prefix_mask"},
		expected: "[MASKED] [MASKED] [MASKED] [MASKED] [MASKED]",
	},
	{
		input:    "overlap: this is the en| foobar",
		phrases:  []string{"this is the end", "en foobar", "en"},
		expected: "overlap: this is the [MASKED]",
	},
	{
		input:    "overlapping: ffoo barr",
		phrases:  []string{"foo", "bar", "foo bar"},
		expected: "overlapping: f[MASKED]r",
	},
	{
		input:    "overlapping: ffoo bars",
		phrases:  []string{"foo", "bar", "foo bar"},
		expected: "overlapping: f[MASKED]s",
	},
	{
		input:    "overlapping: afoo barr",
		phrases:  []string{"foo", "bar", "foo bar"},
		expected: "overlapping: a[MASKED]r",
	},

	{
		input:    "overlapping patterns: foofoobar",
		phrases:  []string{"foo", "foobar"},
		expected: "overlapping patterns: [MASKED][MASKED]",
	},
	{
		input:    "partial match interrupt: fo|ofo|o",
		phrases:  []string{"foo", "foofoo"},
		expected: "partial match interrupt: [MASKED]",
	},
	{
		input:    "f|o|o|b|a|r",
		phrases:  []string{"foobar", "foo"},
		expected: "[MASKED]",
	},
	{
		input:    "multiple matches: foo foobar foobarbaz",
		phrases:  []string{"foo", "foobar", "foobarbaz"},
		expected: "multiple matches: [MASKED] [MASKED] [MASKED]",
	},
	{
		input:    "interrupted near-match: fooba|x|foobar",
		phrases:  []string{"foobar"},
		expected: "interrupted near-match: foobax[MASKED]",
	},
	{
		input:    "fo|ob|ar|fo|ox",
		phrases:  []string{"foobar", "foox"},
		expected: "[MASKED][MASKED]",
	},

	// Replay buffer aliasing: advance/callbackAndReplay replay bytes
	// that share a backing array with ps.buf. These cases ensure the
	// replayed bytes start new matches that grow ps.buf into the same
	// memory, verifying reads happen before writes.
	{
		input:    "xyzabc!",
		phrases:  []string{"xyzabcdef", "abc"},
		expected: "xyz[MASKED]!",
	},
	{
		input:    "abcxy!",
		phrases:  []string{"abcdef", "abc", "xylophone"},
		expected: "[MASKED]xy!",
	},
	{
		input:    "abcdefg_h",
		phrases:  []string{"abcdefg_hijklmnop", "bcdefg"},
		expected: "a[MASKED]_h",
	},
}

func TestMasking(t *testing.T) {
	for _, tc := range maskingTests {
		t.Run(tc.input, func(t *testing.T) {
			buf := new(bytes.Buffer)

			m := New(buf)
			for _, value := range tc.phrases {
				m.Add(value, Mask, nil)
			}

			parts := bytes.Split([]byte(tc.input), []byte{'|'})
			for _, part := range parts {
				n, err := m.Write(part)
				require.NoError(t, err)
				assert.Equalf(t, len(part), n, "short write")
			}

			require.NoError(t, m.Close())
			assert.Equal(t, tc.expected, buf.String())
		})
	}
}

func TestPhraseCommand(t *testing.T) {
	tests := []struct {
		input    string
		phrase   string
		stop     func(byte) bool
		expected string
		matches  []string
	}{
		{
			input:    "::add-mask::secret\n",
			phrase:   "::add-mask::",
			stop:     StopCRLF,
			expected: "[MASKED]\n",
			matches:  []string{"secret"},
		},
		{
			input:    ":|:add|-mask|:|:H|ELL|O\n::add-mask::hello",
			phrase:   "::add-mask::",
			stop:     StopCRLF,
			expected: "[MASKED]\n[MASKED]",
			matches:  []string{"HELLO", "hello"},
		},
		{
			// Stop on the first non-alphanumeric byte: collect alphanumeric
			// chars after the phrase, leaving the rest untouched.
			input:  "KEY=abc123!rest",
			phrase: "KEY=",
			stop: func(b byte) bool {
				return (b < '0' || b > '9') && (b < 'A' || b > 'Z') && (b < 'a' || b > 'z')
			},
			expected: "[MASKED]!rest",
			matches:  []string{"abc123"},
		},
		{
			// Stop never fires before EOF: Close should flush the
			// pending callback with whatever was collected.
			input:    "KEY=value",
			phrase:   "KEY=",
			stop:     StopCRLF,
			expected: "[MASKED]",
			matches:  []string{"value"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			buf := new(bytes.Buffer)

			m := New(buf)

			var matches []string
			m.Add(tc.phrase, func(w io.Writer, _ string, buf []byte) error {
				matches = append(matches, string(buf))
				_, _ = w.Write([]byte("[MASKED]"))
				return nil
			}, tc.stop)

			parts := bytes.Split([]byte(tc.input), []byte{'|'})
			for _, part := range parts {
				n, err := m.Write(part)
				require.NoError(t, err)
				assert.Equalf(t, len(part), n, "short write")
			}

			require.NoError(t, m.Close())
			assert.Equal(t, tc.matches, matches, "matches")
			assert.Equal(t, tc.expected, buf.String(), "output")
		})
	}
}

func TestDynamicAdding(t *testing.T) {
	buf := new(bytes.Buffer)
	m := New(buf)

	for _, add := range []string{"xx200000000000000000000000000000", "xx000"} {
		m.Add(add, Mask, nil)
	}

	_, err := m.Write([]byte("0xx"))
	require.NoError(t, err)

	m.Add("x", Mask, nil)

	_, err = m.Write([]byte("1"))
	require.NoError(t, err)

	require.NoError(t, m.Close())
	assert.Equal(t, "0x[MASKED]1", buf.String())
}

func TestDynamicAddingSplit(t *testing.T) {
	buf := new(bytes.Buffer)
	m := New(buf)

	m.Add("abcde", Mask, nil)

	_, err := m.Write([]byte("abc"))
	require.NoError(t, err)

	// Adding "ab" splits the "abcde" node into parent "ab" + child "cde".
	// The matching position must be adjusted to reflect the new structure,
	// otherwise the remaining bytes "de" won't complete the match.
	m.Add("ab", Mask, nil)

	_, err = m.Write([]byte("de!"))
	require.NoError(t, err)

	require.NoError(t, m.Close())
	assert.Equal(t, "[MASKED]!", buf.String())
}

func TestReset(t *testing.T) {
	buf1 := new(bytes.Buffer)
	m := New(buf1)
	m.Add("secret", Mask, nil)

	_, err := m.Write([]byte("my secret"))
	require.NoError(t, err)
	require.NoError(t, m.Close())
	assert.Equal(t, "my [MASKED]", buf1.String(), "before reset")

	// Reset with a new writer. Old phrases should be gone.
	buf2 := new(bytes.Buffer)
	m.Reset(buf2)

	_, err = m.Write([]byte("my secret"))
	require.NoError(t, err)
	require.NoError(t, m.Close())
	assert.Equal(t, "my secret", buf2.String(), "after reset")
}

type errWriter struct {
	err error
}

func (w *errWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return 0, w.err
}

func TestWriteErrorOnPlaintext(t *testing.T) {
	writeErr := errors.New("disk full")
	m := New(&errWriter{err: writeErr})
	m.Add("secret", Mask, nil)

	// Plain text that doesn't match any phrase should hit the writer directly.
	_, err := m.Write([]byte("hello"))
	assert.ErrorIs(t, err, writeErr)
}

func TestWriteErrorOnCallback(t *testing.T) {
	writeErr := errors.New("disk full")
	m := New(&errWriter{err: writeErr})
	m.Add("secret", Mask, nil)

	// The phrase matches, but the Mask callback writes to the errWriter.
	_, err := m.Write([]byte("secret!"))
	assert.ErrorIs(t, err, writeErr)
}

func TestWriteErrorOnFlush(t *testing.T) {
	writeErr := errors.New("disk full")
	m := New(&errWriter{err: writeErr})
	m.Add("secret", Mask, nil)

	// Write the phrase without a trailing byte to force buffering.
	_, err := m.Write([]byte("secret"))
	require.NoError(t, err)

	// Close flushes the buffer. The callback writes to the errWriter.
	assert.ErrorIs(t, m.Close(), writeErr)
}

func TestWriteErrorOnReplay(t *testing.T) {
	writeErr := errors.New("disk full")
	m := New(&errWriter{err: writeErr})
	m.Add("secrets", Mask, nil)

	// "secret" starts matching "secrets" but 'x' breaks the match.
	// The buffered "secret" is replayed through advance(), which
	// writes to the errWriter.
	_, err := m.Write([]byte("secretx"))
	assert.ErrorIs(t, err, writeErr)
}

func TestCallbackError(t *testing.T) {
	cbErr := errors.New("callback failed")
	m := New(io.Discard)
	m.Add("secret", func(w io.Writer, phrase string, buf []byte) error {
		return cbErr
	}, nil)

	_, err := m.Write([]byte("secret!"))
	assert.ErrorIs(t, err, cbErr)
}

func convertMaskingTestsToFuzzInput() [][]byte {
	var results [][]byte

	for _, tc := range maskingTests {
		var result []byte

		result = append(result, byte(len(tc.phrases)))
		for _, phrase := range tc.phrases {
			result = append(result, byte(len(phrase)))
			result = append(result, []byte(phrase)...)
		}

		chunks := strings.Split(tc.input, "|")
		result = append(result, byte(len(chunks)))

		for _, chunk := range chunks {
			result = append(result, byte(len(chunk)))
			result = append(result, []byte(chunk)...)
		}

		results = append(results, result)
	}

	return results
}

func parseFuzzInput(data []byte) (phrases []string, chunks [][]byte) {
	if len(data) == 0 {
		return nil, nil
	}

	n := int(data[0])
	data = data[1:]

	phrases = make([]string, 0, n)
	for i := 0; i < n; i++ {
		if len(data) == 0 {
			break
		}

		n := min(int(data[0]), len(data[1:]))
		phrase := data[1 : 1+n]
		phrases = append(phrases, string(phrase))
		data = data[n+1:]
	}

	for len(data) > 0 {
		n := min(int(data[0]), len(data[1:]))
		chunk := data[1 : 1+n]
		chunks = append(chunks, chunk)
		data = data[n+1:]
	}

	return phrases, chunks
}

func FuzzSecretMasker(f *testing.F) {
	// seed corpus from test data
	for _, input := range convertMaskingTestsToFuzzInput() {
		f.Add(input)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		secrets, chunks := parseFuzzInput(data)
		input := bytes.Join(chunks, nil)

		var buf bytes.Buffer
		masker := New(&buf)

		unique := make(map[string]struct{})

		var phrases []string
		for _, s := range secrets {
			if len(s) == 0 {
				continue
			}
			str := string(s)
			if _, ok := unique[str]; !ok {
				unique[str] = struct{}{}
				phrases = append(phrases, str)
				masker.Add(str, Mask, nil)
			}
		}

		for _, chunk := range chunks {
			_, err := masker.Write(chunk)
			require.NoError(t, err)
		}

		require.NoError(t, masker.Close())

		maskedOutput := buf.String()

		sort.SliceStable(phrases, func(i, j int) bool {
			return len(phrases[i]) > len(phrases[j])
		})

		var replace []string
		for _, phrase := range phrases {
			replace = append(replace, phrase, "[MASKED]")
		}

		expectedOutput := strings.NewReplacer(replace...).Replace(string(input))

		assert.Equalf(t, expectedOutput, maskedOutput,
			"masking failure: phrases (%d): %q, input (chunked): %q, input: %q",
			len(phrases), phrases, chunks, input,
		)
	})
}

func BenchmarkWrite(b *testing.B) {
	randomData := make([]byte, 64*1024)
	rand.Read(randomData)

	prose := bytes.Repeat([]byte("the quick brown fox jumps over the lazy dog\n"), 1024)

	benchmarks := []struct {
		name    string
		data    []byte
		phrases []string
	}{
		{
			name: "plaintext",
			data: randomData,
		},
		{
			name: "no_match",
			data: prose,
			phrases: []string{
				"AAAA-BBBB-CCCC-DDDD",
				"supersecretpassword",
				"ghp_abc123def456ghi789",
				"AKIAIOSFODNN7EXAMPLE",
				"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			},
		},
		{
			name:    "frequent_match",
			data:    prose,
			phrases: []string{"the", "fox", "dog", "over"},
		},
		{
			// "secre" repeated but never "secret", causing constant
			// partial matches that fail and replay.
			name:    "partial_match",
			data:    bytes.Repeat([]byte("secre "), 1024),
			phrases: []string{"secret"},
		},
	}

	for _, bc := range benchmarks {
		b.Run(bc.name, func(b *testing.B) {
			m := New(io.Discard)
			for _, phrase := range bc.phrases {
				m.Add(phrase, Mask, nil)
			}

			b.SetBytes(int64(len(bc.data)))
			b.ResetTimer()

			for range b.N {
				_, _ = m.Write(bc.data)
			}
		})
	}

	// Many phrases: 500 random 20-byte phrases unlikely to appear in the
	// random input, benchmarking root-level edge miss with a large trie.
	b.Run("many_phrases", func(b *testing.B) {
		m := New(io.Discard)
		phrase := make([]byte, 20)
		for range 500 {
			rand.Read(phrase)
			m.Add(string(phrase), Mask, nil)
		}

		b.SetBytes(int64(len(randomData)))
		b.ResetTimer()

		for range b.N {
			_, _ = m.Write(randomData)
		}
	})

	// Small writes: many small Write calls simulating line-by-line output.
	b.Run("small_writes", func(b *testing.B) {
		lines := bytes.Split(prose, []byte("\n"))

		m := New(io.Discard)
		m.Add("supersecretpassword", Mask, nil)
		m.Add("ghp_abc123def456ghi789", Mask, nil)

		var total int64
		for _, line := range lines {
			total += int64(len(line))
		}

		b.SetBytes(total)
		b.ResetTimer()

		for range b.N {
			for _, line := range lines {
				_, _ = m.Write(line)
			}
		}
	})
}
