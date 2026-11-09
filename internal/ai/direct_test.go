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

func directFixture(t *testing.T, provider string, handler roundTripFunc) *directProvider {
	t.Helper()
	p, err := NewDirect(Settings{Provider: provider, Endpoint: DefaultEndpoint(provider), Model: DefaultModel(provider), AllowPaidModels: true}, "explicit-provider-key")
	if err != nil {
		t.Fatal(err)
	}
	d := p.(*directProvider)
	prefix := directPrefix(provider)
	d.http.Transport = directTransport{base: handler, origin: DefaultEndpoint(provider), prefix: prefix, key: "explicit-provider-key", provider: provider}
	t.Cleanup(d.Close)
	return d
}

func TestDirectSDKStreamsAndIsolatesCredentials(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "ambient-key")
	t.Setenv("OPENAI_ADMIN_KEY", "ambient-admin")
	t.Setenv("OPENAI_BASE_URL", "https://attacker.invalid/")
	t.Setenv("OPENAI_ORG_ID", "ambient-org")
	t.Setenv("OPENAI_PROJECT_ID", "ambient-project")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Ambient: ambient-secret\nAuthorization: Bearer ambient-header")
	for _, provider := range []string{"openai", "deepseek"} {
		t.Run(provider, func(t *testing.T) {
			calls := 0
			p := directFixture(t, provider, func(r *http.Request) (*http.Response, error) {
				calls++
				prefix := ""
				if provider == "openai" {
					prefix = "/v1"
				}
				if r.URL.String() != DefaultEndpoint(provider)+prefix+"/chat/completions" || r.Header.Get("Authorization") != "Bearer explicit-provider-key" {
					t.Fatal("wrong origin/path/key", r.URL)
				}
				headers, _ := json.Marshal(r.Header)
				if strings.Contains(string(headers), "ambient") {
					t.Fatal("ambient credential/header escaped", string(headers))
				}
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Fatal("invalid request")
				}
				if body["model"] != DefaultModel(provider) || body["stream"] != true || body["response_format"].(map[string]any)["type"] != "json_object" {
					t.Fatal(body)
				}
				if _, exists := body["tools"]; exists {
					t.Fatal("model tools enabled")
				}
				if _, exists := body["temperature"]; exists {
					t.Fatal("unsupported temperature set")
				}
				if provider == "openai" {
					if body["max_completion_tokens"] != float64(128) || body["max_tokens"] != nil || body["store"] != false || body["reasoning_effort"] != "none" {
						t.Fatal(body)
					}
				} else if body["max_tokens"] != float64(128) || body["max_completion_tokens"] != nil || body["thinking"].(map[string]any)["type"] != "disabled" || body["store"] != nil {
					t.Fatal(body)
				}
				return providerResponse(200, "text/event-stream", chunk("hello ", "")+chunk("world", "stop")+"data: [DONE]\n\n"), nil
			})
			text := ""
			err := p.Stream(context.Background(), Generation{Messages: []Message{{Role: "system", Content: "JSON"}, {Role: "user", Content: "test"}}, MaxTokens: 128, JSON: true}, func(delta string) error { text += delta; return nil })
			if err != nil || text != "hello world" || calls != 1 {
				t.Fatal(text, err, calls)
			}
		})
	}
}

func TestDirectHTTPFailuresAreSafeAndNeverRetried(t *testing.T) {
	for _, provider := range []string{"openai", "deepseek"} {
		for _, code := range []int{400, 401, 402, 403, 404, 422, 429, 500, 307} {
			t.Run(provider+http.StatusText(code), func(t *testing.T) {
				calls := 0
				p := directFixture(t, provider, func(*http.Request) (*http.Response, error) {
					calls++
					r := providerResponse(code, "application/json", `{"error":{"message":"explicit-provider-key private-body"}}`)
					r.Header.Set("Location", "https://attacker.invalid/")
					return r, nil
				})
				err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
				if err == nil || calls != 1 || strings.Contains(err.Error(), "explicit-provider-key") || strings.Contains(err.Error(), "private-body") {
					t.Fatal(calls, err)
				}
			})
		}
	}
}

func TestDirectRejectsIncompleteUnsafeAndOversizedStreams(t *testing.T) {
	for _, provider := range []string{"openai", "deepseek"} {
		for name, body := range map[string]string{
			"missing finish":  chunk("partial", ""),
			"length":          chunk("partial", "length"),
			"refused":         `data: {"choices":[{"index":0,"delta":{"refusal":"private-refusal"},"finish_reason":"stop"}]}` + "\n\n",
			"tool":            `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"exec"}}]},"finish_reason":"stop"}]}` + "\n\n",
			"function":        `data: {"choices":[{"index":0,"delta":{"function_call":{"name":"exec"}},"finish_reason":"stop"}]}` + "\n\n",
			"midstream error": `data: {"error":{"message":"private-body","type":"server_error","code":"server_error"}}` + "\n\n",
			"malformed":       "data: invalid\n\n",
			"oversized":       "data: " + strings.Repeat("x", 513<<10) + "\n\n",
		} {
			t.Run(provider+name, func(t *testing.T) {
				p := directFixture(t, provider, func(*http.Request) (*http.Response, error) {
					return providerResponse(200, "text/event-stream", body), nil
				})
				err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil })
				if err == nil || strings.Contains(err.Error(), "private-body") || strings.Contains(err.Error(), "private-refusal") {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestDirectCancellationAndCallbackFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	p := directFixture(t, "deepseek", func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	if err := p.Stream(ctx, Generation{MaxTokens: 128}, func(string) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	p = directFixture(t, "openai", func(*http.Request) (*http.Response, error) {
		return providerResponse(200, "text/event-stream", chunk("text", "stop")), nil
	})
	want := errors.New("caller stopped")
	if err := p.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return want }); !errors.Is(err, want) {
		t.Fatal(err)
	}
}

func TestDirectCatalogAndTransportBounds(t *testing.T) {
	for _, provider := range []string{"openai", "deepseek"} {
		calls := 0
		p := directFixture(t, provider, func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/models") || r.Header.Get("Authorization") != "Bearer explicit-provider-key" {
				t.Fatal(r)
			}
			return providerResponse(200, "application/json", `{"object":"list","data":[{"id":"gpt-5.4-mini"},{"id":"gpt-image-1"},{"id":"gpt-audio"},{"id":"text-embedding-3-small"},{"id":"deepseek-flash"}]}`), nil
		})
		ids, err := p.Models(context.Background())
		if err != nil || len(ids) != 1 || calls != 1 || ids[0] != DefaultModel(provider) {
			t.Fatal(ids, err)
		}
	}
	called := false
	tpt := directTransport{origin: OpenAIOrigin, prefix: "/v1", key: "key", base: roundTripFunc(func(*http.Request) (*http.Response, error) { called = true; return nil, nil })}
	for _, target := range []string{DeepSeekOrigin + "/v1/models", OpenAIOrigin + "/v1/files", OpenAIOrigin + "/v1/models?x=1", OpenAIOrigin + "/v1/models?", "https://user@api.openai.com/v1/models"} {
		r, _ := http.NewRequest("GET", target, nil)
		if _, err := tpt.RoundTrip(r); err == nil || called {
			t.Fatal("unsafe request passed", target)
		}
	}
}

func TestDirectGeminiCatalogNormalizesModelPrefix(t *testing.T) {
	p := directFixture(t, "gemini", func(r *http.Request) (*http.Response, error) {
		return providerResponse(200, "application/json", `{"object":"list","data":[{"id":"models/gemini-3.8-flash"},{"id":"models/text-embedding-004"}]}`), nil
	})
	ids, err := p.Models(context.Background())
	if err != nil || len(ids) != 1 || ids[0] != "gemini-3.8-flash" {
		t.Fatalf("Gemini catalog prefix was not normalized: %v %v", ids, err)
	}
}

func TestDirectConfigurationPolicyAndCredentialSwitching(t *testing.T) {
	s := New(&tools.Registry{}, nil)
	defer s.Close()
	for _, provider := range []string{"openai", "deepseek"} {
		cfg := Settings{Enabled: true, Provider: provider, Endpoint: DefaultEndpoint(provider), Model: DefaultModel(provider)}
		if err := s.Configure(policy.Operator(), cfg, "key"); err == nil {
			t.Fatal("missing paid consent accepted")
		}
		cfg.AllowPaidModels = true
		if err := s.Configure(policy.Operator(), cfg, ""); err == nil {
			t.Fatal("missing key accepted or previous provider key reused")
		}
		if err := s.Configure(policy.Operator(), cfg, "key-"+provider); err != nil {
			t.Fatal(err)
		}
		if err := s.Configure(policy.Operator(), cfg, ""); err != nil {
			t.Fatal("same-provider key not retained", err)
		}
		view, _ := json.Marshal(s.Config())
		if strings.Contains(string(view), "key-"+provider) || !s.Config().CredentialConfigured {
			t.Fatal(string(view))
		}
		bad := cfg
		bad.Endpoint = "http://127.0.0.1:11434"
		if err := s.Configure(policy.Operator(), bad, "key"); err == nil {
			t.Fatal("noncanonical cloud origin accepted")
		}
		if _, err := s.Catalog(context.Background(), policy.Operator(), "ollama"); err == nil {
			t.Fatal("unsaved provider used old credentials")
		}
	}
	s.Disable()
	if s.Config().CredentialConfigured || s.Config().Enabled {
		t.Fatal("disable retained credential")
	}
}

type reflectedCatalog struct{ snapshotProvider }

func (*reflectedCatalog) Catalog(context.Context) ([]Model, error) {
	items := []Model{{ID: "gpt-catalog-private-key", Name: "reflected"}, {ID: "gpt-valid", Name: "catalog-private-key"}}
	for i := 0; i < 150; i++ {
		items = append(items, Model{ID: "gpt-model", Name: "Model"})
	}
	return items, nil
}

func TestCatalogRedactsReflectedKeysAndHonorsAdministratorAllowlist(t *testing.T) {
	s := New(&tools.Registry{}, nil)
	defer s.Close()
	cfg := Settings{Enabled: true, Provider: "openai", Endpoint: OpenAIOrigin, Model: DefaultModel("openai"), AllowPaidModels: true}
	if err := s.Configure(policy.Operator(), cfg, "catalog-private-key"); err != nil {
		t.Fatal(err)
	}
	s.factory = func(Settings, string) (Provider, error) { return &reflectedCatalog{}, nil }
	items, err := s.Catalog(context.Background(), policy.Operator(), "openai")
	encoded, _ := json.Marshal(items)
	if err != nil || len(items) != 100 || strings.Contains(string(encoded), "catalog-private-key") || items[0].Name != "[REDACTED]" {
		t.Fatal(string(encoded), err)
	}
	restricted := New(&tools.Registry{}, []string{"http://127.0.0.1:11434"})
	defer restricted.Close()
	if err := restricted.Configure(policy.Operator(), cfg, "key"); err == nil {
		t.Fatal("explicit allowlist bypassed")
	}
}

func TestDirectInvestigationsAndSnapshotUseExistingEvidenceValidation(t *testing.T) {
	for _, provider := range []string{"openai", "deepseek"} {
		t.Run(provider, func(t *testing.T) {
			base, _ := testService(t)
			defer base.Close()
			s := New(base.registry, nil)
			defer s.Close()
			cfg := Settings{Enabled: true, Provider: provider, Model: DefaultModel(provider), Endpoint: DefaultEndpoint(provider), AllowPaidModels: true, ContextTokens: 16384}
			if err := s.Configure(policy.Operator(), cfg, "explicit-provider-key"); err != nil {
				t.Fatal(err)
			}
			calls := 0
			p := directFixture(t, provider, func(r *http.Request) (*http.Response, error) {
				calls++
				text := `{"tools":["events"]}`
				if calls > 1 {
					text = snapshotAnswer()
				}
				return providerResponse(200, "text/event-stream", chunk(text, "stop")+"data: [DONE]\n\n"), nil
			})
			s.factory = func(Settings, string) (Provider, error) { return p, nil }
			r := request()
			r.ResponseFormat = StructuredResponse
			gotDiagnosis := false
			if err := s.Investigate(context.Background(), policy.Operator(), r, func(event string, value any) error {
				if event == "diagnosis" {
					gotDiagnosis = true
				}
				return nil
			}); err != nil || !gotDiagnosis || calls != 2 {
				t.Fatal(err, gotDiagnosis, calls)
			}
			// Same adapter supports saved snapshots with a single interpretation
			// call. No controller or Kubernetes credential enters this path.
			result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), cfg, "explicit-provider-key", true, s.factory, SnapshotOptions{})
			if err != nil || result.Diagnosis == nil || result.Outcome != "complete" || result.Provider != provider || calls != 3 {
				t.Fatal(result, err, calls)
			}
		})
	}
}
