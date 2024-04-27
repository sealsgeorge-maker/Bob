package helpers

import (
	"regexp"
	"strings"
)

const shortTokenLength = 8

var cellRegexp = regexp.MustCompile(`(?m)cell_\d+_(?P<token>.+)`)

func ShortenToken(token string) string {
	if len(token) <= shortTokenLength {
		return token
	}

	// Remove prefix if token is prefixed with CREATED_RUNNER_TOKEN_PREFIX: glrt- (for Gitlab Runner Token).
	token, _ = strings.CutPrefix(token, "glrt-")

	// Check if token is prefixed with cell routing info. Let's skip it if that's the case.
	if strings.HasPrefix(token, "cell_") {
		matches := cellRegexp.FindAllStringSubmatch(token, -1)
		if len(matches) > 0 {
			token = matches[0][1]
		}
	}

	return token[:shortTokenLength]
}

func isInvalidPrefixRune(r rune) bool {
	return (r < '0' || r > '9') && (r < 'A' || r > 'F') && (r < 'a' || r > 'f')
}
