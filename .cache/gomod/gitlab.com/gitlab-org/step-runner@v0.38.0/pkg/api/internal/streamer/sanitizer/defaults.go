package sanitizer

import "io"

// DefaultTokenPrefixes are the GitLab-issued token prefixes Step Runner
// scrubs by default. See https://docs.gitlab.com/security/tokens/#token-prefixes.
// Callers can override via Config.TokenPrefixes.
var DefaultTokenPrefixes = []string{
	"glpat-",           // Personal access token
	"gloas-",           // OAuth application secret
	"gldt-",            // Deploy token
	"glrt-",            // Runner authentication token
	"glrtr-",           // Runner authentication token (via registration)
	"glcbt-",           // CI/CD job token
	"glptt-",           // Trigger token
	"glft-",            // Feed token
	"glimt-",           // Incoming mail token
	"glagent-",         // GitLab agent for Kubernetes token
	"glwt-",            // Workspace token (GitLab 18.2+)
	"_gitlab_session=", // GitLab session cookie
	"glsoat-",          // SCIM token
	"glffct-",          // Feature flags client token
	"gltok-",           // Retained for safety; not currently listed in docs but historically issued.
}

// urlParamKeys are the URL parameter keys whose values are sanitised when
// they appear in log output. These are GitLab- and AWS-issued credentials
// commonly leaked in URL query strings.
var urlParamKeys = []string{
	// GitLab params (always emitted lowercase).
	"private_token",      // 20-char GitLab API token
	"authenticity_token", // base64-encoded random 64 bytes
	"rss_token",          // 20-char RSS feed token (legacy)

	// AWS pre-signed URL parameters. AWS Signature Version 4 emits these in
	// CamelCase (X-Amz-Signature, etc.) and that's what real pre-signed URLs
	// look like in the wild. Some intermediaries lowercase them, so register
	// both common casings — phrase matching is byte-exact, so each casing
	// needs its own entry.
	"X-Amz-Signature", // AWS pre-signed signature (hex SHA256 HMAC)
	"x-amz-signature",
	"X-Amz-Credential", // AWS pre-signed credential
	"x-amz-credential",
	"X-Amz-Security-Token",
	"x-amz-security-token",
}

// tokenAlphabet are the bytes that may appear in a GitLab token body.
// Chars outside this set terminate the match.
var tokenAlphabet = func() [256]bool {
	var a [256]bool
	for _, b := range []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-._=") {
		a[b] = true
	}
	return a
}()

func stopNonTokenChar(b byte) bool { return !tokenAlphabet[b] }

// stopParamEnd terminates a URL-parameter match at reserved separators
// (?, &), ASCII whitespace, or control bytes. Not spec-rigorous, but
// real URL emitters aren't either.
func stopParamEnd(b byte) bool {
	return b == '?' || b == '&' || b <= ' ' || b == 0x7f
}

// maskParamValue re-emits "<phrase>[MASKED]" so the parameter key stays
// visible while its value is masked.
func maskParamValue(w io.Writer, phrase string, _ []byte) error {
	if _, err := w.Write([]byte(phrase)); err != nil {
		return err
	}
	_, err := w.Write([]byte("[MASKED]"))
	return err
}
