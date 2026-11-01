package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/findings"
)

func TestCustomAndSignalConnections(t *testing.T) {
	for _, name := range []string{"custom", "signal"} {
		t.Run(name, func(t *testing.T) {
			s := New()
			defer s.Close()
			in := Input{Settings: Settings{Enabled: true, ShareMetadata: true, MinimumSeverity: "critical", RepeatMinutes: 60}}
			endpoint := "https://receiver.example/alerts?token=URLCANARY"
			token := "TOKENCANARY"
			if name == "custom" {
				in.CustomEnabled = true
				in.CustomWebhook = endpoint
				in.CustomToken = token
			} else {
				endpoint = "https://signal.example/v2/send"
				in.SignalEnabled = true
				in.SignalWebhook = endpoint
				in.SignalToken = token
				in.SignalNumber = "+441234567890"
				in.SignalRecipients = []string{"+441234567891", "group.abc123="}
			}
			if err := s.Configure(in); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(s.Config())
			for _, secret := range []string{token, endpoint, "+441234567890", "+441234567891", "group.abc123="} {
				if strings.Contains(string(raw), secret) {
					t.Fatal("connection leaked")
				}
			}
			calls := 0
			s.send = func(ctx context.Context, channel, bearer, chat, url, message string) error {
				calls++
				if channel != name || bearer != token || url != endpoint {
					t.Fatal("wrong connection")
				}
				if name == "signal" {
					var d signalDestination
					if json.Unmarshal([]byte(chat), &d) != nil || !validSignal(d) {
						t.Fatal("Signal destination lost")
					}
				}
				return nil
			}
			// Omitted credentials and phone numbers survive ordinary preference edits.
			if err := s.Configure(Input{Settings: s.Config().Settings}); err != nil {
				t.Fatal(err)
			}
			s.Check(context.Background(), []findings.Finding{finding("test", "apps", "critical")})
			if calls != 1 {
				t.Fatal("digest was not delivered")
			}
			clear := Input{Settings: s.Config().Settings}
			clear.Enabled = false
			clear.ClearCustom = name == "custom"
			clear.ClearSignal = name == "signal"
			if err := s.Configure(clear); err != nil {
				t.Fatal(err)
			}
			if s.Config().CustomConfigured || s.Config().SignalConfigured {
				t.Fatal("connection retained")
			}
		})
	}
}
func TestCustomEgressPolicy(t *testing.T) {
	s := New()
	defer s.Close()
	if err := s.SetEgress([]string{"http://signal.notifications.svc:8080"}, []string{"10.20.0.0/16"}); err != nil {
		t.Fatal(err)
	}
	p := s.egress
	for _, endpoint := range []string{"http://signal.notifications.svc:8080/v2/send", "https://hooks.example/alerts?key=secret"} {
		if !p.allows(endpoint) {
			t.Fatal("valid destination blocked")
		}
	}
	for _, endpoint := range []string{"http://other.svc:8080/v2/send", "http://signal.notifications.svc:8080.evil/v2/send", "https://user:secret@hooks.example/a", "https://hooks.example/a#fragment", "ftp://hooks.example/a", "https://hooks.example:8443/a"} {
		if p.allows(endpoint) {
			t.Fatal("invalid destination permitted")
		}
	}
	if !p.allowsIP(netip.MustParseAddr("10.20.1.2"), true) {
		t.Fatal("allowed private range blocked")
	}
	for _, address := range []string{"127.0.0.1", "169.254.169.254", "10.21.1.2", "::1", "fe80::1"} {
		if p.allowsIP(netip.MustParseAddr(address), true) {
			t.Fatal("unsafe IP permitted")
		}
	}
	if p.allowsIP(netip.MustParseAddr("10.20.1.2"), false) {
		t.Fatal("unapproved origin can access private network")
	}
	if s.SetEgress([]string{"https://hooks.example/path"}, nil) == nil || s.SetEgress(nil, []string{"invalid"}) == nil {
		t.Fatal("invalid deployment allowance accepted")
	}
	// A user cannot reach loopback even with an installation origin allowance.
	if err := s.SetEgress([]string{"http://127.0.0.1:8080"}, []string{"0.0.0.0/0"}); err != nil {
		t.Fatal(err)
	}
	if deliverWithPolicy(context.Background(), s.egress, "custom", "", "", "http://127.0.0.1:8080/a", "test") == nil {
		t.Fatal("loopback request accepted")
	}
}
func TestCustomAndSignalPayloads(t *testing.T) {
	for _, name := range []string{"custom", "signal"} {
		status := 200
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("Content-Type") != "application/json" {
				t.Fatal("request contract")
			}
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["message"] != "test" {
				t.Fatal("message missing")
			}
			if name == "custom" && (body["schemaVersion"] != "v1" || body["source"] != "cluster-brain") {
				t.Fatal("custom schema")
			}
			if name == "signal" && (body["number"] != "+441234567890" || len(body["recipients"].([]any)) != 1) {
				t.Fatal("Signal payload")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
		})}
		chat := signalJSON("+441234567890", []string{"+441234567891"})
		if err := deliverWithClient(context.Background(), client, name, "secret", chat, "https://receiver.example/v2/send", "test"); err != nil {
			t.Fatal(err)
		}
		status = 302
		if deliverWithClient(context.Background(), client, name, "secret", chat, "https://receiver.example/v2/send", "test") == nil {
			t.Fatal("redirect accepted")
		}
	}
	if validSignal(signalDestination{"+441234567890", []string{"not-a-number"}}) {
		t.Fatal("invalid recipient accepted")
	}
}
