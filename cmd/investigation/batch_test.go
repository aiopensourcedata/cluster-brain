package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/batch"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
	"github.com/aiopensourcedata/cluster-brain/internal/testsupport"
)

func batchPlan(t *testing.T, cfg ai.Settings) (string, string, string, experiments.BuildPin) {
	t.Helper()
	root, meta := t.TempDir(), t.TempDir()
	r := testsupport.WriteScenarioReport(t, root, "private-controller")
	c, err := experiments.ImportCases(context.Background(), root, []string{r})
	if err != nil {
		t.Fatal(err)
	}
	pin := experiments.BuildPin{Revision: strings.Repeat("a", 40), BinarySHA256: strings.Repeat("b", 64)}
	p, err := experiments.NewPlan(c, cfg, 4096, 1, pin, false)
	if err != nil {
		t.Fatal(err)
	}
	planFile := filepath.Join(meta, "plan.json")
	if err := writePrivateJSON(planFile, p); err != nil {
		t.Fatal(err)
	}
	return root, planFile, filepath.Join(meta, "batch"), pin
}

func TestBatchCLIThroughSDKAndOfflineCoverage(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var req struct {
			Messages []ai.Message `json:"messages"`
			Options  struct {
				NumPredict int `json:"num_predict"`
			} `json:"options"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Options.NumPredict != 4096 {
			t.Error("wrong frozen budget")
		}
		raw, _ := json.Marshal(req.Messages)
		for _, s := range []string{"private-controller", "incidentGroup", "expectedState", "slotId", "planId"} {
			if strings.Contains(string(raw), s) {
				t.Error("evaluator metadata leaked", s)
			}
		}
		if n == 2 {
			http.Error(w, "private-upstream-body", 503)
			return
		}
		a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Deployment status was captured", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"No metrics available"}, NextChecks: []diagnosis.NextCheck{}}
		answer, _ := json.Marshal(a)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": string(answer)}, "done": true})
	}))
	defer server.Close()
	root, planFile, dir, pin := batchPlan(t, ai.Settings{Provider: "ollama", Model: "test-local", Endpoint: server.URL, ContextTokens: 16384})
	getPin := func() (experiments.BuildPin, error) { return pin, nil }
	args := []string{"-plan", planFile, "-root", root, "-dir", dir}
	var stdout bytes.Buffer
	if err := batchWithPin(context.Background(), append(args, "-dry-run"), &stdout, getPin); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("dry-run called provider")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote files")
	}
	stdout.Reset()
	if err := batchWithPin(context.Background(), append(args, "-share-context", "-max-slots", "2"), &stdout, getPin); err == nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
	var summary batch.Summary
	if json.Unmarshal(stdout.Bytes(), &summary) != nil || summary.Failed != 1 || summary.Complete != 1 || summary.Pending != 3 {
		t.Fatal(stdout.String())
	}
	stdout.Reset()
	if err := batchWithPin(context.Background(), append(args, "-share-context"), &stdout, getPin); err == nil || calls.Load() != 5 {
		t.Fatal(err, calls.Load())
	}
	if json.Unmarshal(stdout.Bytes(), &summary) != nil || summary.Executed != 3 || summary.Complete != 4 || summary.Failed != 1 || summary.Pending != 0 {
		t.Fatal(stdout.String())
	}
	if strings.Contains(stdout.String(), "private-upstream-body") {
		t.Fatal("provider error leaked")
	}
	if err := batchWithPin(context.Background(), append(args, "-share-context"), &bytes.Buffer{}, getPin); err == nil || calls.Load() != 5 {
		t.Fatal("failed result retried", err, calls.Load())
	}
	reportFile := filepath.Join(t.TempDir(), "coverage.json")
	if err := reportCommand(context.Background(), []string{"-dir", filepath.Join(dir, "results"), "-plan", planFile, "-require-plan-coverage", "-out", reportFile}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(reportFile)
	var report evaluation.Report
	if json.Unmarshal(raw, &report) != nil || report.Counts.Attempts != 5 || report.Counts.Failed != 1 || report.PlanCoverage.RecordedSlots != 5 || len(report.PlanCoverage.RepeatedSlots) != 0 {
		t.Fatal(string(raw))
	}
}

func TestBatchCLIRefusesMissingConsentCredentialsBuildAndOverrides(t *testing.T) {
	for _, mode := range []string{"sharing", "paid policy", "key", "build", "override", "limit"} {
		t.Run(mode, func(t *testing.T) {
			root, planFile, dir, pin := batchPlan(t, ai.Settings{Provider: "deepseek", Model: "deepseek-flash", ContextTokens: 16384, AllowPaidModels: true})
			args := []string{"-plan", planFile, "-root", root, "-dir", dir}
			if mode != "sharing" {
				args = append(args, "-share-context")
			}
			if mode != "paid policy" {
				args = append(args, "-allow-paid-models")
			}
			if mode == "build" {
				pin.BinarySHA256 = strings.Repeat("c", 64)
			}
			if mode == "override" {
				args = append(args, "-model", "other")
			}
			if mode == "limit" {
				args = append(args, "-max-slots", "0")
			}
			if err := batchWithPin(context.Background(), args, &bytes.Buffer{}, func() (experiments.BuildPin, error) { return pin, nil }); err == nil {
				t.Fatal("invalid invocation accepted")
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("invalid invocation created ledger")
			}
		})
	}
}

func TestBatchPausesOnProviderAuthAndRateLimits(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	for _, status := range []int{401, 402, 403, 404, 422, 429} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				http.Error(w, "private-provider-error", status)
			}))
			defer server.Close()
			root, planFile, dir, pin := batchPlan(t, ai.Settings{Provider: "ollama", Model: "test-local", Endpoint: server.URL, ContextTokens: 16384})
			var stdout bytes.Buffer
			err := batchWithPin(context.Background(), []string{"-plan", planFile, "-root", root, "-dir", dir, "-share-context"}, &stdout, func() (experiments.BuildPin, error) { return pin, nil })
			var r batch.Summary
			if json.Unmarshal(stdout.Bytes(), &r) != nil || err == nil || calls.Load() != 1 || r.Failed != 1 || r.Pending != 4 {
				t.Fatal(err, calls.Load(), stdout.String())
			}
		})
	}
}
