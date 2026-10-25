package api

import (
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
)

func TestRetrievalParametersRejectInvalidRequestsBeforeStreaming(t *testing.T) {
	s := intelligenceServer("http://127.0.0.1:1")
	defer s.AI.Close()
	if err := s.AI.Configure(policy.Operator(), ai.Settings{Enabled: true, Provider: "ollama", Model: "test", Endpoint: "http://127.0.0.1:1"}, ""); err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct {
		name  string
		value any
	}{
		{"retrievalStrategy", "shell"}, {"maxToolCalls", 24}, {"maxToolCalls", -1}, {"evidenceBudgetBytes", 511}, {"evidenceBudgetBytes", 32769},
		{"responseFormat", "unsupported"},
	} {
		input := map[string]any{"question": "Why pending?", "target": map[string]string{"kind": "Pod", "namespace": "team", "name": "app"}, "shareContext": true, field.name: field.value}
		response := call(s, "POST", "/api/v1/ai/chat", input, true)
		if response.Code != 400 || response.Header().Get("Content-Type") == "text/event-stream" {
			t.Fatal("invalid retrieval options reached streaming", field, response.Code, response.Body.String())
		}
		if response := call(s, "POST", "/api/v1/ai/chat", input, false); response.Code != 401 {
			t.Fatal("retrieval bypassed authentication", response.Code)
		}
	}
}
