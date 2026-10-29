package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func TestGeminiCompatibleRequestsAndIsolation(t *testing.T) {
	p := directFixture(t, "gemini", func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != GeminiOrigin+"/v1beta/openai/chat/completions" || r.Header.Get("Authorization") != "Bearer explicit-provider-key" {
			t.Fatal(r.URL)
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Fatal("invalid body")
		}
		if body["max_tokens"] != float64(128) || body["thinking"] != nil || body["reasoning_effort"] != nil || body["store"] != nil || body["tools"] != nil {
			t.Fatal(body)
		}
		return providerResponse(200, "text/event-stream", chunk("answer", "stop")+"data: [DONE]\n\n"), nil
	})
	defer p.Close()
	if err := p.Stream(context.Background(), Generation{MaxTokens: 128, JSON: true}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
}
func TestGeminiConfigurationPolicy(t *testing.T) {
	service := New(&tools.Registry{}, nil)
	defer service.Close()
	cfg := Settings{Enabled: true, Provider: "gemini", Endpoint: GeminiOrigin, Model: DefaultModel("gemini")}
	if service.Configure(policy.Operator(), cfg, "key") == nil {
		t.Fatal("missing charge consent accepted")
	}
	cfg.AllowPaidModels = true
	if err := service.Configure(policy.Operator(), cfg, "key"); err != nil {
		t.Fatal(err)
	}
	cfg.Endpoint = OpenAIOrigin
	if service.Configure(policy.Operator(), cfg, "key") == nil {
		t.Fatal("wrong endpoint accepted")
	}
}
func TestGeminiModelsAndFailures(t *testing.T) {
	p := directFixture(t, "gemini", func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			t.Fatal(r.URL)
		}
		return providerResponse(200, "application/json", `{"data":[{"id":"gemini-3.8-flash"},{"id":"gpt-other"}]}`), nil
	})
	defer p.Close()
	models, err := p.Models(context.Background())
	if err != nil || len(models) != 1 || models[0] != DefaultModel("gemini") {
		t.Fatal(models, err)
	}
}
