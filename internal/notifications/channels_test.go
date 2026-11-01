package notifications

import (
	"context"
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAdditionalChannelLifecycle(t *testing.T) {
	for _, name := range []string{"slack", "discord"} {
		t.Run(name, func(t *testing.T) {
			url := "https://hooks.slack.com/services/T123/B456/PRIVATECANARY"
			if name == "discord" {
				url = "https://discord.com/api/webhooks/123456/PRIVATECANARY"
			}
			s := New()
			defer s.Close()
			in := Input{Settings: Settings{Enabled: true, ShareMetadata: true, MinimumSeverity: "critical", RepeatMinutes: 60}}
			if name == "slack" {
				in.SlackEnabled = true
				in.SlackWebhook = url
			} else {
				in.DiscordEnabled = true
				in.DiscordWebhook = url
			}
			if err := s.Configure(in); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(s.Config())
			if strings.Contains(string(raw), "PRIVATECANARY") {
				t.Fatal("credential exposed")
			}
			calls := 0
			s.send = func(ctx context.Context, channel, token, chat, webhook, text string) error {
				calls++
				if channel != name || webhook != url {
					t.Fatal("wrong destination")
				}
				return nil
			}
			if err := s.Test(context.Background(), name); err != nil {
				t.Fatal(err)
			}
			if s.Test(context.Background(), name) == nil || calls != 1 {
				t.Fatal("throttle bypassed")
			}
			clock := time.Now().Add(time.Minute)
			s.now = func() time.Time { return clock }
			s.Check(context.Background(), []findings.Finding{finding("alert", "apps", "critical")})
			if calls != 2 {
				t.Fatal("automatic digest not delivered")
			}
			clock = clock.Add(time.Minute)
			s.Check(context.Background(), []findings.Finding{finding("alert", "apps", "critical")})
			if calls != 2 {
				t.Fatal("repeat interval bypassed")
			}

			in.Enabled = false
			in.SlackWebhook = ""
			in.DiscordWebhook = ""
			in.ClearSlack = name == "slack"
			in.ClearDiscord = name == "discord"
			if err := s.Configure(in); err != nil {
				t.Fatal(err)
			}
			if s.Config().SlackConfigured || s.Config().DiscordConfigured {
				t.Fatal("credential retained")
			}
		})
	}
}

func TestAdditionalWebhookContracts(t *testing.T) {
	for name, endpoint := range map[string]string{"slack": "https://hooks.slack.com/services/T123/B456/token", "discord": "https://discord.com/api/webhooks/123/token"} {
		if !validChannelWebhook(name, endpoint) {
			t.Fatal("valid URL rejected")
		}
		for _, bad := range []string{strings.Replace(endpoint, "https:", "http:", 1), strings.Replace(endpoint, ".com/", ".com.evil.test/", 1), endpoint + "?redirect=x", endpoint + "#fragment", "https://127.0.0.1/api/webhooks/123/token"} {
			if validChannelWebhook(name, bad) {
				t.Fatal("unsafe URL accepted")
			}
		}
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if name == "slack" && body["blocks"] == nil {
				t.Fatal("plain text blocks missing")
			}
			if name == "discord" {
				if r.URL.Query().Get("wait") != "true" || body["allowed_mentions"] == nil || len([]rune(body["content"].(string))) > 2000 {
					t.Fatal("unsafe Discord payload")
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}}, nil
		})}
		if err := deliverWithClient(context.Background(), client, name, "", "", endpoint, strings.Repeat("x", 3100)); err != nil {
			t.Fatal(err)
		}
	}
}
