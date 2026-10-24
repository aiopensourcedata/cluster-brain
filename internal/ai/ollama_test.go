package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOllamaAdapterStreamingAndCredentialIsolation(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sdk-key" {
			t.Error("explicit credential missing")
		}
		if r.URL.Path == "/api/tags" {
			_, _ = w.Write([]byte(`{"models":[{"name":"test-model"}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte("{\"message\":{\"content\":\"hello\"},\"done\":false}\n{\"message\":{\"content\":\" world\"},\"done\":true}\n"))
	}))
	defer server.Close()
	p, err := NewOllama(Settings{Endpoint: server.URL, Model: "test-model"}, "sdk-key")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	models, err := p.Models(context.Background())
	if err != nil || len(models) != 1 {
		t.Fatal(models, err)
	}
	text := ""
	if err = p.Stream(context.Background(), Generation{Messages: []Message{{Role: "user", Content: "test"}}, MaxTokens: 10}, func(v string) error { text += v; return nil }); err != nil || text != "hello world" {
		t.Fatal(text, err)
	}
}
func TestOllamaDoesNotFollowRedirectsOrReturnProviderErrorBodies(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	var calls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/api/tags", http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	p, _ := NewOllama(Settings{Endpoint: source.URL}, "private-provider-key")
	defer p.Close()
	_, err := p.Models(context.Background())
	if err == nil || calls.Load() != 0 || strings.Contains(err.Error(), "private-provider-key") {
		t.Fatal("unsafe redirect or error handling", err)
	}
}

func TestOllamaRejectsIncompleteStreams(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"message":{"content":"partial"},"done":false}`))
	}))
	defer server.Close()
	p, _ := NewOllama(Settings{Endpoint: server.URL}, "")
	defer p.Close()
	if err := p.Stream(context.Background(), Generation{MaxTokens: 10}, func(string) error { return nil }); err == nil {
		t.Fatal("incomplete provider stream reported success")
	}
}
