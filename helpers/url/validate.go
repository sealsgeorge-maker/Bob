package url_helpers

import (
	"fmt"
	"net/url"
)

// ValidateURL validates that a URL string can be parsed and has a non-empty host.
// If gitlabHost is provided (non-empty), it also validates that the parsed URL's host matches it.
// Returns an error with a descriptive message if validation fails.
func ValidateURL(urlString string, gitlabHost string) error {
	if urlString == "" {
		return fmt.Errorf("Failed to parse URL: URL is empty")
	}

	parsedURL, err := url.Parse(urlString)
	if err != nil {
		// If parsing fails and gitlabHost is provided, return the specific error message
		// for empty netloc case (which is what happens with "://invalid" URLs)
		if gitlabHost != "" {
			return fmt.Errorf("Failed to parse URL: URL netloc '' does not match gitlab_host '%s'", gitlabHost)
		}
		return fmt.Errorf("Failed to parse URL: %w", err)
	}

	// Check if the netloc (host) is empty
	if parsedURL.Host == "" {
		if gitlabHost != "" {
			return fmt.Errorf("Failed to parse URL: URL netloc '' does not match gitlab_host '%s'", gitlabHost)
		}
		return fmt.Errorf("Failed to parse URL: URL netloc is empty")
	}

	// If gitlabHost is provided, validate it matches
	if gitlabHost != "" && parsedURL.Host != gitlabHost {
		return fmt.Errorf("Failed to parse URL: URL netloc '%s' does not match gitlab_host '%s'", parsedURL.Host, gitlabHost)
	}

	return nil
}
