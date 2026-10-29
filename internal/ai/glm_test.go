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

func TestGLMStreamingParametersAndAccounting(t *testing.T) {
	for _, model := range []string{"glm-5.3", "glm-4.7"} {
		t.Run(model, func(t *testing.T) {
			p := directFixture(t, "glm", func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != GLMOrigin+"/api/paas/v4/chat/completions" || r.Header.Get("Authorization") != "Bearer explicit-provider-key" {
					t.Fatal(r.URL)
				}
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Fatal("invalid request")
				}
				if body["max_tokens"] != float64(128) || body["stream_options"] != nil || body["tools"] != nil || body["store"] != nil || body["max_completion_tokens"] != nil {
					t.Fatal(body)
				}
				if model == "glm-5.3" {
					if body["reasoning_effort"] != "low" || body["thinking"] != nil {
						t.Fatal(body)
					}
				} else {
					if body["thinking"].(map[string]any)["type"] != "disabled" || body["reasoning_effort"] != nil {
						t.Fatal(body)
					}
				}
				return providerResponse(200, "text/event-stream", `data: {"model":"glm-5.3","choices":[{"index":0,"delta":{"reasoning_content":"hidden thought","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":4,"total_tokens":24}}`+"\n\ndata: [DONE]\n\n"), nil
			})
			defer p.Close()
			p.settings.Model = model
			m := &Measurements{}
			text := ""
			err := (measuredProvider{Provider: p, measurement: m}).Stream(context.Background(), Generation{MaxTokens: 128, JSON: true}, func(s string) error { text += s; return nil })
			if err != nil || text != "answer" || m.InputTokens == nil || *m.InputTokens != 20 || m.Model != "glm-5.3" || m.CostUSD != nil {
				t.Fatal(text, m, err)
			}
		})
	}
}
func TestGLMConfigurationAndNoInventedDiscovery(t *testing.T) {
	s := New(&tools.Registry{}, nil)
	defer s.Close()
	cfg := Settings{Enabled: true, Provider: "glm", Endpoint: GLMOrigin, Model: DefaultModel("glm")}
	if s.Configure(policy.Operator(), cfg, "key") == nil {
		t.Fatal("missing charge consent accepted")
	}
	cfg.AllowPaidModels = true
	if s.Configure(policy.Operator(), cfg, "") == nil {
		t.Fatal("missing key accepted")
	}
	if err := s.Configure(policy.Operator(), cfg, "key"); err != nil {
		t.Fatal(err)
	}
	cfg.Endpoint = OpenAIOrigin
	if s.Configure(policy.Operator(), cfg, "key") == nil {
		t.Fatal("foreign origin accepted")
	}
	p := directFixture(t, "glm", func(*http.Request) (*http.Response, error) {
		t.Fatal("undocumented model discovery request")
		return nil, nil
	})
	defer p.Close()
	if _, err := p.Models(context.Background()); err == nil || !strings.Contains(err.Error(), "manually") {
		t.Fatal(err)
	}
}
func TestGLMFailureAccountingAndSecretIsolation(t *testing.T) {
	for _, reason := range []string{"length", "sensitive", "network_error", "tool_calls"} {
		p := directFixture(t, "glm", func(*http.Request) (*http.Response, error) {
			return providerResponse(200, "text/event-stream", chunk("partial", reason)+"data: [DONE]\n\n"), nil
		})
		err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
		p.Close()
		if err == nil {
			t.Fatal(reason)
		}
	}
	p := directFixture(t, "glm", func(*http.Request) (*http.Response, error) {
		return providerResponse(401, "application/json", `{"error":{"message":"private-body explicit-provider-key"}}`), nil
	})
	defer p.Close()
	err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
	if err == nil || strings.Contains(err.Error(), "explicit-provider-key") || strings.Contains(err.Error(), "private-body") {
		t.Fatal(err)
	}
}
