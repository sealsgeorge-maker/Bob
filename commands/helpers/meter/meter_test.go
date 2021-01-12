package meter

import (
	"io"
	"io/ioutil"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMeter(t *testing.T) {
	var original = meterUpdateFrequency
	defer func() {
		meterUpdateFrequency = original
	}()

	// the original io.ReadCloser is returned if the meter update frequency
	// is zero.
	m := New(ioutil.NopCloser(nil), func(uint64, bool, time.Duration) {})
	_, ok := m.(*meter)
	assert.False(t, ok, "type should not be meter")

	// update meterUpdateFrequency
	meterUpdateFrequency = 500 * time.Millisecond
	complete := make(chan struct{}, 1)
	m = New(
		ioutil.NopCloser(strings.NewReader("foobar")),
		func(written uint64, done bool, since time.Duration) {
			if done {
				assert.Equal(t, uint64(6), written)
				close(complete)
			}
		},
	)

	_, err := io.Copy(ioutil.Discard, m)
	assert.NoError(t, err)
	assert.NoError(t, m.Close())
	<-complete

	// another close shouldn't be a problem
	assert.NoError(t, m.Close())
}

func TestFormatByteRate(t *testing.T) {
	tests := map[string]struct {
		size     uint64
		d        time.Duration
		expected string
	}{
		"format bytes":     {1, time.Second, "1 B/s"},
		"format kilobytes": {1000, time.Second, "1.0 KB/s"},
		"format megabytes": {1000000, time.Second, "1.0 MB/s"},
		"format gigabytes": {1000000000, time.Second, "1.0 GB/s"},
		"format petabytes": {1000000000000, time.Second, "1.0 TB/s"},
		"format terabytes": {1000000000000000, time.Second, "1.0 PB/s"},

		"format kilobytes under": {1490, time.Second, "1.5 KB/s"},
		"format megabytes under": {1490000, time.Second, "1.5 MB/s"},
		"format gigabytes under": {1490000000, time.Second, "1.5 GB/s"},
		"format petabytes under": {1490000000000, time.Second, "1.5 TB/s"},
		"format terabytes under": {1490000000000000, time.Second, "1.5 PB/s"},

		"format kilobytes over": {1510, time.Second, "1.5 KB/s"},
		"format megabytes over": {1510000, time.Second, "1.5 MB/s"},
		"format gigabytes over": {1510000000, time.Second, "1.5 GB/s"},
		"format petabytes over": {1510000000000, time.Second, "1.5 TB/s"},
		"format terabytes over": {1510000000000000, time.Second, "1.5 PB/s"},

		"format kilobytes exact": {1300, time.Second, "1.3 KB/s"},
		"format megabytes exact": {1300000, time.Second, "1.3 MB/s"},
		"format gigabytes exact": {1300000000, time.Second, "1.3 GB/s"},
		"format petabytes exact": {1300000000000, time.Second, "1.3 TB/s"},
		"format terabytes exact": {1300000000000000, time.Second, "1.3 PB/s"},

		"format bytes (non-second)":  {10, 2 * time.Second, "5 B/s"},
		"format bytes (zero-second)": {10, 0, "10.0 GB/s"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.expected, FormatByteRate(tc.size, tc.d))
		})
	}
}

func TestFormatBytes(t *testing.T) {
	tests := map[string]struct {
		size     uint64
		expected string
	}{
		"format bytes":     {1, "1 B"},
		"format kilobytes": {1100, "1.10 KB"},
		"format megabytes": {1110000, "1.11 MB"},
		"format gigabytes": {1111000000, "1.11 GB"},
		"format petabytes": {1111100000000, "1.11 TB"},
		"format terabytes": {1111110000000000, "1.11 PB"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.expected, FormatBytes(tc.size))
		})
	}
}
