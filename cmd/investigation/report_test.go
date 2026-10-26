package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
)

func reportInputs(t *testing.T) (string, string) {
	t.Helper()
	source, result, _ := savedSnapshot(t)
	f, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	b, err := evidence.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{"target": b.Run.Target, "captureStartedAt": b.Run.StartedAt, "captureFinishedAt": b.FinishedAt, "evidence": b.Evidence})
	a := ai.SnapshotResult{SchemaVersion: ai.SnapshotSchema, Strategy: "fixed-context-v1", PromptVersion: "snapshot-v2", SourceSHA256: strings.Repeat("a", 64), InputSHA256: fmt.Sprintf("%x", sha256.Sum256(input)), Input: input, Provider: "deepseek", ModelRequested: "deepseek-flash", RoutedModel: "unknown", ContextTokens: 16384, MaxOutputTokens: 4096, StartedAt: b.Run.StartedAt, FinishedAt: b.FinishedAt, Outcome: "complete", Diagnosis: &diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Pending cli-provider-credential", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"Missing data"}, NextChecks: []diagnosis.NextCheck{}}}
	raw, _ := json.Marshal(a)
	if err := os.WriteFile(result, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(result), filepath.Join(t.TempDir(), "report.json")
}

func TestOfflineReportCLIAndPrivateExclusiveOutput(t *testing.T) {
	dir, out := reportInputs(t)
	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"report", "-dir", dir, "-out", out}, &stdout); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var r evaluation.Report
	if json.Unmarshal(raw, &r) != nil || r.Counts.Attempts != 1 || r.Counts.Complete != 1 || len(r.Ignored) != 1 || strings.Contains(string(raw), "cli-provider-credential") {
		t.Fatal(string(raw))
	}
	info, _ := os.Stat(out)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	if err := run(context.Background(), []string{"report", "-dir", dir, "-out", out}, &stdout); err == nil {
		t.Fatal("report overwritten")
	}
	after, _ := os.ReadFile(out)
	if !bytes.Equal(raw, after) {
		t.Fatal("existing report changed")
	}
}

func TestOfflineReportSavesRejectedFileInventoryAndReturnsError(t *testing.T) {
	dir, out := reportInputs(t)
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("private-broken-body"), 0600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"report", "-dir", dir, "-out", out}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("rejected artifact silently ignored")
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var r evaluation.Report
	if json.Unmarshal(raw, &r) != nil || len(r.Rejected) != 1 || r.Counts.Attempts != 1 || strings.Contains(string(raw), "private-broken-body") {
		t.Fatal(string(raw))
	}
}
