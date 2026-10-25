package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type logFixture struct{ calls int }

func (l *logFixture) Read(context.Context, cluster.LogRequest) (cluster.LogResult, error) {
	l.calls++
	return cluster.LogResult{Text: "password=not-for-the-browser"}, nil
}
func intelligenceServer(endpoint string) *Server {
	store := cluster.New()
	store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": "team", "uid": "app", "resourceVersion": "123"}, "spec": map[string]interface{}{"containers": []interface{}{map[string]interface{}{"name": "app", "image": "app:v1", "env": []interface{}{map[string]interface{}{"name": "PASSWORD", "value": "SPEC-SECRET-SENTINEL"}}}}}, "status": map[string]interface{}{"phase": "Pending"}}})
	registry := &tools.Registry{Store: store, LogsEnabled: true, Logs: &logFixture{}}
	return &Server{Store: store, Tools: registry, Token: strings.Repeat("t", 32), AI: ai.New(registry, []string{endpoint}, strings.Repeat("t", 32))}
}
func call(s *Server, method, path string, data interface{}, authorized bool) *httptest.ResponseRecorder {
	var raw []byte
	if data != nil {
		raw, _ = json.Marshal(data)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if authorized {
		r.Header.Set("Authorization", "Bearer "+s.Token)
	}
	if data != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}
func TestAIHTTPContractAuthenticationConfigEvidenceAndErrors(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-provider-key" {
			t.Error("incorrect provider credential")
		}
		var input struct{ Messages []ai.Message }
		_ = json.NewDecoder(r.Body).Decode(&input)
		raw, _ := json.Marshal(input)
		if strings.Contains(string(raw), "SPEC-SECRET-SENTINEL") {
			t.Error("raw spec reached provider")
		}
		text := `{"tools":["events","related_resources","delete_pod"]}`
		if calls.Add(1) > 1 {
			text = "Pending is observed [E1]. No actions executed."
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"message": map[string]string{"content": text}, "done": true})
	}))
	defer model.Close()
	s := intelligenceServer(model.URL)
	defer s.AI.Close()
	config := map[string]interface{}{"enabled": true, "provider": "ollama", "endpoint": model.URL, "model": "test", "apiKey": "private-provider-key"}
	if w := call(s, "PUT", "/api/v1/ai/config", config, false); w.Code != 401 {
		t.Fatal("anonymous config update allowed")
	}
	w := call(s, "PUT", "/api/v1/ai/config", config, true)
	if w.Code != 200 || strings.Contains(w.Body.String(), "private-provider-key") {
		t.Fatal(w.Code, w.Body.String())
	}
	request := map[string]interface{}{"question": "Why pending?", "target": map[string]string{"kind": "Pod", "namespace": "team", "name": "app"}, "shareContext": false}
	if w = call(s, "POST", "/api/v1/ai/chat", request, true); w.Code != 400 || calls.Load() != 0 {
		t.Fatal("sharing consent bypassed")
	}
	request["shareContext"] = true
	w = call(s, "POST", "/api/v1/ai/chat", request, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "event: evidence") || !strings.Contains(w.Body.String(), "event: done") || strings.Contains(w.Body.String(), "SPEC-SECRET-SENTINEL") {
		t.Fatal(w.Code, w.Body.String())
	}
	if call(s, "POST", "/api/v1/resources", request, true).Code != 405 {
		t.Fatal("Kubernetes write method accepted")
	}
	if call(s, "POST", "/healthz", request, false).Code != 405 {
		t.Fatal("non-GET health endpoint accepted")
	}
}
func TestLogEndpointValidatesBeforeReaderAndDisabledDefault(t *testing.T) {
	s := intelligenceServer("http://127.0.0.1:11434")
	defer s.AI.Close()
	path := "/api/v1/logs?namespace=team&name=app&container=app&lines=100"
	if call(s, "GET", path, nil, false).Code != 401 {
		t.Fatal("anonymous log access allowed")
	}
	if call(s, "GET", path+"0", nil, true).Code != 400 {
		t.Fatal("unbounded log request accepted")
	}
	if s.Tools.Logs.(*logFixture).calls != 0 {
		t.Fatal("invalid request reached log reader")
	}
	w := call(s, "GET", path, nil, true)
	if w.Code != 200 || strings.Contains(w.Body.String(), "not-for-the-browser") {
		t.Fatal("log response was not sanitized")
	}
	s.Tools.LogsEnabled = false
	if call(s, "GET", path, nil, true).Code != 403 {
		t.Fatal("disabled log endpoint remained accessible")
	}
}

func TestProviderFailureIsAnExplicitStreamErrorWithoutCredentialLeak(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":"private-provider-key backend exception"}`))
	}))
	defer model.Close()
	s := intelligenceServer(model.URL)
	defer s.AI.Close()
	config := map[string]interface{}{"enabled": true, "provider": "ollama", "endpoint": model.URL, "model": "test", "apiKey": "private-provider-key"}
	if call(s, "PUT", "/api/v1/ai/config", config, true).Code != 200 {
		t.Fatal("configuration failed")
	}
	input := map[string]interface{}{"question": "Inspect status", "target": map[string]string{"kind": "Pod", "namespace": "team", "name": "app"}, "shareContext": true}
	w := call(s, "POST", "/api/v1/ai/chat", input, true)
	text := w.Body.String()
	if !strings.Contains(text, "event: error") || strings.Contains(text, "event: done") || strings.Contains(text, "private-provider-key") || strings.Contains(text, "backend exception") {
		t.Fatal("unsafe provider failure response", text)
	}
}

func TestOpenRouterConfigurationHTTPContract(t *testing.T) {
	s := intelligenceServer(ai.OpenRouterOrigin)
	defer s.AI.Close()
	input := map[string]interface{}{"enabled": true, "provider": "openrouter", "endpoint": ai.OpenRouterOrigin, "model": "openrouter/free", "apiKey": "private-openrouter-key", "allowPaidModels": false}
	if response := call(s, "PUT", "/api/v1/ai/config", input, false); response.Code != 401 {
		t.Fatal(response.Code, response.Body)
	}
	response := call(s, "PUT", "/api/v1/ai/config", input, true)
	if response.Code != 200 || strings.Contains(response.Body.String(), "private-openrouter-key") {
		t.Fatal(response.Code, response.Body)
	}
	var config ai.ConfigView
	if err := json.Unmarshal(response.Body.Bytes(), &config); err != nil || !config.CredentialConfigured || config.Provider != "openrouter" || config.AllowPaidModels {
		t.Fatal(config, err)
	}
	response = call(s, "GET", "/api/v1/ai/config", nil, true)
	if response.Code != 200 || strings.Contains(response.Body.String(), "private-openrouter-key") {
		t.Fatal(response.Code, response.Body)
	}
	input["model"] = "vendor/paid"
	if response = call(s, "PUT", "/api/v1/ai/config", input, true); response.Code != 400 {
		t.Fatal("paid model accepted", response.Code)
	}
	input["allowPaidModels"] = true
	if response = call(s, "PUT", "/api/v1/ai/config", input, true); response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	if response = call(s, "GET", "/api/v1/ai/models?provider=unknown", nil, true); response.Code != 400 {
		t.Fatal(response.Code, response.Body)
	}
	if response = call(s, "GET", "/api/v1/ai/models?provider=openrouter", nil, false); response.Code != 401 {
		t.Fatal(response.Code, response.Body)
	}
	input["enabled"] = false
	if response = call(s, "PUT", "/api/v1/ai/config", input, true); response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	if s.AI.Config().CredentialConfigured {
		t.Fatal("disabled AI retained credential")
	}
}
