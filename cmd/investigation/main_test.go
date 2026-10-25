package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/api"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func inputs(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	request, token, output := filepath.Join(dir, "request.json"), filepath.Join(dir, "token"), filepath.Join(dir, "bundle.json")
	if err := os.WriteFile(request, []byte(`{"question":"Why pending?","target":{"kind":"Pod","namespace":"team","name":"app"},"shareContext":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte(strings.Repeat("t", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	return request, token, output
}

// Exercise CLI -> authenticated API -> official Ollama SDK -> controlled model
// endpoint -> real registry -> stream capture -> offline inspection. No live
// cluster or model is required; diagnostic accuracy is checked separately.
func TestCaptureAndInspectAcrossAPI(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	for _, tc := range []struct {
		name       string
		fail       bool
		strategy   string
		structured bool
	}{{"success", false, ai.StatusFirst, false}, {"priority", false, ai.Priority, false}, {"provider failure", true, ai.StatusFirst, false}, {"structured", false, ai.StatusFirst, true}} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.fail {
					http.Error(w, "unavailable", 503)
					return
				}
				text := `{"tools":["events"]}`
				if calls.Add(1) > 1 {
					text = "Pending [E1]. token=secret-response\n"
					if tc.structured {
						a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Pod is Pending provider-private", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"Cause unknown"}, NextChecks: []diagnosis.NextCheck{}}
						raw, _ := json.Marshal(a)
						text = string(raw)
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": text}, "done": true})
			}))
			defer model.Close()
			store := cluster.New()
			store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"namespace": "team", "name": "app", "uid": "uid-app", "resourceVersion": "opaque-123"}, "status": map[string]any{"phase": "Pending"}}})
			registry := &tools.Registry{Store: store}
			service := ai.New(registry, []string{model.URL}, strings.Repeat("t", 32))
			defer service.Close()
			if err := service.Configure(policy.Operator(), ai.Settings{Enabled: true, Provider: "ollama", Model: "fixed-test", Endpoint: model.URL}, "provider-private"); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer((&api.Server{Store: store, Tools: registry, AI: service, Token: strings.Repeat("t", 32)}).Handler())
			defer server.Close()
			request, token, output := inputs(t)
			if tc.strategy == ai.Priority || tc.structured {
				raw, _ := os.ReadFile(request)
				var input map[string]any
				_ = json.Unmarshal(raw, &input)
				if tc.strategy == ai.Priority {
					input["retrievalStrategy"], input["maxToolCalls"], input["evidenceBudgetBytes"] = tc.strategy, 1, 2048
				}
				if tc.structured {
					input["responseFormat"] = ai.StructuredResponse
				}
				raw, _ = json.Marshal(input)
				if err := os.WriteFile(request, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			var stdout bytes.Buffer
			err := run(context.Background(), []string{"capture", "-url", server.URL, "-request", request, "-token-file", token, "-out", output}, &stdout)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected capture result: %v", err)
			}
			raw, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{strings.Repeat("t", 32), "provider-private", "secret-response", "Why pending?"} {
				if bytes.Contains(raw, []byte(secret)) {
					t.Fatalf("export leaked %s", secret)
				}
			}
			b, err := evidence.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			if len(b.Evidence) == 0 || b.Evidence[0].UID != "uid-app" || b.Evidence[0].Source != "kubernetes-informer-cache" || b.Run.ModelRequested != "fixed-test" {
				t.Fatal(b)
			}
			if b.Retrieval == nil || b.Retrieval.Strategy != tc.strategy || b.Run.RetrievalStrategy != tc.strategy || len(b.Retrieval.Records) == 0 {
				t.Fatal("missing collection trace", b)
			}
			if tc.structured && (b.Diagnosis == nil || b.Answer != b.Diagnosis.Render()) {
				t.Fatal("structured export lost its validated answer", b)
			}
			if tc.strategy == ai.Priority && (b.Retrieval.AttemptedCalls != 1 || b.Retrieval.MaxToolCalls != 1 || b.Retrieval.ByteBudget != 2048) {
				t.Fatal("request bounds were not honored", b.Retrieval)
			}
			info, _ := os.Stat(output)
			if info.Mode().Perm() != 0600 {
				t.Fatal("export is not private", info.Mode())
			}
			stdout.Reset()
			if err := run(context.Background(), []string{"inspect", "-in", output}, &stdout); err != nil {
				t.Fatal(err)
			}
			var report evidence.Inspection
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || report.EvidenceCount != len(b.Evidence) || report.Retrieval == nil {
				t.Fatal(err, stdout.String())
			}
			if tc.structured && (report.Diagnosis == nil || report.Diagnosis.Observations != 1) {
				t.Fatal("missing structured inspection summary", report)
			}
			stdout.Reset()
			if err := run(context.Background(), []string{"inspect", "-in", output, "-max-age", "1s", "-at", b.FinishedAt.Add(time.Hour).Format(time.RFC3339Nano)}, &stdout); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || report.Assessment.Items[0].CollectionState != "stale" {
				t.Fatal(err, stdout.String())
			}
			for _, extra := range [][]string{{"-max-age", "0s"}, {"-at", "invalid"}, {"-at", b.Run.StartedAt.Add(-time.Hour).Format(time.RFC3339Nano)}} {
				if err := run(context.Background(), append([]string{"inspect", "-in", output}, extra...), &stdout); err == nil {
					t.Fatal("invalid assessment flags accepted", extra)
				}
			}
			before := calls.Load()
			if err := capture(context.Background(), server.URL, request, token, output, &stdout); err == nil {
				t.Fatal("overwrote bundle")
			}
			if calls.Load() != before {
				t.Fatal("contacted model for an existing output")
			}
		})
	}
}

func TestCaptureTransportFailuresLeaveNoBundle(t *testing.T) {
	for _, mode := range []string{"unauthorized", "incomplete", "redirect", "wrong content type"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "unauthorized":
					http.Error(w, "private API error", 401)
				case "redirect":
					http.Redirect(w, r, "http://127.0.0.1:1/stolen", 302)
				case "wrong content type":
					_, _ = w.Write([]byte("not a stream"))
				case "incomplete":
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("event: progress\ndata: {}\n\n"))
				}
			}))
			defer server.Close()
			request, token, output := inputs(t)
			err := capture(context.Background(), server.URL, request, token, output, &bytes.Buffer{})
			if err == nil || strings.Contains(err.Error(), "private API error") {
				t.Fatal(err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatal("failed capture left output", err)
			}
		})
	}
}

func TestCaptureRejectsUnsafeOriginAndMissingConsentBeforeNetwork(t *testing.T) {
	request, token, output := inputs(t)
	for _, origin := range []string{"http://example.com", "ftp://localhost", "http://user:pass@localhost", "http://localhost?token=private"} {
		if err := capture(context.Background(), origin, request, token, output, &bytes.Buffer{}); err == nil {
			t.Fatal("unsafe origin accepted")
		}
	}
	if err := os.WriteFile(request, []byte(`{"question":"why","target":{"kind":"Pod","namespace":"team","name":"app"},"shareContext":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := capture(context.Background(), "http://127.0.0.1:1", request, token, output, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "consent") {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("invalid request created output")
	}
}

func TestCredentialGuardHandlesEscapedJSONAndNestedKeys(t *testing.T) {
	credential := strings.Repeat("s", 32) + "<quoted>\""
	for _, value := range []any{
		map[string]any{"answer": "prefix " + credential},
		map[string]any{"nested": []any{map[string]any{credential: "value"}}},
	} {
		raw, _ := json.Marshal(value)
		if !containsCredential(raw, credential) {
			t.Fatal("escaped credential was missed")
		}
	}
	if containsCredential([]byte(`{"answer":"safe"}`), credential) {
		t.Fatal("safe value rejected")
	}
}

func TestCaptureDoesNotFollowOutputSymlinks(t *testing.T) {
	request, token, output := inputs(t)
	target := filepath.Join(filepath.Dir(output), "existing.json")
	if err := os.WriteFile(target, []byte("preserve me"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, output); err != nil {
		t.Fatal(err)
	}
	if err := capture(context.Background(), "http://127.0.0.1:1", request, token, output, &bytes.Buffer{}); err == nil {
		t.Fatal("output symlink accepted")
	}
	raw, err := os.ReadFile(target)
	if err != nil || string(raw) != "preserve me" {
		t.Fatal("symlink target modified", err)
	}
}
