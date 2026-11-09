package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPublicAddressRejectsTransitionAndReservedRanges(t *testing.T) {
	for _, raw := range []string{
		"64:ff9b::a9fe:a9fe", "64:ff9b:1::1", "2002:a9fe:a9fe::1",
		"2001:0000:4136:e378:8000:63bf:3fff:fdd2",
		"240.0.0.1", "0.1.2.3", "192.88.99.1",
	} {
		if publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("transition or reserved address allowed: %s", raw)
		}
	}
	for _, raw := range []string{"93.184.216.34", "2606:4700:4700::1111"} {
		if !publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("public address blocked: %s", raw)
		}
	}
}

func TestPayloadsAndResponseValidation(t *testing.T) {
	for _, name := range []string{"telegram", "teams"} {
		t.Run(name, func(t *testing.T) {
			status := 200
			response := `{"ok":true}`
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("request shape")
				}
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				if json.Unmarshal(raw, &body) != nil {
					t.Fatal("invalid JSON")
				}
				if name == "telegram" {
					if r.URL.Host != "api.telegram.org" || r.URL.Path != "/bot"+bot+"/sendMessage" || body["parse_mode"] != nil || body["text"] != "test" {
						t.Fatal("telegram contract")
					}
				}
				if name == "teams" {
					if body["type"] != "message" || body["attachments"] == nil {
						t.Fatal("adaptive card missing")
					}
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response)), Header: http.Header{}}, nil
			})}
			if err := deliverWithClient(context.Background(), client, name, bot, "1234", hook, "test"); err != nil {
				t.Fatal(err)
			}
			status = 429
			if deliverWithClient(context.Background(), client, name, bot, "1234", hook, "test") == nil {
				t.Fatal("rate limit ignored")
			}
			if name == "telegram" {
				status = 200
				response = `{"ok":false}`
				if deliverWithClient(context.Background(), client, name, bot, "1234", hook, "test") == nil {
					t.Fatal("Telegram failure ignored")
				}
			}
		})
	}
}
func TestDestinationRestrictions(t *testing.T) {
	if !validWebhook(hook) {
		t.Fatal("workflow rejected")
	}
	for _, v := range []string{"http://example.logic.azure.com/workflows/id/invoke?sig=x", "https://example.logic.azure.com.evil.test/workflows/id/invoke?sig=x", "https://127.0.0.1/workflows/id/invoke?sig=x", "https://user@example.logic.azure.com/workflows/id/invoke?sig=x", "https://example.logic.azure.com:8443/workflows/id/invoke?sig=x", "https://example.logic.azure.com/workflows/id/invoke"} {
		if validWebhook(v) {
			t.Fatal("unsafe destination accepted", v)
		}
	}
	for _, v := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "fc00::1", "::ffff:192.168.1.2", "100.64.0.1", "0.0.0.0"} {
		if publicAddress(netip.MustParseAddr(v)) {
			t.Fatal("nonpublic IP allowed", v)
		}
	}
	if !publicAddress(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public IP rejected")
	}
	if validToken("1234/../../api") || validChat("123\nBAD") {
		t.Fatal("path injection accepted")
	}
}
