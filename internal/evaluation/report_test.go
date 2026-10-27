package evaluation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func fixture(source string, minute int, complete bool, tokens int) artifact {
	now := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	target := tools.Target{Kind: "Pod", Namespace: "test", Name: source}
	in := input{Target: target, CaptureStartedAt: now, CaptureFinishedAt: now.Add(time.Second), Evidence: []tools.Evidence{{ID: "E1", Tool: "resource_status", Target: target, UID: "uid-1", Version: "1", CollectedAt: now, Data: json.RawMessage(`{"resource":{"status":"Ready","private":"provider-private"}}`)}}}
	raw, _ := json.Marshal(in)
	modified := false
	a := artifact{SnapshotResult: ai.SnapshotResult{SchemaVersion: ai.SnapshotSchema, Strategy: "fixed-context-v1", PromptVersion: "snapshot-v1", SourceSHA256: hash(source), InputSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Input: raw, Provider: "deepseek", ModelRequested: "deepseek-flash", RoutedModel: "unknown", ContextTokens: 16384, MaxOutputTokens: tokens, StartedAt: now.Add(time.Duration(minute) * time.Minute), FinishedAt: now.Add(time.Duration(minute)*time.Minute + time.Second), Notice: "provider-private"}, BuildRevision: strings.Repeat("a", 40), BuildModified: &modified}
	if complete {
		a.Outcome = "complete"
		a.Diagnosis = &diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Ready provider-private", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"Missing telemetry"}, NextChecks: []diagnosis.NextCheck{}}
	} else {
		a.Outcome = "failed"
		a.Failure = "response_token_limit"
		a.FailureDetails = &ai.FailureDetails{Stage: "generation", Message: "provider-private", FinishReason: "length"}
	}
	return a
}

func save(t *testing.T, dir, name string, a artifact) {
	t.Helper()
	raw, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestReportPreservesFailuresDeduplicatesAndSeparatesCohorts(t *testing.T) {
	dir := t.TempDir()
	save(t, dir, "first.json", fixture("one", 1, false, 1024))
	second := fixture("one", 2, true, 1024)
	save(t, dir, "retry.json", second)
	raw, _ := json.Marshal(second)
	if err := os.WriteFile(filepath.Join(dir, "copy.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	save(t, dir, "other.json", fixture("two", 3, true, 4096))
	d, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	r := d.Report
	if r.Counts.Attempts != 3 || r.Counts.Failed != 1 || r.Counts.Complete != 2 || r.Counts.UniqueSnapshots != 2 || r.Counts.FirstAttemptComplete != 1 || r.Counts.EventuallyComplete != 2 || r.DuplicateCopies != 1 || len(r.Cohorts) != 2 || !r.MixedConfiguration {
		t.Fatal(r)
	}
	if r.Latency.AllMedianSeconds == nil || *r.Latency.AllMedianSeconds != 1 {
		t.Fatal(r.Latency)
	}
	encoded, _ := json.Marshal(r)
	if strings.Contains(string(encoded), "provider-private") || strings.Contains(string(encoded), `"actualTokenUsage"`) {
		t.Fatal("sensitive content or invented measurement")
	}
	d2, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	encoded2, _ := json.Marshal(d2.Report)
	if string(encoded) != string(encoded2) {
		t.Fatal("nondeterministic report")
	}
}

func TestDecodeRejectsAmbiguityHashTamperingAndInvalidDiagnoses(t *testing.T) {
	a := fixture("one", 1, true, 1024)
	raw, _ := json.Marshal(a)
	for name, bad := range map[string][]byte{
		"hash":      []byte(strings.Replace(string(raw), "Ready", "Failed", 1)),
		"duplicate": []byte(strings.Replace(string(raw), `"outcome":"complete"`, `"outcome":"complete","outcome":"failed"`, 1)),
		"alias":     []byte(strings.Replace(string(raw), `"outcome":`, `"Outcome":`, 1)),
		"unknown":   []byte(strings.TrimSuffix(string(raw), "}") + `,"apiKey":"private-key"}`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, code := decode(bad); code == "" {
				t.Fatal("corrupt artifact accepted")
			}
		})
	}
	a.Diagnosis.Observations[0].EvidenceIDs = []string{"E999"}
	raw, _ = json.Marshal(a)
	if _, code := decode(raw); code != "invalid_diagnosis" {
		t.Fatal(code)
	}
}

func TestConflictingRecordsCannotBecomeTwoAttemptsOrFirstWins(t *testing.T) {
	dir := t.TempDir()
	a := fixture("one", 1, true, 1024)
	save(t, dir, "a.json", a)
	b := fixture("one", 1, false, 1024)
	save(t, dir, "b.json", b)
	d, err := Load(context.Background(), dir)
	if err != nil || d.Report.Counts.Attempts != 0 || len(d.Report.Rejected) != 2 {
		t.Fatal(d.Report, err)
	}
}

func TestScannerBoundsCancellationAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	save(t, dir, "valid.json", fixture("one", 1, true, 1024))
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("private-key"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	d, err := Load(context.Background(), dir)
	if err != nil || len(d.Report.Rejected) != 1 || d.Report.Rejected[0].Code != "symlink_refused" {
		t.Fatal(d.Report, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Load(ctx, dir); err == nil {
		t.Fatal("cancellation ignored")
	}
	large := []byte(strings.Repeat(" ", 2<<20+1))
	_, code := decode(large)
	if code != "file_too_large" {
		t.Fatal(code)
	}
	limitDir := t.TempDir()
	for i := 0; i <= MaxFiles; i++ {
		if err := os.WriteFile(filepath.Join(limitDir, fmt.Sprintf("%03d.json", i)), []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Load(context.Background(), limitDir); err == nil {
		t.Fatal("scan file bound ignored")
	}
}

func TestDecoderDoesNotRetainUnusedLargeTextAndRejectsFutureSnapshotSchemas(t *testing.T) {
	a := fixture("one", 1, true, 1024)
	a.Notice = strings.Repeat("x", 1<<20)
	raw, _ := json.MarshalIndent(a, "", "  ")
	l, code := decode(raw)
	if code != "" || l.artifact.Notice != "" || l.artifact.Diagnosis != nil || len(l.artifact.Input) > 32768 || l.answer == nil {
		t.Fatal(code)
	}
	a.SchemaVersion = "cluster-brain/snapshot-diagnosis/v999"
	raw, _ = json.Marshal(a)
	if _, code := decode(raw); code != "unsupported_snapshot_schema" {
		t.Fatal(code)
	}
}

func TestValidationDiagnosticsArePreservedButUnsafeImportsAreRejected(t *testing.T) {
	a := fixture("one", 1, false, 4096)
	a.Failure = "structured_response_invalid"
	a.FailureDetails = &ai.FailureDetails{Stage: "validation", Message: "private-model-text", Validation: &diagnosis.ShapeDiagnostic{Code: "type_mismatch", Path: "$.possibleCauses[].uncertainty", Expected: "string", Actual: "array"}}
	raw, _ := json.Marshal(a)
	l, code := decode(raw)
	if code != "" || l.attempt.Validation == nil || l.attempt.Validation.Actual != "array" {
		t.Fatal(code, l.attempt)
	}
	encoded, _ := json.Marshal(l.attempt)
	if strings.Contains(string(encoded), "private-model-text") {
		t.Fatal("diagnostic leaked untrusted prose")
	}
	for _, mode := range []string{"path", "type", "stage", "failure"} {
		t.Run(mode, func(t *testing.T) {
			bad := a
			details := *a.FailureDetails
			diagnostic := *details.Validation
			bad.FailureDetails = &details
			details.Validation = &diagnostic
			switch mode {
			case "path":
				diagnostic.Path = "$.private-secret-key"
			case "type":
				diagnostic.Actual = "private-value"
			case "stage":
				details.Stage = "provider"
			case "failure":
				bad.Failure = "provider_failed"
			}
			raw, _ := json.Marshal(bad)
			if _, code := decode(raw); code != "invalid_validation_diagnostic" {
				t.Fatal(code)
			}
		})
	}
}
