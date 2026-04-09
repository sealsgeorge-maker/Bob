package api_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/api"
)

func TestGetSocketAddr(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		expectAddr string
		expectErr  string
	}{
		{
			name:      "invalid socket path",
			args:      []string{"/foo/bar/baz"},
			expectErr: "invalid socket dir",
		},
		{
			name:      "empty socket path",
			args:      []string{""},
			expectErr: "invalid empty socket dir",
		},
		{
			name:       "absent socket path uses default",
			args:       nil,
			expectAddr: "step-runner.sock",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			socketAddr, err := api.GetSocketAddr(test.args)
			if test.expectErr == "" {
				require.Contains(t, socketAddr.String(), test.expectAddr)
			} else {
				require.ErrorContains(t, err, test.expectErr)
			}
		})
	}
}
