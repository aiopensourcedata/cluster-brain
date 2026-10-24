package sanitize

import (
	"strings"
	"testing"
)

func TestRedactsSecretsAndPreservesUsefulLogs(t *testing.T) {
	input := "connection refused port 5432\npassword=supersecret token: abc123 Authorization: Bearer opaque-token\n{\"api_key\":\"hidden-value\"}\n-----BEGIN RSA PRIVATE KEY-----\nprivate-material\n-----END RSA PRIVATE KEY-----\nknown-value\x1b[31m"
	output := Text(input, "known-value")
	for _, secret := range []string{"supersecret", "abc123", "opaque-token", "hidden-value", "private-material", "known-value", "\x1b"} {
		if strings.Contains(output, secret) {
			t.Errorf("leaked %q", secret)
		}
	}
	if !strings.Contains(output, "connection refused port 5432") {
		t.Fatal("useful evidence erased")
	}
}
