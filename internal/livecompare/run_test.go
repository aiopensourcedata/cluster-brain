package livecompare

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestOrderIsReproducibleAndContainsAllConditions(t *testing.T) {
	a, _ := json.Marshal(Order(42))
	b, _ := json.Marshal(Order(42))
	if string(a) != string(b) || len(Order(42)) != 3 {
		t.Fatal("unstable order")
	}
	seen := map[ai.EvaluationCondition]bool{}
	for _, v := range Order(42) {
		seen[v] = true
	}
	if len(seen) != 3 {
		t.Fatal("repeated condition")
	}
}
func TestMatchedRunnerRetainsOutcomesAndFlagsDrift(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	store := cluster.New()
	store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": "team", "uid": "u", "resourceVersion": "1"}, "status": map[string]interface{}{"phase": "Pending"}}})
	modelCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []ai.Message           `json:"messages"`
			Options  map[string]interface{} `json:"options"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid SDK request")
		}
		raw, _ := json.Marshal(body.Messages)
		if strings.Contains(string(raw), "WITHHELD-FAULT") || strings.Contains(string(raw), "WITHHELD-APP") {
			t.Error("labels leaked into model context")
		}
		modelCalls++
		output := `{"schemaVersion":"cluster-brain/diagnosis/v1","disposition":"assessment","observations":[{"id":"O1","text":"Pending","evidenceIds":["E1"]}],"possibleCauses":[],"uncertainty":["limited"],"nextChecks":[]}`
		if body.Options["num_predict"] == float64(128) {
			output = `{"tools":["resource_status","events"]}`
		}
		u, _ := store.Get("Pod", "team", "app")
		u.SetResourceVersion(fmt.Sprint(modelCalls + 1))
		store.Upsert("Pod", u)
		w.Header().Set("Content-Type", "application/x-ndjson")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"message": map[string]string{"content": output}, "done": true})
	}))
	defer server.Close()
	registry := &tools.Registry{Store: store}
	service := ai.New(registry, []string{server.URL})
	defer service.Close()
	if err := service.Configure(policy.Operator(), ai.Settings{Enabled: true, Provider: "ollama", Endpoint: server.URL, Model: "test", ContextTokens: 16384}, ""); err != nil {
		t.Fatal(err)
	}
	c := Case{ID: "case-1", IncidentGroup: "incident-1", Application: "WITHHELD-APP", FaultFamily: "WITHHELD-FAULT", Split: "held-out", Target: tools.Target{Kind: "Pod", Namespace: "team", Name: "app"}, ExpectedUID: "u", Question: "Assess the resource", MaxToolCalls: 4, EvidenceBudgetBytes: 8192}
	results := []Result{}
	// The SDK performs real HTTP streaming against a synthetic test server.
	err := (Runner{Service: service, Registry: registry}).Run(context.Background(), c, 42, func(r Result) error { results = append(results, r); return nil })
	if err != nil || len(results) != 3 || modelCalls != 3 {
		t.Fatal(err, len(results), modelCalls)
	}
	drift := 0
	for _, r := range results {
		if r.StateDrift {
			drift++
		}
		if r.BeforeSHA256 == "" || r.AfterSHA256 == "" {
			t.Fatal("missing state provenance")
		}
	}
	if drift == 0 {
		t.Fatal("mutating incident state not flagged")
	}
	c.ExpectedUID = "recreated"
	if (Runner{Service: service, Registry: registry}).Run(context.Background(), c, 42, func(Result) error { return nil }) == nil {
		t.Fatal("recreated root accepted")
	}
}
