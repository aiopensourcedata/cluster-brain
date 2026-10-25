package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func TestStructuredAnswerThroughOfficialSDKAndAuthenticatedStream(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	for _, mode := range []string{"assessment", "abstained", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input map[string]any
				_ = json.NewDecoder(r.Body).Decode(&input)
				if input["format"] != "json" {
					t.Error("JSON generation was not requested")
				}
				if r.Header.Get("Authorization") != "Bearer private-provider-key" {
					t.Error("incorrect server-side credential")
				}
				text := `{"tools":["events"]}`
				if calls.Add(1) > 1 {
					a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: mode, Observations: []diagnosis.Observation{{ID: "O1", Text: "Pod is Pending private-provider-key", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"Cause unknown"}, NextChecks: []diagnosis.NextCheck{}}
					if mode == "abstained" {
						a.Observations = []diagnosis.Observation{}
						a.AbstentionReason = "Insufficient evidence to identify a cause"
					}
					raw, _ := json.Marshal(a)
					text = string(raw)
					if mode == "malformed" {
						text = "private-untrusted-output"
					}
				}
				for i, part := range []string{text[:len(text)/2], text[len(text)/2:]} {
					_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": part}, "done": i == 1})
				}
			}))
			defer model.Close()
			s := intelligenceServer(model.URL)
			defer s.AI.Close()
			if response := call(s, "PUT", "/api/v1/ai/config", map[string]any{"enabled": true, "provider": "ollama", "endpoint": model.URL, "model": "test", "apiKey": "private-provider-key"}, true); response.Code != 200 {
				t.Fatal(response.Code, response.Body.String())
			}
			input := ai.Investigation{Question: "Why pending?", Target: tools.Target{Kind: "Pod", Namespace: "team", Name: "app"}, ShareContext: true, ResponseFormat: ai.StructuredResponse}
			if response := call(s, "POST", "/api/v1/ai/chat", input, false); response.Code != 401 {
				t.Fatal("anonymous structured investigation allowed")
			}
			response := call(s, "POST", "/api/v1/ai/chat", input, true)
			body := response.Body.String()
			if response.Code != 200 || calls.Load() != 2 || strings.Contains(body, "private-provider-key") || strings.Contains(body, "private-untrusted-output") {
				t.Fatal(response.Code, calls.Load(), body)
			}
			b, err := evidence.Capture(strings.NewReader(body))
			if err != nil || b.Retrieval == nil || len(b.Evidence) == 0 {
				t.Fatal(b, err)
			}
			if mode == "malformed" {
				if b.Outcome != "failed" || b.Diagnosis != nil || b.Answer != "" || strings.Contains(body, "event: done") {
					t.Fatal("malformed answer escaped rejection", b)
				}
			} else if b.Outcome != "complete" || b.Diagnosis == nil || b.Diagnosis.Disposition != mode || len(b.Warnings) == 0 {
				t.Fatal(b)
			}
		})
	}
}
