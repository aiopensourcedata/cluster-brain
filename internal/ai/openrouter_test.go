package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func openRouterFixture(t *testing.T, handler roundTripFunc) *openRouterProvider {
	t.Helper()
	p, err := NewOpenRouter(Settings{Provider: "openrouter", Endpoint: OpenRouterOrigin, Model: "openrouter/free"}, "private-test-key")
	if err != nil {
		t.Fatal(err)
	}
	provider := p.(*openRouterProvider)
	provider.http.Transport = openRouterTransport{base: handler, key: provider.key}
	t.Cleanup(provider.Close)
	return provider
}
func providerResponse(status int, contentType, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(body))}
}
func chunk(content, finish string) string {
	var reason any
	if finish != "" {
		reason = finish
	}
	raw, _ := json.Marshal(map[string]any{"id": "test", "model": "openrouter/free", "created": 1, "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": content}, "finish_reason": reason}}})
	return "data: " + string(raw) + "\n\n"
}
func TestOpenRouterSDKStreamingAndFreeRouting(t *testing.T) {
	calls := 0
	p := openRouterFixture(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != OpenRouterOrigin+"/api/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer private-test-key" {
			t.Fatal("incorrect SDK destination or credential")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		routing := body["provider"].(map[string]any)
		prices := routing["max_price"].(map[string]any)
		if routing["data_collection"] != "deny" || prices["prompt"] != "0" || prices["completion"] != "0" || prices["request"] != "0" {
			t.Fatalf("unsafe routing: %v", routing)
		}
		if body["model"] != "openrouter/free" || body["stream"] != true || body["max_tokens"] != float64(128) || body["response_format"].(map[string]any)["type"] != "json_object" {
			t.Fatalf("incorrect generation: %v", body)
		}
		return providerResponse(200, "text/event-stream", ": keepalive\n\n"+chunk("hello ", "")+chunk("world", "stop")+"data: [DONE]\n\n"), nil
	})
	text := ""
	err := p.Stream(context.Background(), Generation{Messages: []Message{{Role: "system", Content: "test"}, {Role: "user", Content: "question"}}, MaxTokens: 128, JSON: true}, func(v string) error { text += v; return nil })
	if err != nil || text != "hello world" || calls != 1 {
		t.Fatal(text, calls, err)
	}
}
func TestOpenRouterErrorsAreSafeAndNotRetried(t *testing.T) {
	for _, code := range []int{401, 402, 429, 500, 307} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			calls := 0
			p := openRouterFixture(t, func(r *http.Request) (*http.Response, error) {
				calls++
				resp := providerResponse(code, "application/json", `{"error":{"message":"private-test-key"}}`)
				resp.Header.Set("Location", "https://attacker.invalid/")
				return resp, nil
			})
			err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
			if err == nil || strings.Contains(err.Error(), "private-test-key") || calls != 1 {
				t.Fatal(calls, err)
			}
		})
	}
}
func TestOpenRouterIncompleteAndErrorStreams(t *testing.T) {
	for name, body := range map[string]string{
		"incomplete":   chunk("partial", ""),
		"midstream":    chunk("partial", "") + `data: {"error":{"code":429,"message":"private-test-key"},"choices":[]}` + "\n\n",
		"finish error": chunk("partial", "error"),
		"token limit":  chunk("partial", "length"),
		"malformed":    "data: invalid\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := openRouterFixture(t, func(*http.Request) (*http.Response, error) {
				return providerResponse(200, "text/event-stream", body), nil
			})
			err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
			if err == nil || strings.Contains(err.Error(), "private-test-key") {
				t.Fatal(err)
			}
		})
	}
}
func TestOpenRouterFinishReasonsMapToFailureCodes(t *testing.T) {
	for name, tc := range map[string]struct {
		body, code string
	}{
		"length":     {chunk("partial", "length"), "response_token_limit"},
		"incomplete": {chunk("partial", ""), "response_incomplete"},
		"filter":     {chunk("partial", "content_filter"), "response_filtered"},
	} {
		t.Run(name, func(t *testing.T) {
			p := openRouterFixture(t, func(*http.Request) (*http.Response, error) {
				return providerResponse(200, "text/event-stream", tc.body), nil
			})
			err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
			if code, _ := describeFailure(err); code != tc.code {
				t.Fatalf("got failure code %q, want %q (err=%v)", code, tc.code, err)
			}
		})
	}
}

func TestOpenRouterCatalogFreeFirstAndNoCredential(t *testing.T) {
	p := openRouterFixture(t, func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.URL.Path != "/api/v1/models" {
			t.Fatal("catalog credential leak")
		}
		return providerResponse(200, "application/json", `{"data":[
   {"id":"paid/model","name":"Paid","architecture":{"output_modalities":["text"]},"pricing":{"prompt":"0.001","completion":"0.001","overrides":[{"min_prompt_tokens":1000,"prompt":"0.002"}]}},
   {"id":"audio:free","architecture":{"output_modalities":["audio"]},"pricing":{"prompt":"0","completion":"0"}},
   {"id":"openrouter/free","name":"Free router","context_length":200000,"architecture":{"output_modalities":["text"]},"pricing":{"prompt":"0","completion":"0","request":"0.0"}},
   {"id":"vendor/model:free","architecture":{"output_modalities":["text"]},"pricing":{"prompt":"0","completion":"0"}},
   {"id":"misleading:free","architecture":{"output_modalities":["text"]},"pricing":{"prompt":"0","completion":"0","request":"1"}}
  ]}`), nil
	})
	models, err := p.Catalog(context.Background())
	if err != nil || len(models) != 4 || models[0].ID != "openrouter/free" || !models[0].Free || models[0].ContextLength != 200000 || !models[1].Free || models[2].Free || models[3].Free {
		t.Fatal(models, err)
	}
}
func TestOpenRouterTransportRestrictsDestinations(t *testing.T) {
	calls := 0
	transport := openRouterTransport{base: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return providerResponse(200, "application/json", "{}"), nil
	}), key: "private-test-key"}
	for _, url := range []string{"https://attacker.invalid/api/v1/chat/completions", OpenRouterOrigin + "/api/v1/keys", OpenRouterOrigin + "/api/v1/models?redirect=1", "http://openrouter.ai/api/v1/models"} {
		req, _ := http.NewRequest("GET", url, nil)
		if _, err := transport.RoundTrip(req); err == nil {
			t.Fatal("unsafe URL allowed", url)
		}
	}
	if calls != 0 {
		t.Fatal("blocked request sent")
	}
}
func TestOpenRouterCancellationAndCallbackErrors(t *testing.T) {
	p := openRouterFixture(t, func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := p.Stream(ctx, Generation{MaxTokens: 128}, func(string) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	p = openRouterFixture(t, func(*http.Request) (*http.Response, error) {
		return providerResponse(200, "text/event-stream", chunk("text", "stop")), nil
	})
	sentinel := errors.New("output limit")
	if err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
}
func TestOpenRouterConfigurationAndCredentialIsolation(t *testing.T) {
	s := New(&tools.Registry{}, nil)
	defer s.Close()
	cfg := Settings{Enabled: true, Provider: "openrouter", Endpoint: OpenRouterOrigin, Model: "openrouter/free"}
	if err := s.Configure(policy.Principal{}, cfg, "key"); err == nil {
		t.Fatal("configuration lacks authorization")
	}
	if err := s.Configure(policy.Operator(), cfg, ""); err == nil {
		t.Fatal("missing key accepted")
	}
	if err := s.Configure(policy.Operator(), cfg, "private-test-key"); err != nil {
		t.Fatal(err)
	}
	if err := s.Configure(policy.Operator(), cfg, ""); err != nil {
		t.Fatal("key not preserved", err)
	}
	view, _ := json.Marshal(s.Config())
	if strings.Contains(string(view), "private-test-key") {
		t.Fatal("key leaked")
	}
	cfg.Model = "vendor/paid"
	if err := s.Configure(policy.Operator(), cfg, ""); err == nil {
		t.Fatal("paid model accepted without opt-in")
	}
	cfg.AllowPaidModels = true
	if err := s.Configure(policy.Operator(), cfg, ""); err != nil {
		t.Fatal(err)
	}
	cfg.Provider = "ollama"
	cfg.Endpoint = "http://127.0.0.1:11434"
	cfg.Model = "local"
	if err := s.Configure(policy.Operator(), cfg, ""); err != nil {
		t.Fatal(err)
	}
	if s.Config().CredentialConfigured {
		t.Fatal("OpenRouter key carried over to Ollama")
	}
	cfg.Provider = "openrouter"
	cfg.Endpoint = OpenRouterOrigin
	if err := s.Configure(policy.Operator(), cfg, ""); err == nil {
		t.Fatal("Ollama credentials reused for OpenRouter")
	}
	blocked := New(&tools.Registry{}, []string{"http://127.0.0.1:11434"})
	defer blocked.Close()
	if err := blocked.Configure(policy.Operator(), cfg, "key"); err == nil {
		t.Fatal("allowlist bypassed")
	}
	if _, err := blocked.Catalog(context.Background(), policy.Operator(), "openrouter"); err == nil {
		t.Fatal("catalog bypassed allowlist")
	}
	s.Disable()
	if _, err := s.Catalog(context.Background(), policy.Operator(), "openrouter"); err == nil {
		t.Fatal("disabled AI accessed catalog")
	}
}

// This opt-in test only calls the public catalog; it never runs inference.
func TestOpenRouterLiveCatalog(t *testing.T) {
	if os.Getenv("CB_TEST_OPENROUTER_CATALOG") != "1" {
		t.Skip("set CB_TEST_OPENROUTER_CATALOG=1 for public catalog access")
	}
	provider, err := NewOpenRouter(Settings{Provider: "openrouter", Endpoint: OpenRouterOrigin}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	models, err := provider.(*openRouterProvider).Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	free := 0
	router := false
	for _, model := range models {
		if model.Free {
			free++
		}
		router = router || (model.ID == "openrouter/free" && model.Free)
	}
	if !router || free == 0 {
		t.Fatal("free router missing from live catalog")
	}
	t.Logf("public catalog: %d text models, %d free variants/router", len(models), free)
}
