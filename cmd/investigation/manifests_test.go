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

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
	"github.com/aiopensourcedata/cluster-brain/internal/testsupport"
)

func TestPlannedInvocationAcrossSDKAndCoverage(t *testing.T) {
	t.Setenv("OLLAMA_AUTH", "false")
	ctx := context.Background()
	root, outputs, metadata := t.TempDir(), t.TempDir(), t.TempDir()
	report := testsupport.WriteScenarioReport(t, root, "controller-private")
	caseFile, planFile := filepath.Join(metadata, "cases.json"), filepath.Join(metadata, "plan.json")
	if err := casesCommand(ctx, []string{"-root", root, "-report", report, "-out", caseFile}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := casesCommand(ctx, []string{"-root", root, "-report", report, "-out", caseFile}, &bytes.Buffer{}); err == nil {
		t.Fatal("overwrote manifest")
	}
	pin := experiments.BuildPin{Revision: strings.Repeat("a", 40), BinarySHA256: strings.Repeat("b", 64)}
	var p experiments.Plan
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			Messages []ai.Message `json:"messages"`
			Options  struct {
				NumPredict int `json:"num_predict"`
			} `json:"options"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Options.NumPredict != 4096 {
			t.Error("planned output budget lost")
		}
		raw, _ := json.Marshal(req.Messages)
		for _, forbidden := range []string{p.ID, p.Slots[0].ID, p.Cases.Cases[0].ID, "controller-private", "phase-000.json", "expectedState", "readiness_failed", "incidentGroup"} {
			if strings.Contains(string(raw), forbidden) {
				t.Errorf("evaluator metadata sent to provider: %s", forbidden)
			}
		}
		a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Deployment has one ready replica", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"No metrics available"}, NextChecks: []diagnosis.NextCheck{}}
		answer, _ := json.Marshal(a)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": string(answer)}, "done": true})
	}))
	defer server.Close()
	if err := planWithBuild(ctx, []string{"-cases", caseFile, "-provider", "ollama", "-model", "test-local", "-endpoint", server.URL, "-out", planFile}, &bytes.Buffer{}, pin); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(planFile)
	var err error
	p, err = experiments.DecodePlan(raw)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(root, p.Cases.Cases[0].BundlePath)
	output := filepath.Join(outputs, "first.json")
	args := []string{"-plan", planFile, "-slot", p.Slots[0].ID, "-in", input, "-out", output, "-share-context"}
	getPin := func() (experiments.BuildPin, error) { return pin, nil }
	if err := diagnoseWithPin(ctx, args, &bytes.Buffer{}, getPin); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	d, err := evaluation.Load(ctx, outputs)
	if err != nil || len(d.Report.Rejected) != 0 {
		t.Fatal(err, d.Report.Rejected)
	}
	if err := d.ApplyPlan(p); err != nil || d.Report.PlanCoverage.RecordedSlots != 1 || d.PlanHasInvalidBindings() {
		t.Fatal(err, d.Report.PlanCoverage)
	}
	for _, name := range []string{"override", "binary", "source", "consent"} {
		t.Run(name, func(t *testing.T) {
			badOutput := filepath.Join(outputs, name+".json")
			badArgs := []string{"-plan", planFile, "-slot", p.Slots[0].ID, "-in", input, "-out", badOutput}
			if name != "consent" {
				badArgs = append(badArgs, "-share-context")
			}
			get := getPin
			switch name {
			case "override":
				badArgs = append(badArgs, "-model", "test-local")
			case "binary":
				get = func() (experiments.BuildPin, error) {
					other := pin
					other.BinarySHA256 = strings.Repeat("c", 64)
					return other, nil
				}
			case "source":
				original, _ := os.ReadFile(input)
				if err := os.WriteFile(input, append(original, ' '), 0600); err != nil {
					t.Fatal(err)
				}
				defer os.WriteFile(input, original, 0600)
			}
			if err := diagnoseWithPin(ctx, badArgs, &bytes.Buffer{}, get); err == nil || calls.Load() != 1 {
				t.Fatal(err, calls.Load())
			}
			if _, err := os.Stat(badOutput); !os.IsNotExist(err) {
				t.Fatal("preflight left a result", err)
			}
		})
	}
	reportOutput := filepath.Join(metadata, "coverage.json")
	if err := reportCommand(ctx, []string{"-dir", outputs, "-plan", planFile, "-require-plan-coverage", "-out", reportOutput}, &bytes.Buffer{}); err == nil {
		t.Fatal("missing slots passed coverage gate")
	}
	if info, err := os.Stat(reportOutput); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("coverage was not saved privately", err)
	}
}
