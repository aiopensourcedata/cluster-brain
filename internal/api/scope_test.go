package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestRelatedInvestigationScopeConsentAndEvidenceHTTP(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	calls := 0
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request struct{ Messages []ai.Message }
		_ = json.NewDecoder(r.Body).Decode(&request)
		text := `{"tools":["events","health_findings","metrics","delete_pod"]}`
		if calls > 1 {
			raw, _ := json.Marshal(request.Messages)
			if !strings.Contains(string(raw), "Pod/team/app") || strings.Contains(string(raw), "SPEC-SECRET-SENTINEL") {
				t.Error("missing related evidence or secret leaked")
			}
			text = "Related Pod is Pending [E3]. No actions executed."
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"message": map[string]string{"content": text}, "done": true})
	}))
	defer model.Close()
	server := intelligenceServer(model.URL)
	defer server.AI.Close()
	for _, u := range []*unstructured.Unstructured{
		{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": "team", "uid": "deployment"}}},
		{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app-rs", "namespace": "team", "uid": "rs", "ownerReferences": []interface{}{map[string]interface{}{"kind": "Deployment", "name": "app", "uid": "deployment", "apiVersion": "apps/v1"}}}}},
	} {
		kind := "Deployment"
		if u.GetName() == "app-rs" {
			kind = "ReplicaSet"
		}
		server.Store.Upsert(kind, u)
	}
	for _, u := range server.Store.Objects() {
		if u.GetKind() == "Pod" {
			u.SetOwnerReferences([]metav1.OwnerReference{{Kind: "ReplicaSet", APIVersion: "apps/v1", Name: "app-rs", UID: "rs"}})
			server.Store.Upsert("Pod", u)
		}
	}
	path := "/api/v1/ai/scope?kind=Deployment&namespace=team&name=app"
	if response := call(server, "GET", path, nil, false); response.Code != 401 {
		t.Fatal(response.Code)
	}
	response := call(server, "GET", path, nil, true)
	var scope tools.Scope
	if err := json.Unmarshal(response.Body.Bytes(), &scope); err != nil || response.Code != 200 || len(scope.Resources) != 3 || len(scope.Version) != 64 {
		t.Fatal(response.Body, err)
	}
	if strings.Contains(response.Body.String(), "SPEC-SECRET-SENTINEL") {
		t.Fatal("preview leaked raw spec")
	}
	config := map[string]interface{}{"enabled": true, "provider": "ollama", "model": "test", "endpoint": model.URL}
	if response = call(server, "PUT", "/api/v1/ai/config", config, true); response.Code != 200 {
		t.Fatal(response.Body)
	}
	input := ai.Investigation{Question: "Why is this Deployment unhealthy?", Target: tools.Target{Kind: "Deployment", Namespace: "team", Name: "app"}, ShareContext: true, IncludeRelated: true}
	if response = call(server, "POST", "/api/v1/ai/chat", input, true); response.Code != 400 || calls != 0 {
		t.Fatal("missing scope consent accepted", response.Code, calls)
	}
	input.ScopeVersion = strings.Repeat("0", 64)
	if response = call(server, "POST", "/api/v1/ai/chat", input, true); response.Code != 409 || calls != 0 {
		t.Fatal("changed scope accepted", response.Code, calls)
	}
	input.ScopeVersion = scope.Version
	response = call(server, "POST", "/api/v1/ai/chat", input, true)
	body := response.Body.String()
	if response.Code != 200 || !strings.Contains(body, "event: scope") || !strings.Contains(body, "event: done") || !strings.Contains(body, `"kind":"Pod"`) || strings.Contains(body, "event: error") {
		t.Fatal(response.Code, body)
	}
	if calls != 2 {
		t.Fatal("unexpected inference calls", calls)
	}
}
