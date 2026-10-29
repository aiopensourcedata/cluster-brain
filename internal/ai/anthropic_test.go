package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func anthropicFixture(t *testing.T, handler roundTripFunc) *anthropicProvider {
	t.Helper()
	p, err := NewAnthropic(Settings{Provider: "anthropic", Endpoint: AnthropicOrigin, Model: DefaultModel("anthropic"), AllowPaidModels: true}, "explicit-claude-key")
	if err != nil {
		t.Fatal(err)
	}
	provider := p.(*anthropicProvider)
	provider.http.Transport = anthropicTransport{base: handler, key: "explicit-claude-key"}
	t.Cleanup(provider.Close)
	return provider
}
func claudeEvent(kind, data string) string { return "event: " + kind + "\ndata: " + data + "\n\n" }
func claudeStart() string {
	return claudeEvent("message_start", `{"type":"message_start","message":{"id":"msg-test","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[],"usage":{"input_tokens":10,"cache_read_input_tokens":3,"cache_creation_input_tokens":2,"output_tokens":0}}}`)
}
func claudeFinish(reason string) string {
	return claudeEvent("message_delta", `{"type":"message_delta","delta":{"stop_reason":"`+reason+`"},"usage":{"output_tokens":5}}`) + claudeEvent("message_stop", `{"type":"message_stop"}`)
}
func TestAnthropicNativeStreamingAndAccounting(t *testing.T) {
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "ambient-private-token")
	t.Setenv("ANTHROPIC_API_KEY", "ambient-private-key")
	p := anthropicFixture(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != AnthropicOrigin+"/v1/messages" || r.Header.Get("x-api-key") != "explicit-claude-key" || r.Header.Get("Authorization") != "" || r.Header.Get("anthropic-version") == "" {
			t.Fatal(r.URL, r.Header)
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Fatal("invalid body")
		}
		if body["max_tokens"] != float64(128) || body["stream"] != true || body["tools"] != nil || body["system"] == nil {
			t.Fatal(body)
		}
		text := claudeEvent("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`) + claudeEvent("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`)
		return providerResponse(200, "text/event-stream", claudeStart()+text+claudeFinish("end_turn")), nil
	})
	m := &Measurements{}
	out := ""
	err := (measuredProvider{Provider: p, measurement: m}).Stream(context.Background(), Generation{MaxTokens: 128, JSON: true, Messages: []Message{{Role: "system", Content: "policy"}, {Role: "user", Content: "question"}}}, func(v string) error { out += v; return nil })
	if err != nil || out != "hello" || m.InputTokens == nil || *m.InputTokens != 15 || m.OutputTokens == nil || *m.OutputTokens != 5 || m.Model != "claude-haiku-5-5" || m.CostUSD != nil {
		t.Fatal(out, m, err)
	}
}
func TestAnthropicRejectsUnsafeAndIncompleteResponses(t *testing.T) {
	for name, body := range map[string]string{"length": claudeStart() + claudeFinish("max_tokens"), "tool": claudeStart() + claudeEvent("content_block_start", `{"type":"content_block_start","content_block":{"type":"tool_use","name":"shell"}}`), "incomplete": claudeStart(), "refusal": claudeStart() + claudeFinish("refusal")} {
		t.Run(name, func(t *testing.T) {
			p := anthropicFixture(t, func(*http.Request) (*http.Response, error) {
				return providerResponse(200, "text/event-stream", body), nil
			})
			if p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil }) == nil {
				t.Fatal("invalid response accepted")
			}
		})
	}
}
func TestAnthropicModelsAndSafeFailures(t *testing.T) {
	p := anthropicFixture(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/models" || r.URL.RawQuery != "limit=100" {
			t.Fatal(r.URL)
		}
		return providerResponse(200, "application/json", `{"data":[{"id":"claude-haiku-5-5"},{"id":"other"}],"has_more":false}`), nil
	})
	models, err := p.Models(context.Background())
	if err != nil || len(models) != 1 {
		t.Fatal(models, err)
	}
	for _, code := range []int{401, 403, 429, 500, 307} {
		calls := 0
		p := anthropicFixture(t, func(*http.Request) (*http.Response, error) {
			calls++
			return providerResponse(code, "application/json", `{"error":{"message":"private-body explicit-claude-key"}}`), nil
		})
		err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
		if err == nil || calls != 1 || strings.Contains(err.Error(), "private-body") || strings.Contains(err.Error(), "explicit-claude-key") {
			t.Fatal(err, calls)
		}
	}
}
func TestAnthropicCancellationReachesRequest(t *testing.T) {
	entered := make(chan struct{})
	observed := make(chan struct{})
	p := anthropicFixture(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(observed)
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.Stream(ctx, Generation{MaxTokens: 128}, func(string) error { return nil }) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request never entered")
	}
	cancel()
	select {
	case <-observed:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream did not observe cancellation")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not stop")
	}
}
func TestAnthropicConfigurationPolicy(t *testing.T) {
	s := New(&tools.Registry{}, nil)
	defer s.Close()
	cfg := Settings{Enabled: true, Provider: "anthropic", Endpoint: AnthropicOrigin, Model: DefaultModel("anthropic")}
	if s.Configure(policy.Operator(), cfg, "key") == nil {
		t.Fatal("missing paid consent accepted")
	}
	cfg.AllowPaidModels = true
	if s.Configure(policy.Operator(), cfg, "") == nil {
		t.Fatal("missing key accepted")
	}
	if err := s.Configure(policy.Operator(), cfg, "key"); err != nil {
		t.Fatal(err)
	}
	cfg.Endpoint = GeminiOrigin
	if s.Configure(policy.Operator(), cfg, "key") == nil {
		t.Fatal("mismatched endpoint accepted")
	}
	blocked := anthropicTransport{base: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("forbidden request reached network")
		return nil, nil
	}), key: "key"}
	for _, url := range []string{"https://attacker.invalid/v1/messages", AnthropicOrigin + "/v1/messages?key=x", AnthropicOrigin + "/v1/files"} {
		req, _ := http.NewRequest("POST", url, nil)
		if _, err := blocked.RoundTrip(req); err == nil {
			t.Fatal(url)
		}
	}
}
