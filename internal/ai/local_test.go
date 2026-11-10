package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func TestLocalProviderUsesBareOriginAndSkipsJSONMode(t *testing.T) {
	var request map[string]any
	p, err := NewDirect(Settings{Provider: "local", Endpoint: "http://127.0.0.1:8000", Model: "qwen3.6-colibri", ContextTokens: 16384}, "")
	if err != nil {
		t.Fatal(err)
	}
	d := p.(*directProvider)
	d.http.Transport = directTransport{base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer local" {
			t.Fatalf("unexpected request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		return providerResponse(200, "text/event-stream", chunk("hello", "stop")+"data: [DONE]\n\n"), nil
	}), origin: "http://127.0.0.1:8000", prefix: "/v1", key: "local", provider: "local"}
	defer p.Close()
	text := ""
	err = p.Stream(context.Background(), Generation{Messages: []Message{{Role: "user", Content: "test"}}, MaxTokens: 32, JSON: true}, func(delta string) error {
		text += delta
		return nil
	})
	if err != nil || text != "hello" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if request["model"] != "qwen3.6-colibri" || request["stream"] != true || request["max_tokens"] != float64(32) {
		t.Fatalf("unexpected request body: %+v", request)
	}
	if _, exists := request["response_format"]; exists {
		t.Fatal("local provider sent unsupported response_format")
	}
}

func TestServiceDeadlineBounds(t *testing.T) {
	s := New(&tools.Registry{}, []string{"http://127.0.0.1:8000"})
	defer s.Close()
	if s.Deadline() != 120*time.Second {
		t.Fatalf("default deadline=%v", s.Deadline())
	}
	s.SetDeadline(10 * time.Second)
	if s.Deadline() != 30*time.Second {
		t.Fatalf("minimum deadline=%v", s.Deadline())
	}
	s.SetDeadline(2 * time.Hour)
	if s.Deadline() != time.Hour {
		t.Fatalf("maximum deadline=%v", s.Deadline())
	}
	s.SetDeadline(10 * time.Minute)
	if s.Deadline() != 10*time.Minute {
		t.Fatalf("configured deadline=%v", s.Deadline())
	}
}

func TestLocalCatalogAndConfiguration(t *testing.T) {
	p, err := NewDirect(Settings{Provider: "local", Endpoint: "http://127.0.0.1:8000", Model: "qwen3.6-colibri", ContextTokens: 16384}, "")
	if err != nil {
		t.Fatal(err)
	}
	d := p.(*directProvider)
	d.http.Transport = directTransport{base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		return providerResponse(200, "application/json", `{"object":"list","data":[{"id":"qwen3.6-colibri"},{"id":"models/other-model"}]}`), nil
	}), origin: "http://127.0.0.1:8000", prefix: "/v1", key: "local", provider: "local"}
	defer p.Close()
	ids, err := p.Models(context.Background())
	if err != nil || len(ids) != 2 || ids[0] != "other-model" && ids[1] != "other-model" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
	if !strings.Contains(strings.Join(ids, ","), "qwen3.6-colibri") {
		t.Fatalf("served model missing: %v", ids)
	}

	s := New(&tools.Registry{}, []string{"http://127.0.0.1:8000"})
	defer s.Close()
	cfg := Settings{Enabled: true, Provider: "local", Model: "qwen3.6-colibri", Endpoint: "http://127.0.0.1:8000", ContextTokens: 16384}
	if err := s.Configure(policy.Operator(), cfg, ""); err != nil {
		t.Fatal(err)
	}
	if s.Config().Settings.Provider != "local" || s.Config().CredentialConfigured {
		t.Fatalf("unexpected local configuration: %+v", s.Config())
	}
}
