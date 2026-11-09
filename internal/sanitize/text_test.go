package sanitize

import (
	"strings"
	"testing"
)

func TestTextStripsControlCharactersBeforeRedaction(t *testing.T) {
	cases := []struct {
		name, input, known string
	}{
		{"api key split by NUL", "sk-abc\x00defghijklmnop", ""},
		{"bearer split by NUL", "Bearer\x00 supersecrettokenvalue", ""},
		{"assignment split by NUL", "password\x00=hunter2hunter2", ""},
		{"known credential split by NUL", "sk-abc\x00defghijklmnop", "sk-abcdefghijklmnop"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out string
			if tc.known == "" {
				out = Text(tc.input)
			} else {
				out = Text(tc.input, tc.known)
			}
			if out != "[REDACTED]" {
				t.Fatalf("control-character redaction bypass: input=%q output=%q", tc.input, out)
			}
		})
	}
	if got := Text("a\nb\tc"); got != "a\nb\tc" {
		t.Fatalf("useful newlines or tabs were removed: %q", got)
	}
}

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
