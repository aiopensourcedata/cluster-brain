// Package sanitize minimizes untrusted text before displaying logs or sending AI context.
package sanitize

import (
	"regexp"
	"strings"
	"unicode"
)

var patterns = []*regexp.Regexp{
	regexp.MustCompile(`(?is)-----BEGIN (?:[A-Z ]+)?PRIVATE KEY-----.*?(?:-----END (?:[A-Z ]+)?PRIVATE KEY-----|$)`),
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`),
	regexp.MustCompile(`(?i)\b(?:sk-(?:proj-)?[A-Za-z0-9_-]{12,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[A-Z0-9]{16})\b`),
	regexp.MustCompile(`(?i)(?:"?(?:password|passwd|secret|token|api[_-]?key|authorization|credential|access[_-]?key)"?\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;}]+)`),
	regexp.MustCompile(`(?i)https?://[^\s/@:]+:[^\s/@]+@`),
}

// Text is best-effort redaction, not a general secret detector. Known credentials
// must be supplied at the model/output boundary; no raw secrets are fetched to find them.
func Text(s string, known ...string) string {
	// Strip control characters before matching. Otherwise a credential split by
	// a control character evades both known-secret replacement and the patterns,
	// then is reconstructed when the control character is removed.
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	s = strings.ToValidUTF8(s, "�")
	for _, secret := range known {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "[REDACTED]")
		}
	}
	for _, p := range patterns {
		s = p.ReplaceAllString(s, "[REDACTED]")
	}
	return s
}

func Bound(s string, n int) string {
	if len(s) <= n {
		return strings.ToValidUTF8(s, "�")
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}
