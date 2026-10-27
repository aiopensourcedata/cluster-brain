package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

// Executable prompt examples must satisfy the same public contract enforced on
// provider output. A healthy assessment needs no invented failure or cause.
func TestStructuredPromptExamplesSatisfyResponseBranches(t *testing.T) {
	evidence := []tools.Evidence{{ID: "E1", Tool: "resource_status", Data: json.RawMessage(`{"resource":{"status":"Ready"}}`)}}
	for _, raw := range []string{assessmentExample, abstentionExample} {
		a, err := diagnosis.Decode([]byte(raw), evidence)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.PossibleCauses) != 0 {
			t.Fatal("example invents a cause")
		}
		if a.Disposition == "assessment" && (len(a.Observations) == 0 || a.AbstentionReason != "") {
			t.Fatal(a)
		}
		if a.Disposition == "abstained" && a.AbstentionReason == "" {
			t.Fatal(a)
		}
	}
}

func TestSnapshotPromptBranchesAndVersionReachProvider(t *testing.T) {
	p := &snapshotProvider{raw: assessmentExample}
	result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), snapshotSettings(), "", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{MaxOutputTokens: 4096})
	if err != nil || result.Diagnosis == nil || result.PromptVersion != "snapshot-v3" {
		t.Fatal(result, err)
	}
	text := p.request.Messages[len(p.request.Messages)-1].Content
	if !strings.Contains(text, assessmentExample) || !strings.Contains(text, abstentionExample) || !strings.Contains(text, causeExample) {
		t.Fatal("provider did not receive both response branches")
	}
	// An assessment with a reason is contradictory; keep rejecting it rather
	// than dropping fields or relabeling an invalid model answer as accepted.
	var bad diagnosis.Answer
	if json.Unmarshal([]byte(assessmentExample), &bad) != nil {
		t.Fatal("invalid example")
	}
	bad.AbstentionReason = "private-model-reason"
	raw, _ := json.Marshal(bad)
	p = &snapshotProvider{raw: string(raw)}
	result, err = diagnoseSnapshot(context.Background(), snapshotFixture(), snapshotSettings(), "", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{MaxOutputTokens: 4096})
	if err == nil || result.Failure != "structured_response_invalid" || result.Diagnosis != nil || result.FailureDetails == nil || !strings.Contains(result.FailureDetails.Message, "must omit abstentionReason") {
		t.Fatal(result, err)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "private-model-reason") {
		t.Fatal("rejected model text was persisted")
	}
}

func TestCauseExampleAndArrayMismatchThroughProviderBoundary(t *testing.T) {
	evidence := []tools.Evidence{{ID: "E1", Tool: "resource_status", Data: json.RawMessage(`{"status":"Pending"}`)}}
	a, err := diagnosis.Decode([]byte(causeExample), evidence)
	if err != nil || len(a.PossibleCauses) != 1 || a.PossibleCauses[0].Uncertainty == "" {
		t.Fatal(a, err)
	}
	for _, valid := range []bool{true, false} {
		raw := causeExample
		if !valid {
			raw = strings.Replace(raw, `"uncertainty":"A limitation on this explanation"`, `"uncertainty":["private-model-value"]`, 1)
		}
		p := &snapshotProvider{raw: raw}
		result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), snapshotSettings(), "", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{MaxOutputTokens: 4096})
		if valid {
			if err != nil || result.Diagnosis == nil {
				t.Fatal(result, err)
			}
			continue
		}
		if err == nil || result.Diagnosis != nil || result.FailureDetails == nil || result.FailureDetails.Validation == nil {
			t.Fatal(result, err)
		}
		d := result.FailureDetails.Validation
		if d.Path != "$.possibleCauses[].uncertainty" || d.Expected != "string" || d.Actual != "array" {
			t.Fatal(d)
		}
		encoded, _ := json.Marshal(result)
		if strings.Contains(string(encoded), "private-model-value") {
			t.Fatal("rejected response persisted")
		}
	}
}
