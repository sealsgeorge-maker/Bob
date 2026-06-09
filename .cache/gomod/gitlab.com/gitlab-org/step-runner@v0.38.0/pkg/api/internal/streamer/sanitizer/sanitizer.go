// Package sanitizer wraps output streams with secret masking. It
// composes phrasestream layers to provide:
//
//   - Pre-known secret phrases supplied at construction.
//   - GitLab token-prefix masking (e.g. "glpat-XXX" -> "[MASKED]"), with
//     a configurable prefix list defaulting to DefaultTokenPrefixes.
//   - URL-parameter value masking for a hardcoded set of credential-
//     bearing query keys (e.g. "?private_token=XXX" -> "?private_token=[MASKED]").
//   - Runtime secret registration via the GitHub-style ::add-mask::
//     workflow command. Secrets registered on any wrapped stream are
//     masked across all of them.
package sanitizer

import (
	"errors"
	"io"

	"gitlab.com/gitlab-org/step-runner/pkg/api/internal/streamer/phrasestream"
)

// Config configures a Sanitizer.
type Config struct {
	// Phrases are pre-known secrets. Each phrase (and a handful of common
	// encodings — base64, URL-, JSON-, XML-escaped, etc.) is registered as
	// a mask target on every wrapped stream.
	Phrases []string

	// TokenPrefixes overrides DefaultTokenPrefixes when non-nil. An
	// explicit empty slice disables token-prefix masking entirely.
	TokenPrefixes []string
}

// Sanitizer wraps output streams, masking secrets registered at
// construction (Config.Phrases) and at runtime (::add-mask:: directive)
// from every wrapped stream.
type Sanitizer struct {
	control []*phrasestream.Phrasestream
	maskers []*phrasestream.Phrasestream
}

// New returns a Sanitizer wrapping the supplied outputs. Get(i) returns
// the wrapped writer for the i-th output, in argument order.
func New(cfg Config, outputs ...io.Writer) *Sanitizer {
	s := &Sanitizer{}

	for _, output := range outputs {
		masker := phrasestream.New(output)
		s.control = append(s.control, phrasestream.New(masker))
		s.maskers = append(s.maskers, masker)
	}

	for _, control := range s.control {
		control.Add("::add-mask::", s.handleAddMask, phrasestream.StopCRLF)
	}

	for _, phrase := range cfg.Phrases {
		s.addMask(phrase)
	}

	tokenPrefixes := cfg.TokenPrefixes
	if tokenPrefixes == nil {
		tokenPrefixes = DefaultTokenPrefixes
	}
	for _, masker := range s.maskers {
		for _, prefix := range tokenPrefixes {
			masker.Add(prefix, phrasestream.Mask, stopNonTokenChar)
		}
		// Each key gets ?key= and &key= phrases so it matches anywhere
		// in the query string.
		for _, key := range urlParamKeys {
			masker.Add("?"+key+"=", maskParamValue, stopParamEnd)
			masker.Add("&"+key+"=", maskParamValue, stopParamEnd)
		}
	}

	return s
}

// Get returns the wrapped writer for the i-th output, or nil if i is
// out of range.
func (s *Sanitizer) Get(idx int) io.Writer {
	if idx < len(s.control) {
		return s.control[idx]
	}
	return nil
}

func (s *Sanitizer) Close() error {
	var errs []error
	for _, control := range s.control {
		errs = append(errs, control.Close())
	}
	for _, masker := range s.maskers {
		errs = append(errs, masker.Close())
	}
	return errors.Join(errs...)
}

// handleAddMask handles ::add-mask::SECRET<CRLF>: registers SECRET on
// every stream then re-emits the directive into the masker so the
// secret in the directive itself is masked, yielding "::add-mask::[MASKED]".
func (s *Sanitizer) handleAddMask(w io.Writer, _ string, buf []byte) error {
	secret := string(buf)
	s.addMask(secret)
	_, _ = w.Write([]byte("::add-mask::" + secret))
	return nil
}

// addMask registers a phrase (and its common encodings) on every
// stream's masker. s.maskers is set in New and never modified, and
// each phrasestream.Add is internally serialized, so this is safe to
// call concurrently.
func (s *Sanitizer) addMask(phrase string) {
	for _, masker := range s.maskers {
		for _, encoded := range encode(phrase) {
			masker.Add(encoded, phrasestream.Mask, nil)
		}
	}
}
