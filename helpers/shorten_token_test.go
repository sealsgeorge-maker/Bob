//go:build !integration

package helpers

import (
	"testing"
)

func TestShortenToken(t *testing.T) {
	var tests = []struct {
		in  string
		out string
	}{
		{"short", "short"},
		{"veryverylongtoken", "veryvery"},
		{"glrt-t9Wkyj-HGRkqQ-VWTGAr", "t9Wkyj-H"},
		{"cell_1_t9Wkyj-HGRkqQ-VWTGAr", "t9Wkyj-H"},
		{"glrt-cell_1_t9Wkyj-HGRkqQ-VWTGAr", "t9Wkyj-H"},
		{"glrt-abcDEFG_t9Wkyj-HGRkq", "abcDEFG_"},
		{"glrt-t9Wkyj-cell_1_HGRkqQ-VWTGAr", "t9Wkyj-c"},
	}

	for _, test := range tests {
		t.Run(test.in, func(t *testing.T) {
			actual := ShortenToken(test.in)
			if actual != test.out {
				t.Error("Expected ", test.out, ", get ", actual)
			}
		})
	}
}
