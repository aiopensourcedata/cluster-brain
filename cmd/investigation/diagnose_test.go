package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func savedSnapshot(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	input, output, key := filepath.Join(dir, "private-incident-name.json"), filepath.Join(dir, "result.json"), filepath.Join(dir, "credential")
	now := time.Now().UTC()
	target := tools.Target{Kind: "Pod", Namespace: "team", Name: "app"}
	b := evidence.Bundle{SchemaVersion: evidence.SchemaVersion, Run: evidence.Run{SchemaVersion: evidence.SchemaVersion, Mode: "evidence-only", ID: "private-run-id", Target: target, StartedAt: now}, Outcome: "complete", FinishedAt: now,
		Warnings: []string{"private-controller-expectation"}, Evidence: []tools.Evidence{{ID: "E1", Tool: "resource_status", Target: target, CollectedAt: now, UID: "uid-app", Data: json.RawMessage(`{"status":"Pending","message":"cli-provider-credential"}`)}}}
	raw, _ := json.Marshal(b)
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("cli-provider-credential\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return input, output, key
}

// CLI -> evidence decoder -> provider policy -> official Ollama SDK -> strict
// diagnosis decoder -> private result file. No live model or cluster is used.
func TestDiagnoseAcrossSDK(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	for _, name := range []string{"assessment", "larger budget", "abstention", "malformed", "provider failure"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/api/chat" || r.Header.Get("Authorization") != "Bearer cli-provider-credential" {
					t.Error("wrong SDK route/credential")
				}
				var request struct {
					Messages []ai.Message `json:"messages"`
					Format   string       `json:"format"`
					Options  struct {
						NumPredict int `json:"num_predict"`
					} `json:"options"`
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil || request.Format != "json" {
					t.Error("invalid SDK request")
				}
				wantTokens := 1024
				if name == "larger budget" {
					wantTokens = 4096
				}
				if request.Options.NumPredict != wantTokens {
					t.Error("wrong SDK token budget", request.Options.NumPredict, wantTokens)
				}
				encoded, _ := json.Marshal(request.Messages)
				for _, private := range []string{"private-incident-name", "private-run-id", "private-controller-expectation", "cli-provider-credential"} {
					if strings.Contains(string(encoded), private) {
						t.Error("private input sent", private)
					}
				}
				if name == "provider failure" {
					http.Error(w, "private-upstream-error cli-provider-credential", 503)
					return
				}
				a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Pending cli-provider-credential", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"No cause established"}, NextChecks: []diagnosis.NextCheck{}}
				if name == "abstention" {
					a.Disposition, a.AbstentionReason, a.Observations = "abstained", "Insufficient observations", []diagnosis.Observation{}
				}
				raw, _ := json.Marshal(a)
				if name == "malformed" {
					raw = []byte("private-unvalidated-text")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": string(raw)}, "done": true})
			}))
			defer server.Close()
			input, output, key := savedSnapshot(t)
			before, _ := os.ReadFile(input)
			var stdout bytes.Buffer
			args := []string{"diagnose", "-in", input, "-out", output, "-key-file", key, "-endpoint", server.URL, "-model", "test-local", "-share-context"}
			wantTokens := 1024
			if name == "larger budget" {
				args = append(args, "-max-output-tokens", "4096")
				wantTokens = 4096
			}
			err := run(context.Background(), args, &stdout)
			success := name == "assessment" || name == "abstention" || name == "larger budget"
			if (err == nil) != success || calls.Load() != 1 {
				t.Fatal(err, calls.Load())
			}
			raw, readErr := os.ReadFile(output)
			if readErr != nil {
				t.Fatal(readErr)
			}
			var result ai.SnapshotResult
			if json.Unmarshal(raw, &result) != nil || result.SchemaVersion != ai.SnapshotSchema || (result.Diagnosis != nil) != success {
				t.Fatal(string(raw))
			}
			if result.MaxOutputTokens != wantTokens {
				t.Fatal("result lost requested token budget", result.MaxOutputTokens, wantTokens)
			}
			var compact bytes.Buffer
			if json.Compact(&compact, result.Input) != nil || result.InputSHA256 != fmt.Sprintf("%x", sha256.Sum256(compact.Bytes())) {
				t.Fatal("saved input fingerprint does not match compact JSON")
			}
			if success && result.Outcome != "complete" || !success && (result.Outcome != "failed" || result.Failure == "") {
				t.Fatal(result)
			}
			if !success && (result.FailureDetails == nil || result.FailureDetails.Stage == "" || result.FailureDetails.Message == "") {
				t.Fatal("failure lost safe diagnostics", result)
			}
			for _, private := range []string{"cli-provider-credential", "private-upstream-error", "private-unvalidated-text", "private-controller-expectation"} {
				if strings.Contains(string(raw), private) || strings.Contains(stdout.String(), private) {
					t.Fatal("private output persisted", private)
				}
			}
			after, _ := os.ReadFile(input)
			if !bytes.Equal(before, after) {
				t.Fatal("source was modified")
			}
			info, _ := os.Stat(output)
			if info.Mode().Perm() != 0600 {
				t.Fatal(info.Mode())
			}
		})
	}
}

func TestDiagnoseRefusesCallsWithoutConsentOrNewOutput(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	for _, name := range []string{"consent", "existing", "symlink", "controller input", "budget", "missing key", "negative output", "zero output", "small output", "large output"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
			defer server.Close()
			input, output, _ := savedSnapshot(t)
			args := []string{"diagnose", "-in", input, "-out", output, "-model", "test-local", "-endpoint", server.URL}
			if name != "consent" {
				args = append(args, "-share-context")
			}
			switch name {
			case "negative output":
				args = append(args, "-max-output-tokens", "-1")
			case "zero output":
				args = append(args, "-max-output-tokens", "0")
			case "small output":
				args = append(args, "-max-output-tokens", "255")
			case "large output":
				args = append(args, "-max-output-tokens", "4097")
			case "existing":
				if err := os.WriteFile(output, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(input, output); err != nil {
					t.Fatal(err)
				}
			case "controller input":
				if err := os.WriteFile(input, []byte(`{"schemaVersion":"cluster-brain/scenarios/v1","expectation":"healthy"}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "budget":
				args = append(args, "-context-tokens", "2048")
			case "missing key":
				args = append(args, "-provider", "openrouter", "-endpoint", ai.OpenRouterOrigin, "-model", "openrouter/free")
			}
			err := run(context.Background(), args, &bytes.Buffer{})
			if err == nil || calls.Load() != 0 {
				t.Fatal(err, calls.Load())
			}
			if name == "existing" {
				raw, _ := os.ReadFile(output)
				if string(raw) != "keep" {
					t.Fatal("output overwritten")
				}
			} else if name != "symlink" {
				if _, err := os.Stat(output); !os.IsNotExist(err) {
					t.Fatal("invalid request left output", err)
				}
			}
		})
	}
}
