package expression

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTemplate(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		expectErr string
	}{
		{
			name:      "happy path - valid expression",
			input:     "${{ 1 + 2 }}",
			expectErr: "",
		},
		{
			name:      "error case - invalid syntax",
			input:     "${{ 1 + }}",
			expectErr: `[8:10] parsing expression failed at "}}": expecting unary expression got }}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseTemplate(tt.input)

			if tt.expectErr != "" {
				require.Error(t, err)
				assert.EqualError(t, err, tt.expectErr)
				et := &ParseError{}
				assert.ErrorAs(t, err, &et)
				assert.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, result)
			}
		})
	}
}
