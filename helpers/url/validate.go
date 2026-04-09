package url_helpers

import (
	"fmt"
	"net/url"
)

// ValidateURL parses a URL and validates that its network location (host) matches
// the expected gitlab_host. Returns an error if the URL cannot be parsed or if the
// netloc does not match the expected gitlab_host.
func ValidateURL(urlStr string, gitlabHost string) error {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return fmt.Errorf("failed to parse URL: %w", err)
	}

	netloc := parsedURL.Host
	if netloc == "" {
		return fmt.Errorf("failed to parse URL: URL netloc '' does not match gitlab_host '%s'", gitlabHost)
	}

	if netloc != gitlabHost {
		return fmt.Errorf("failed to parse URL: URL netloc '%s' does not match gitlab_host '%s'", netloc, gitlabHost)
	}

	return nil
}
