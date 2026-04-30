//go:build !integration

package common

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnvironmentKeyString(t *testing.T) {
	k := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields:   url.Values{"acquisition-key": []string{"abc-123"}},
	}
	assert.Equal(t, "1/sys-1/acquisition-key=abc-123", k.String())
}

func TestEnvironmentKeyStringMultipleFields(t *testing.T) {
	k := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields: url.Values{
			"acquisition-key": []string{"abc-123"},
			"container-id":    []string{"def-456"},
		},
	}
	// url.Values.Encode() sorts keys alphabetically
	assert.Equal(t, "1/sys-1/acquisition-key=abc-123&container-id=def-456", k.String())
}

func TestEnvironmentKeyStringDeterministicAcrossInsertionOrder(t *testing.T) {
	k1 := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields:   url.Values{},
	}
	k1.Fields.Set("zebra", "z-val")
	k1.Fields.Set("alpha", "a-val")
	k1.Fields.Set("mid", "m-val")

	k2 := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields:   url.Values{},
	}
	k2.Fields.Set("alpha", "a-val")
	k2.Fields.Set("mid", "m-val")
	k2.Fields.Set("zebra", "z-val")

	assert.Equal(t, k1.String(), k2.String())
}

func TestEnvironmentKeyStringFormat(t *testing.T) {
	k := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields: url.Values{
			"zebra": []string{"z-val"},
			"alpha": []string{"a-val"},
			"mid":   []string{"m-val"},
		},
	}
	assert.Equal(t, "1/sys-1/alpha=a-val&mid=m-val&zebra=z-val", k.String())
}

func TestParseEnvironmentKey(t *testing.T) {
	k, err := ParseEnvironmentKey("1/sys-1/acquisition-key=abc-123")
	require.NoError(t, err)
	assert.Equal(t, int64(1), k.RunnerID)
	assert.Equal(t, "sys-1", k.SystemID)
	assert.Equal(t, "abc-123", k.Fields.Get("acquisition-key"))
}

func TestParseEnvironmentKeyMultipleFields(t *testing.T) {
	k, err := ParseEnvironmentKey("1/sys-1/acquisition-key=abc&container-id=xyz")
	require.NoError(t, err)
	assert.Equal(t, "abc", k.Fields.Get("acquisition-key"))
	assert.Equal(t, "xyz", k.Fields.Get("container-id"))
}

func TestParseEnvironmentKeyEmptyFields(t *testing.T) {
	k, err := ParseEnvironmentKey("1/sys-1/")
	require.NoError(t, err)
	assert.Equal(t, int64(1), k.RunnerID)
	assert.Equal(t, "sys-1", k.SystemID)
	assert.NotNil(t, k.Fields)
	assert.Len(t, k.Fields, 0)
}

func TestParseEnvironmentKeyMalformed(t *testing.T) {
	_, err := ParseEnvironmentKey("no-slash-here")
	assert.Error(t, err)

	_, err = ParseEnvironmentKey("")
	assert.Error(t, err)

	_, err = ParseEnvironmentKey("1/acquisition-key=abc")
	assert.Error(t, err, "missing system ID segment")
}

func TestParseEnvironmentKeyEmptyRunnerID(t *testing.T) {
	_, err := ParseEnvironmentKey("/sys-1/acquisition-key=abc")
	assert.Error(t, err)
}

func TestParseEnvironmentKeyZeroRunnerID(t *testing.T) {
	_, err := ParseEnvironmentKey("0/sys-1/acquisition-key=abc")
	assert.Error(t, err, "zero runner ID should be rejected")
}

func TestParseEnvironmentKeyNegativeRunnerID(t *testing.T) {
	_, err := ParseEnvironmentKey("-1/sys-1/acquisition-key=abc")
	assert.Error(t, err, "negative runner ID should be rejected")
}

func TestParseEnvironmentKeyEmptySystemID(t *testing.T) {
	_, err := ParseEnvironmentKey("1//acquisition-key=abc")
	assert.Error(t, err)
}

func TestRoundTrip(t *testing.T) {
	original := EnvironmentKey{
		RunnerID: 42,
		SystemID: "machine-abc",
		Fields: url.Values{
			"acquisition-key": []string{"uuid-1234"},
			"container-id":    []string{"container-5678"},
		},
	}
	parsed, err := ParseEnvironmentKey(original.String())
	require.NoError(t, err)
	assert.Equal(t, original.RunnerID, parsed.RunnerID)
	assert.Equal(t, original.SystemID, parsed.SystemID)
	assert.Equal(t, "uuid-1234", parsed.Fields.Get("acquisition-key"))
	assert.Equal(t, "container-5678", parsed.Fields.Get("container-id"))
}

func TestRoundTripWithSpecialChars(t *testing.T) {
	original := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields: url.Values{
			"key-with-quotes":    []string{`value with "quotes"`},
			"key-with-backslash": []string{`path\to\file`},
			"key-with-commas":    []string{"value,with,commas"},
			"key-with-amp":       []string{"a&b=c"},
			"path":               []string{`C:\Users\`},
		},
	}
	parsed, err := ParseEnvironmentKey(original.String())
	require.NoError(t, err)
	assert.Equal(t, `value with "quotes"`, parsed.Fields.Get("key-with-quotes"))
	assert.Equal(t, `path\to\file`, parsed.Fields.Get("key-with-backslash"))
	assert.Equal(t, "value,with,commas", parsed.Fields.Get("key-with-commas"))
	assert.Equal(t, "a&b=c", parsed.Fields.Get("key-with-amp"))
	assert.Equal(t, `C:\Users\`, parsed.Fields.Get("path"))
}

func TestRoundTripEmptyValue(t *testing.T) {
	original := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys-1",
		Fields:   url.Values{"key": []string{""}},
	}
	parsed, err := ParseEnvironmentKey(original.String())
	require.NoError(t, err)
	assert.Equal(t, "", parsed.Fields.Get("key"))
}

func TestRoundTripWithSlashInSystemID(t *testing.T) {
	original := EnvironmentKey{
		RunnerID: 1,
		SystemID: "sys/with/slashes",
		Fields:   url.Values{"k": []string{"v"}},
	}
	wire := original.String()
	assert.Contains(t, wire, "%2F", "slash in SystemID must be percent-encoded on the wire")

	parsed, err := ParseEnvironmentKey(wire)
	require.NoError(t, err)
	assert.Equal(t, "sys/with/slashes", parsed.SystemID)
	assert.Equal(t, int64(1), parsed.RunnerID)
	assert.Equal(t, "v", parsed.Fields.Get("k"))
}

func TestRoundTripWithSpecialCharsInSystemID(t *testing.T) {
	cases := []string{
		"sys?question",
		"sys#hash",
		"sys%percent",
		"sys with space",
		"sys-é-unicode",
	}
	for _, sysID := range cases {
		t.Run(sysID, func(t *testing.T) {
			original := EnvironmentKey{
				RunnerID: 1,
				SystemID: sysID,
				Fields:   url.Values{"k": []string{"v"}},
			}
			parsed, err := ParseEnvironmentKey(original.String())
			require.NoError(t, err)
			assert.Equal(t, sysID, parsed.SystemID)
		})
	}
}

func TestParse_InvalidSystemIDEncoding(t *testing.T) {
	_, err := ParseEnvironmentKey("1/sys%ZZ/foo=bar")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "system ID encoding")
}
